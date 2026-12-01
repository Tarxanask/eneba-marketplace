package checkout

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"eneba-marketplace/internal/catalog"
	"eneba-marketplace/internal/db"
	"eneba-marketplace/internal/httpx"
	"eneba-marketplace/internal/keyvault"
	"eneba-marketplace/internal/payment"
	"eneba-marketplace/internal/seed"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// These run against real Postgres: row locks, SKIP LOCKED and constraints are what is being tested.
// Every run gets its own throwaway database.
var pool *pgxpool.Pool
var vault *keyvault.Vault

func TestMain(m *testing.M) {
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		fmt.Println("skipping: TEST_DATABASE_URL is not set")
		os.Exit(0)
	}
	os.Exit(func() int {
		ctx := context.Background()
		admin, err := pgx.Connect(ctx, base)
		must(err)
		defer admin.Close(ctx)
		name := fmt.Sprintf("test_%d", time.Now().UnixNano())
		_, err = admin.Exec(ctx, "CREATE DATABASE "+name)
		must(err)
		defer func() { _, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)") }()
		cfg, err := pgxpool.ParseConfig(base)
		must(err)
		cfg.ConnConfig.Database = name
		cfg.MaxConns = 30
		pool, err = pgxpool.NewWithConfig(ctx, cfg)
		must(err)
		defer pool.Close()
		vault, _ = keyvault.New("a-test-secret-of-some-length")
		must(db.Migrate(ctx, pool))
		must(seed.Run(ctx, pool, vault))
		return m.Run()
	}())
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func newService() *Service {
	return &Service{DB: pool, Vault: vault, Provider: payment.Simulated{}, Hold: time.Minute}
}

var seq int
var seqMu sync.Mutex

func next() int { seqMu.Lock(); defer seqMu.Unlock(); seq++; return seq }

// fixture makes one offer with n keys at 10.00 EUR.
func fixture(t *testing.T, n int) (offer int64) {
	t.Helper()
	ctx, i := context.Background(), next()
	var p, s int64
	must(pool.QueryRow(ctx, `INSERT INTO products (slug, game, title, type, platform, region, list_price_cents, cover_url)
		VALUES ($1,$1,$1,'game','steam','global',2000,'') RETURNING id`, fmt.Sprintf("zzfixture-%d", i)).Scan(&p))
	must(pool.QueryRow(ctx, `INSERT INTO sellers (slug, name, rating) VALUES ($1,$1,9) RETURNING id`, fmt.Sprintf("s-%d", i)).Scan(&s))
	must(pool.QueryRow(ctx, `INSERT INTO offers (product_id, seller_id, price_cents) VALUES ($1,$2,1000) RETURNING id`, p, s).Scan(&offer))
	for k := 0; k < n; k++ {
		_, err := pool.Exec(ctx, `INSERT INTO offer_keys (offer_id, code_enc) VALUES ($1,$2)`, offer, vault.Seal(fmt.Sprintf("K-%d-%d", offer, k)))
		must(err)
	}
	return offer
}

func buyer(t *testing.T, offer int64, qty int) (user int64) {
	t.Helper()
	ctx := context.Background()
	must(pool.QueryRow(ctx, `INSERT INTO users (email, name, password_hash) VALUES ($1,'T','x') RETURNING id`, fmt.Sprintf("u%d@example.test", next())).Scan(&user))
	fill(user, offer, qty)
	return user
}

func fill(user, offer int64, qty int) {
	_, err := pool.Exec(context.Background(), `WITH c AS (INSERT INTO carts (user_id) VALUES ($1) ON CONFLICT (user_id) DO UPDATE SET updated_at = now() RETURNING id)
		INSERT INTO cart_items SELECT id, $2, $3 FROM c`, user, offer, qty)
	must(err)
}

func count(sql string, args ...any) (n int) {
	must(pool.QueryRow(context.Background(), sql, args...).Scan(&n))
	return n
}

func keys(offer int64, status string) int {
	return count(`SELECT count(*) FROM offer_keys WHERE offer_id = $1 AND status = $2`, offer, status)
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var e *httpx.Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("want error %q, got %v", code, err)
	}
}

