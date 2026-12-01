// Package seed fills an empty database with a demo catalog. Game names and prices are realistic,
// sellers and keys are made up. Output is deterministic apart from the key codes.
package seed

import (
	"bufio"
	"context"
	crand "crypto/rand"
	_ "embed"
	"fmt"
	"html"
	"log/slog"
	"math/rand"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"eneba-marketplace/internal/keyvault"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed games.txt
var gamesTxt string

type item struct {
	game, title, aliases, typ, platform, region, publisher, date, desc, cover, hero string
	os, genres                                                                      []string
	list, street, pop                                                               int
}

var platforms = [][3]string{
	{"steam", "Steam", "In Steam choose Games → Activate a Product on Steam, then paste the key."},
	{"rockstar", "Rockstar Games Launcher", "Open the Rockstar Games Launcher, go to Settings → Redeem code and enter the key."},
	{"xbox", "Xbox Live", "Go to redeem.microsoft.com, sign in and enter the 25-character code."},
	{"psn", "PSN", "On your console open PlayStation Store → Redeem Code and enter the code."},
	{"gog", "GOG.com", "Go to gog.com/redeem, sign in and paste the code."},
	{"epic", "Epic Games", "In the Epic Games Launcher click your profile → Redeem Code."},
	{"ubisoft", "Ubisoft Connect", "In Ubisoft Connect open the menu → Activate a Key."},
	{"nintendo", "Nintendo", "Open Nintendo eShop on your console, choose Enter Code and type it in."},
	{"roblox", "Roblox", "Go to roblox.com/redeem, sign in and enter the code."},
	{"other", "Other", "Redeem the code on the service's official website."},
}

var regions = [][3]string{
	{"global", "Global", "Can be activated in Lithuania and worldwide."},
	{"europe", "Europe", "Can be activated in Lithuania and other European countries."},
	{"us", "United States", "Can only be activated in the United States."},
}

var types = [][2]string{{"game", "Game"}, {"dlc", "DLC"}, {"gift-card", "Gift Card"}, {"points", "Game points"}, {"subscription", "Subscription"}}

var osNames = map[string]string{"w": "Windows", "m": "Mac", "l": "Linux"}

var sellers = []struct {
	name     string
	rating   float64
	sales    int
	verified bool
}{
	{"KeyHarbor", 9.92, 184210, true}, {"PixelVault", 9.81, 96340, true}, {"BalticKeys", 9.74, 60118, true},
	{"NorthLoot", 9.68, 41207, true}, {"GG Bazaar", 9.55, 152880, true}, {"CodeCellar", 9.31, 22841, true},
	{"QuickDrop", 8.94, 9120, false}, {"LootLlama", 8.62, 4410, false}, {"BargainBit", 7.98, 1530, false},
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	s = strings.NewReplacer("'", "", "’", "", "ö", "o").Replace(strings.ToLower(s))
	return strings.Trim(slugRe.ReplaceAllString(s, "-"), "-")
}

func steamArt(app, file string) string {
	return "https://cdn.cloudflare.steamstatic.com/steam/apps/" + app + "/" + file
}

func euros(s string) int {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		panic("seed: bad price " + s)
	}
	return int(f*100 + 0.5)
}

func games() []item {
	var out []item
	sc := bufio.NewScanner(strings.NewReader(gamesTxt))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) != 12 {
			panic("seed: bad line " + line)
		}
		var os []string
		for _, o := range strings.Split(f[8], ",") {
			os = append(os, osNames[o])
		}
		pop, _ := strconv.Atoi(f[7])
		for i, v := range strings.Split(f[9], ",") {
			platform, region, _ := strings.Cut(v, "-")
			it := item{game: f[0], aliases: f[10], typ: "game", platform: platform, region: region, publisher: f[2], date: f[3],
				desc: f[11], cover: steamArt(f[1], "library_600x900.jpg"), hero: steamArt(f[1], "library_hero.jpg"),
				os: os, genres: strings.Split(f[4], ","), list: euros(f[5]), street: euros(f[6]), pop: pop - i*900}
			device := "PC"
			if platform == "xbox" || platform == "psn" {
				device, it.os = map[string]string{"xbox": "Xbox", "psn": "PS5"}[platform], nil
				it.street = min(it.list, it.street*115/100)
			}
			if region != "global" {
				it.street = it.street * 94 / 100
			}
			it.title = fmt.Sprintf("%s (%s) %s Key %s", it.game, device, nameOf(platforms, platform), strings.ToUpper(nameOf(regions, region)))
			out = append(out, it)
		}
	}
	return out
}

func nameOf(t [][3]string, slug string) string {
	for _, r := range t {
		if r[0] == slug {
			return r[1]
		}
	}
	panic("seed: unknown " + slug)
}

func extras() []item {
	var out []item
	add := func(game, title, typ, platform, region string, list, street, pop int, aliases, desc string) {
		out = append(out, item{game: game, title: title, aliases: aliases, typ: typ, platform: platform, region: region,
			desc: desc, list: list, street: street, pop: pop, cover: "/api/art/" + slugify(title)})
	}
	card := func(brand, platform, aliases string, pop int, amounts ...int) {
		for i, a := range amounts {
			add(brand+" Gift Card", fmt.Sprintf("%s Gift Card %d EUR Key EUROPE", brand, a), "gift-card", platform, "europe",
				a*100, a*100*(88+i*2)/100, pop-i*300, aliases, "Digital "+brand+" credit. The code arrives right after payment and never needs a card on file.")
		}
	}
	card("Steam", "steam", "steam wallet", 9400, 5, 10, 20, 50)
	card("PlayStation Store", "psn", "psn ps5 playstation wallet", 9000, 10, 20, 50)
	card("Xbox Live", "xbox", "microsoft store", 8600, 10, 25)
	card("Nintendo eShop", "nintendo", "switch", 8200, 15, 25, 50)
	card("Amazon", "other", "", 7600, 10, 25)
	card("Apple", "other", "itunes app store", 7400, 10, 25)
	card("Netflix", "other", "", 7200, 25)
	card("Spotify Premium", "other", "music", 7000, 10, 30)
	for i, r := range []struct{ n, list, street int }{{400, 499, 455}, {800, 999, 890}, {1700, 1999, 1779}} {
		add("Robux", fmt.Sprintf("Roblox - %d Robux Key GLOBAL", r.n), "points", "roblox", "global", r.list, r.street, 9100-i*300, "robux roblox", "Robux for avatars, game passes and everything in between.")
	}
	for i, r := range []struct{ n, list, street int }{{1000, 899, 790}, {2800, 2299, 1980}, {5000, 3699, 3150}} {
		add("V-Bucks", fmt.Sprintf("Fortnite - %d V-Bucks Gift Card GLOBAL", r.n), "points", "epic", "global", r.list, r.street, 8900-i*300, "vbucks v bucks", "V-Bucks for outfits, emotes and the battle pass.")
	}
	add("Xbox Game Pass Ultimate", "Xbox Game Pass Ultimate - 1 Month Subscription EUROPE", "subscription", "xbox", "europe", 2699, 1890, 9200, "gamepass game pass", "Hundreds of games on console, PC and cloud for a month.")
	add("Xbox Game Pass Ultimate", "Xbox Game Pass Ultimate - 3 Month Subscription EUROPE", "subscription", "xbox", "europe", 8097, 5390, 8800, "gamepass game pass", "Hundreds of games on console, PC and cloud for three months.")
	add("PlayStation Plus Essential", "PlayStation Plus Essential - 12 Month Subscription EUROPE", "subscription", "psn", "europe", 7199, 5480, 8400, "ps plus ps+ psn", "Online play, monthly games and cloud saves for a year.")
	add("Nintendo Switch Online", "Nintendo Switch Online - 12 Month Subscription EUROPE", "subscription", "nintendo", "europe", 1999, 1690, 7900, "nso", "Online play and a library of classics for a year.")

	dlc := func(game, app, pub, date, aliases, desc string, list, street, pop int, genres ...string) {
		out = append(out, item{game: game, title: game + " (DLC) (PC) Steam Key GLOBAL", aliases: aliases, typ: "dlc", platform: "steam", region: "global",
			publisher: pub, date: date, desc: desc, list: list, street: street, pop: pop, genres: genres, os: []string{"Windows"},
			cover: steamArt(app, "library_600x900.jpg"), hero: steamArt(app, "library_hero.jpg")})
	}
	dlc("Elden Ring: Shadow of the Erdree", "2778580", "Bandai Namco", "2024-06-21", "eldenring sote", "The Realm of Shadow, and everything in it that wants you dead.", 3999, 2890, 7900, "action", "rpg", "souls-like")
	dlc("Cyberpunk 2077: Phantom Liberty", "2138330", "CD PROJEKT RED", "2023-09-26", "cp2077", "A spy thriller in Dogtown, with a new ending to Night City.", 2999, 1990, 7700, "action", "rpg", "story")
	return out
}

var genreNames = map[string]string{"rpg": "RPG", "co-op": "Co-op", "story": "Story rich", "souls-like": "Souls-like"}