func TestFiftyBuyersFiveKeys(t *testing.T) {
	ctx, s, offer := context.Background(), newService(), fixture(t, 5)
	users := make([]int64, 50)
	for i := range users {
		users[i] = buyer(t, offer, 1)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for _, u := range users {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := s.Create(ctx, u, "checkout-1", 1000)
			if err == nil {
				err = s.Pay(ctx, u, n, "tok_visa")
			}
			mu.Lock()
			defer mu.Unlock()
			var e *httpx.Error
			if err == nil {
				won++
			} else if !errors.As(err, &e) || e.Code != "out_of_stock" {
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	if won != 5 || keys(offer, "sold") != 5 {
		t.Fatalf("won=%d sold=%d, want 5 and 5", won, keys(offer, "sold"))
	}
	if d := count(`SELECT count(DISTINCT order_item_id) FROM offer_keys WHERE offer_id = $1`, offer); d != 5 {
		t.Fatalf("keys went to %d orders, want 5", d)
	}
}

func TestDoubleClickMakesOneOrder(t *testing.T) {
	ctx, s, offer := context.Background(), newService(), fixture(t, 10)
	u := buyer(t, offer, 1)
	numbers := make([]string, 10)
	var wg sync.WaitGroup
	for i := range numbers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var err error
			if numbers[i], err = s.Create(ctx, u, "same-key", 1000); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	for _, n := range numbers {
		if n != numbers[0] {
			t.Fatalf("different orders: %v", numbers)
		}
	}
	if keys(offer, "reserved") != 1 {
		t.Fatalf("reserved %d keys, want 1", keys(offer, "reserved"))
	}
}

func TestDoublePayChargesOnce(t *testing.T) {
	ctx, s, offer := context.Background(), newService(), fixture(t, 1)
	u := buyer(t, offer, 1)
	n, err := s.Create(ctx, u, "checkout-1", 1000)
	must(err)
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.Pay(ctx, u, n, "tok_visa"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if c := count(`SELECT count(*) FROM payments p JOIN orders o ON o.id = p.order_id WHERE o.number = $1`, n); c != 1 {
		t.Fatalf("%d payments, want 1", c)
	}
}

func TestDeclineKeepsReservationAndAllowsRetry(t *testing.T) {
	ctx, s, offer := context.Background(), newService(), fixture(t, 1)
	u := buyer(t, offer, 1)
	n, err := s.Create(ctx, u, "checkout-1", 1000)
	must(err)
	wantCode(t, s.Pay(ctx, u, n, "tok_declined"), "card_declined")
	if keys(offer, "reserved") != 1 {
		t.Fatal("a decline must not lose the reservation")
	}
	must(s.Pay(ctx, u, n, "tok_visa"))
	if keys(offer, "sold") != 1 {
		t.Fatal("retry should have sold the key")
	}
	if count(`SELECT count(*) FROM cart_items ci JOIN carts c ON c.id = ci.cart_id WHERE c.user_id = $1`, u) != 0 {
		t.Fatal("cart should be empty after buying")
	}
}

func TestExpiryReleasesKeysAndBlocksPayment(t *testing.T) {
	ctx, s, offer := context.Background(), newService(), fixture(t, 2)
	s.Hold = -time.Second // already over
	u := buyer(t, offer, 2)
	n, err := s.Create(ctx, u, "checkout-1", 2000)
	must(err)
	wantCode(t, s.Pay(ctx, u, n, "tok_visa"), "order_closed") // even before the sweeper ran
	must(s.Sweep(ctx))
	if keys(offer, "available") != 2 {
		t.Fatal("expired keys should be back on the shelf")
	}
}

func TestOutOfStockReservesNothing(t *testing.T) {
	ctx, s := context.Background(), newService()
	plenty, scarce := fixture(t, 5), fixture(t, 1)
	u := buyer(t, plenty, 1)
	fill(u, scarce, 2)
	_, err := s.Create(ctx, u, "checkout-1", 3000)
	wantCode(t, err, "out_of_stock")
	if keys(plenty, "available") != 5 || keys(scarce, "available") != 1 {
		t.Fatal("a failed checkout must not hold any keys")
	}
}

func TestPriceChangeStopsCheckout(t *testing.T) {
	ctx, s, offer := context.Background(), newService(), fixture(t, 1)
	u := buyer(t, offer, 1)
	_, err := pool.Exec(ctx, `UPDATE offers SET price_cents = 1200 WHERE id = $1`, offer)
	must(err)
	_, err = s.Create(ctx, u, "checkout-1", 1000)
	wantCode(t, err, "price_changed")
}

func TestNewCheckoutReplacesOldReservation(t *testing.T) {
	ctx, s, offer := context.Background(), newService(), fixture(t, 1)
	u := buyer(t, offer, 1)
	first, err := s.Create(ctx, u, "checkout-1", 1000)
	must(err)
	_, err = s.Create(ctx, u, "checkout-2", 1000)
	must(err)
	wantCode(t, s.Pay(ctx, u, first, "tok_visa"), "order_closed")
}

func TestKeysAreOnlyForTheirBuyer(t *testing.T) {
	ctx, s, offer := context.Background(), newService(), fixture(t, 1)
	u, other := buyer(t, offer, 1), buyer(t, offer, 1)
	n, err := s.Create(ctx, u, "checkout-1", 1000)
	must(err)
	var key int64
	must(pool.QueryRow(ctx, `SELECT id FROM offer_keys WHERE offer_id = $1`, offer).Scan(&key))

	_, err = s.Reveal(ctx, u, n, key)
	wantCode(t, err, "not_found") // reserved is not paid
	wantCode(t, s.Pay(ctx, other, n, "tok_visa"), "not_found")
	must(s.Pay(ctx, u, n, "tok_visa"))
	_, err = s.Reveal(ctx, other, n, key)
	wantCode(t, err, "not_found")

	before, err := s.load(ctx, u, n)
	must(err)
	if k := before[0].Lines[0].Keys; len(k) != 1 || k[0].Code != "" {
		t.Fatal("code must stay hidden until revealed")
	}
	code, err := s.Reveal(ctx, u, n, key)
	if err != nil || code != fmt.Sprintf("K-%d-0", offer) {
		t.Fatalf("code=%q err=%v", code, err)
	}
}

// ---------- search, on the seeded catalog ----------

func TestSearch(t *testing.T) {
	ctx, c := context.Background(), &catalog.Service{DB: pool}
	for _, tc := range []struct {
		q, want string
		fuzzy   bool
	}{
		{"elden ring", "Elden Ring", false}, {"ELDEN", "Elden Ring", false}, {"witch", "The Witcher 3: Wild Hunt", false},
		{"ragnarok", "God of War Ragnarök", false}, {"baldurs gate", "Baldur's Gate 3", false}, {"gta 5", "Grand Theft Auto V", false},
		{"rdr2", "Red Dead Redemption 2", false}, {"god of war", "God of War", false},
		{"elden rng", "Elden Ring", true}, {"witcer", "The Witcher 3: Wild Hunt", true}, {"cybrpunk", "Cyberpunk 2077", true},
		{"skirim", "The Elder Scrolls V: Skyrim Special Edition", true}, {"hogwrats legacy", "Hogwarts Legacy", true},
		{"red ded redemtion", "Red Dead Redemption 2", true}, {"stardewvaley", "Stardew Valley", true}, {"baulders gate", "Baldur's Gate 3", true},
		{"holow knigt", "Hollow Knight", true}, {"terarria", "Terraria", true}, {"fortnit vbuks", "V-Bucks", true},
		{"netflx", "Netflix Gift Card", true}, {"qwzxqwzx", "", false}, {"%_'", "", false}, {"", "", false},
	} {
		m, err := c.Search(ctx, tc.q)
		if err != nil {
			t.Errorf("%q: %v", tc.q, err)
			continue
		}
		got := ""
		if len(m.IDs) > 0 {
			must(pool.QueryRow(ctx, `SELECT game FROM products WHERE id = $1`, m.IDs[0]).Scan(&got))
		}
		if got != tc.want || m.Fuzzy != tc.fuzzy {
			t.Errorf("%q: got %q fuzzy=%v, want %q fuzzy=%v", tc.q, got, m.Fuzzy, tc.want, tc.fuzzy)
		}
	}
}

func TestRecommendPrefersTrustedWhenPricesAreClose(t *testing.T) {
	offers := []catalog.Offer{{PriceCents: 1000, Rating: 8}, {PriceCents: 1030, Rating: 9.8}}
	if catalog.Recommend(offers) != 1 {
		t.Error("30 cents should not beat a much better seller")
	}
	offers[0].PriceCents = 800
	if catalog.Recommend(offers) != 0 {
		t.Error("a clearly cheaper offer should win")
	}
}