// Run seeds once. If products exist it does nothing.
func Run(ctx context.Context, db *pgxpool.Pool, vault *keyvault.Vault) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7232)`); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM products)`).Scan(&exists); err != nil || exists {
			return err
		}
		r := rand.New(rand.NewSource(42))
		b := &pgx.Batch{}
		for _, p := range platforms {
			b.Queue(`INSERT INTO platforms VALUES ($1,$2,$3)`, p[0], p[1], p[2])
		}
		for _, p := range regions {
			b.Queue(`INSERT INTO regions VALUES ($1,$2,$3)`, p[0], p[1], p[2])
		}
		for _, t := range types {
			b.Queue(`INSERT INTO product_types VALUES ($1,$2)`, t[0], t[1])
		}
		for _, s := range sellers {
			b.Queue(`INSERT INTO sellers (slug, name, rating, sales, verified) VALUES ($1,$2,$3,$4,$5)`, slugify(s.name), s.name, s.rating, s.sales, s.verified)
		}
		queueContent(b)
		if err := tx.SendBatch(ctx, b).Close(); err != nil {
			return fmt.Errorf("seed reference data: %w", err)
		}

		items := append(games(), extras()...)
		var keys [][]any
		for n, it := range items {
			var id int64
			var date any
			if it.date != "" {
				date = it.date
			}
			if it.os == nil {
				it.os = []string{}
			}
			if err := tx.QueryRow(ctx, `INSERT INTO products (slug, game, title, aliases, type, platform, region, os, publisher, release_date,
				description, list_price_cents, cover_url, hero_url, popularity)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::text::date,$11,$12,$13,$14,$15) RETURNING id`,
				slugify(it.title), it.game, it.title, it.aliases, it.typ, it.platform, it.region, it.os, it.publisher, date,
				it.desc, it.list, it.cover, it.hero, it.pop).Scan(&id); err != nil {
				return fmt.Errorf("%s: %w", it.title, err)
			}
			for _, g := range it.genres {
				name := genreNames[g]
				if name == "" {
					name = strings.ToUpper(g[:1]) + strings.ReplaceAll(g[1:], "-", " ")
				}
				if _, err := tx.Exec(ctx, `INSERT INTO genres VALUES ($1,$2) ON CONFLICT DO NOTHING`, g, name); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `INSERT INTO product_genres VALUES ($1,$2)`, id, g); err != nil {
					return err
				}
			}
			count := 3 + r.Intn(5)
			for i, si := range r.Perm(len(sellers))[:count] {
				s := sellers[si]
				// Each seller is a few percent off the street price, and shakier sellers undercut a bit.
				price := int(float64(it.street) * (1 + float64(i)*0.035 + r.Float64()*0.04 - (10-s.rating)*0.02))
				var offer int64
				if err := tx.QueryRow(ctx, `INSERT INTO offers (product_id, seller_id, price_cents)
					SELECT $1, id, $2 FROM sellers WHERE slug = $3 RETURNING id`, id, max(price, 49), slugify(s.name)).Scan(&offer); err != nil {
					return err
				}
				stock := 3 + r.Intn(18)
				switch {
				case n%29 == 28: // a few products are fully sold out
					stock = 0
				case r.Intn(8) == 0: // and some offers are down to the last key
					stock = 1
				}
				for k := 0; k < stock; k++ {
					keys = append(keys, []any{offer, vault.Seal(newKey())})
				}
			}
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"offer_keys"}, []string{"offer_id", "code_enc"}, pgx.CopyFromRows(keys)); err != nil {
			return err
		}
		slog.Info("seeded", "products", len(items), "keys", len(keys))
		_, err := tx.Exec(ctx, `ANALYZE products, offers, offer_keys`)
		return err
	})
}

const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // 32 chars, no lookalikes

// newKey makes an obviously fake key: DEMO-XXXXX-XXXXX-XXXXX.
func newKey() string {
	b := make([]byte, 15)
	if _, err := crand.Read(b); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = alphabet[b[i]%32]
	}
	return fmt.Sprintf("DEMO-%s-%s-%s", b[:5], b[5:10], b[10:])
}

func queueContent(b *pgx.Batch) {
	for i, x := range [][3]string{
		{"hero", "banner", ""}, {"categories", "categories", ""}, {"best-sellers", "best_sellers", "Best sellers"},
		{"hot-deals", "deals", "Hot deals"}, {"under", "price_tiers", "Games on a budget"},
		{"new", "collection", "New releases"}, {"gift-cards", "collection", "Best selling gift cards"},
		{"co-op", "collection", "Better with friends"}, {"top-sellers", "sellers", "Top rated sellers"},
	} {
		cfg := map[string]string{
			"best-sellers": `{"limit":12}`, "hot-deals": `{"limit":6,"minDiscount":50}`, "under": `{"euros":[2,5,10,20]}`,
			"new":        `{"type":"game","newest":true,"limit":6,"href":"/store?type=game&sort=newest"}`,
			"gift-cards": `{"type":"gift-card","limit":6,"href":"/store?type=gift-card"}`,
			"co-op":      `{"genre":"co-op","limit":6,"href":"/store?genre=co-op"}`,
		}[x[0]]
		if cfg == "" {
			cfg = `{}`
		}
		b.Queue(`INSERT INTO home_blocks (slug, type, title, position, config) VALUES ($1,$2,$3,$4,$5::text::jsonb)`, x[0], x[1], x[2], i, cfg)
	}
	for i, x := range [][5]string{
		{"Hunt in good company", "Monster Hunter Wilds and more co-op picks", "Shop now", "/store?q=monster+hunter", steamArt("2246340", "library_hero.jpg")},
		{"Silksong is here", "And cheaper than a pizza", "Get the key", "/store?q=silksong", steamArt("1030300", "library_hero.jpg")},
		{"Tarnished, rise again", "The whole Lands Between, on sale", "To the Erdtree", "/store?q=elden+ring", steamArt("1245620", "library_hero.jpg")},
		{"For those who come after", "Clair Obscur: Expedition 33", "Discover", "/store?q=expedition+33", steamArt("1903340", "library_hero.jpg")},
	} {
		b.Queue(`INSERT INTO banners (title, subtitle, cta, href, image_url, position) VALUES ($1,$2,$3,$4,$5,$6)`, x[0], x[1], x[2], x[3], x[4], i)
	}
	for i, x := range [][3]string{
		{"Games", "gamepad", "/store?type=game"}, {"Gift cards", "gift", "/store?type=gift-card"}, {"Game points", "coins", "/store?type=points"},
		{"Subscriptions", "repeat", "/store?type=subscription"}, {"DLCs", "puzzle", "/store?type=dlc"}, {"Steam", "steam", "/store?platform=steam"},
		{"Xbox", "xbox", "/store?platform=xbox"}, {"PlayStation", "psn", "/store?platform=psn"}, {"Nintendo", "switch", "/store?platform=nintendo"},
		{"Under €5", "tag", "/store?type=game&max=5"},
	} {
		b.Queue(`INSERT INTO category_tiles (label, icon, href, position) VALUES ($1,$2,$3,$4)`, x[0], x[1], x[2], i)
	}
	for i, x := range []struct {
		l, h string
		hi   bool
	}{
		{"All products", "/store", false}, {"Cheap games", "/store?type=game&max=5&sort=popularity", false}, {"Gift cards", "/store?type=gift-card", false},
		{"Subscriptions", "/store?type=subscription", false}, {"RPG", "/store?genre=rpg", false}, {"Co-op", "/store?genre=co-op", false},
		{"Hot deals", "/store?sort=discount", true},
	} {
		b.Queue(`INSERT INTO nav_links (label, href, highlight, position) VALUES ($1,$2,$3,$4)`, x.l, x.h, x.hi, i)
	}
}

var artColors = []struct{ match, a, b string }{
	{"steam", "#1b2838", "#2a6f97"}, {"playstation", "#00246b", "#0070d1"}, {"xbox", "#0b3d0b", "#107c10"}, {"nintendo", "#7a0009", "#e60012"},
	{"amazon", "#232f3e", "#ff9900"}, {"apple", "#2b2b30", "#a2aaad"}, {"netflix", "#141414", "#b20710"}, {"spotify", "#0b2f19", "#1db954"},
	{"roblox", "#232527", "#5a6270"}, {"fortnite", "#2b1a66", "#00b3ff"},
}

// Art draws a plain cover for products without artwork, so gift cards need no image files.
func Art(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	a, b := "#351183", "#7a4edf"
	for _, c := range artColors {
		if strings.Contains(slug, c.match) {
			a, b = c.a, c.b
			break
		}
	}
	words := strings.Split(strings.ToUpper(strings.ReplaceAll(slug, "-", " ")), " ")
	var lines []string
	for _, x := range words {
		if x == "KEY" || x == "EUROPE" || x == "GLOBAL" || x == "SUBSCRIPTION" {
			continue
		}
		if n := len(lines); n > 0 && len(lines[n-1])+len(x) < 11 {
			lines[n-1] += " " + x
		} else if n < 6 {
			lines = append(lines, x)
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 300 420"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop stop-color="%s"/><stop offset="1" stop-color="%s"/></linearGradient></defs><rect width="300" height="420" fill="url(#g)"/><circle cx="250" cy="70" r="120" fill="#fff" opacity=".07"/><circle cx="40" cy="390" r="150" fill="#fff" opacity=".06"/>`, a, b)
	for i, l := range lines {
		fmt.Fprintf(&sb, `<text x="26" y="%d" fill="#fff" font-family="Arial,sans-serif" font-weight="800" font-size="34">%s</text>`, 180+i*42-len(lines)*12, html.EscapeString(l))
	}
	sb.WriteString(`</svg>`)
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write([]byte(sb.String()))
}
