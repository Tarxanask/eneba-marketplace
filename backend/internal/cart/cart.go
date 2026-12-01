// Package cart: a server-side cart that works before sign-in and is adopted at sign-in.
package cart

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"

	"eneba-marketplace/internal/auth"
	"eneba-marketplace/internal/httpx"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	cookieName = "cart"
	MaxQty     = 10
)

type Service struct {
	DB     *pgxpool.Pool
	Secure bool
}

type Item struct {
	OfferID   int64  `json:"offerId"`
	Slug      string `json:"slug"`
	Title     string `json:"title"`
	CoverURL  string `json:"coverUrl"`
	Platform  string `json:"platform"`
	Region    string `json:"region"`
	Seller    string `json:"seller"`
	UnitCents int    `json:"unitCents"`
	ListCents int    `json:"listCents"`
	Qty       int    `json:"qty"`
	Stock     int    `json:"stock"`
	Available bool   `json:"available"`
}

// mine counts keys the caller's own unpaid order is holding. They still count as stock for that buyer:
// otherwise going back from payment to the cart would show the last key as sold out to its holder.
const mine = `(SELECT count(*)::int FROM offer_keys k JOIN order_items oi ON oi.id = k.order_item_id JOIN orders po ON po.id = oi.order_id
	WHERE k.offer_id = lo.id AND k.status = 'reserved' AND po.status = 'pending' AND po.user_id = $2)`

func userID(ctx context.Context) int64 {
	if u := auth.From(ctx); u != nil {
		return u.ID
	}
	return 0
}

type Cart struct {
	Items      []Item `json:"items"`
	Count      int    `json:"count"`
	TotalCents int    `json:"totalCents"`
	// Ready is false when some line can't be bought as it stands.
	Ready bool `json:"ready"`
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.Handle("GET /api/cart", httpx.Handler(s.get))
	mux.Handle("POST /api/cart/items", httpx.Handler(s.add))
	mux.Handle("PATCH /api/cart/items/{offer}", httpx.Handler(s.setQty))
	mux.Handle("DELETE /api/cart/items/{offer}", httpx.Handler(s.remove))
}

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// resolve finds the caller's cart id. With create=false it returns "" when there is none.
func (s *Service) resolve(w http.ResponseWriter, r *http.Request, create bool) (id string, err error) {
	ctx := r.Context()
	if u := auth.From(ctx); u != nil {
		err = s.DB.QueryRow(ctx, `SELECT id::text FROM carts WHERE user_id = $1`, u.ID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			if !create {
				return "", nil
			}
			err = s.DB.QueryRow(ctx, `INSERT INTO carts (user_id) VALUES ($1)
				ON CONFLICT (user_id) DO UPDATE SET updated_at = now() RETURNING id::text`, u.ID).Scan(&id)
		}
		return id, err
	}
	if c, cerr := r.Cookie(cookieName); cerr == nil && uuidRe.MatchString(c.Value) {
		// "user_id IS NULL": a guest cookie can never open somebody's account cart.
		err = s.DB.QueryRow(ctx, `SELECT id::text FROM carts WHERE id = $1 AND user_id IS NULL`, c.Value).Scan(&id)
		if err == nil || !errors.Is(err, pgx.ErrNoRows) {
			return id, err
		}
	}
	if !create {
		return "", nil
	}
	if err = s.DB.QueryRow(ctx, `INSERT INTO carts DEFAULT VALUES RETURNING id::text`).Scan(&id); err == nil {
		s.setCookie(w, id, 30*24*3600)
	}
	return id, err
}

func (s *Service) setCookie(w http.ResponseWriter, v string, age int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: v, Path: "/", MaxAge: age,
		HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteLaxMode})
}

func (s *Service) load(ctx context.Context, id string) (Cart, error) {
	c := Cart{Items: []Item{}}
	if id == "" {
		return c, nil
	}
	rows, err := s.DB.Query(ctx, `
		SELECT o.id, p.slug, p.title, p.cover_url, pl.name, rg.name, se.name, o.price_cents, p.list_price_cents, ci.qty,
		       coalesce(lo.stock + `+mine+`, 0), coalesce(lo.stock + `+mine+`, 0) >= ci.qty
		FROM cart_items ci JOIN offers o ON o.id = ci.offer_id JOIN products p ON p.id = o.product_id
		JOIN platforms pl ON pl.slug = p.platform JOIN regions rg ON rg.slug = p.region
		JOIN sellers se ON se.id = o.seller_id LEFT JOIN live_offers lo ON lo.id = o.id
		WHERE ci.cart_id = $1 ORDER BY ci.added_at, o.id`, id, userID(ctx))
	if err != nil {
		return c, err
	}
	c.Items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Item])
	c.Ready = len(c.Items) > 0
	for _, it := range c.Items {
		c.Count += it.Qty
		c.TotalCents += it.Qty * it.UnitCents
		c.Ready = c.Ready && it.Available
	}
	return c, err
}

func (s *Service) respond(w http.ResponseWriter, r *http.Request, id string) error {
	c, err := s.load(r.Context(), id)
	if err != nil {
		return err
	}
	return httpx.JSON(w, 200, c)
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) error {
	id, err := s.resolve(w, r, false)
	if err != nil {
		return err
	}
	return s.respond(w, r, id)
}

func (s *Service) stock(ctx context.Context, offer int64) (int, error) {
	var n int
	err := s.DB.QueryRow(ctx, `SELECT lo.stock + `+mine+` FROM live_offers lo WHERE lo.id = $1`, offer, userID(ctx)).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, httpx.ErrNotFound
	}
	return n, err
}

func limitErr(limit int) error {
	if limit == 0 {
		return httpx.Err(409, "out_of_stock", "This offer just sold out.")
	}
	return &httpx.Error{Status: 409, Code: "quantity_limit",
		Message: "You can buy up to " + strconv.Itoa(limit) + " from this offer.", Details: map[string]int{"max": limit}}
}

func (s *Service) add(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		OfferID int64 `json:"offerId"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	stock, err := s.stock(r.Context(), in.OfferID)
	if err != nil {
		return err
	}
	limit := min(stock, MaxQty)
	if limit == 0 {
		return limitErr(0)
	}
	id, err := s.resolve(w, r, true)
	if err != nil {
		return err
	}
	tag, err := s.DB.Exec(r.Context(), `INSERT INTO cart_items (cart_id, offer_id, qty) VALUES ($1,$2,1)
		ON CONFLICT (cart_id, offer_id) DO UPDATE SET qty = cart_items.qty + 1 WHERE cart_items.qty < $3`, id, in.OfferID, limit)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return limitErr(limit)
	}
	return s.respond(w, r, id)
}

func (s *Service) setQty(w http.ResponseWriter, r *http.Request) error {
	offer, _ := strconv.ParseInt(r.PathValue("offer"), 10, 64)
	var in struct {
		Qty int `json:"qty"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	stock, err := s.stock(r.Context(), offer)
	if err != nil {
		return err
	}
	if limit := min(stock, MaxQty); in.Qty < 1 || in.Qty > limit {
		return limitErr(limit)
	}
	id, err := s.resolve(w, r, false)
	if err != nil {
		return err
	}
	if id == "" {
		return httpx.ErrNotFound
	}
	if _, err := s.DB.Exec(r.Context(), `UPDATE cart_items SET qty = $3 WHERE cart_id = $1 AND offer_id = $2`, id, offer, in.Qty); err != nil {
		return err
	}
	return s.respond(w, r, id)
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request) error {
	offer, _ := strconv.ParseInt(r.PathValue("offer"), 10, 64)
	id, err := s.resolve(w, r, false)
	if err != nil {
		return err
	}
	if id != "" {
		if _, err := s.DB.Exec(r.Context(), `DELETE FROM cart_items WHERE cart_id = $1 AND offer_id = $2`, id, offer); err != nil {
			return err
		}
	}
	return s.respond(w, r, id)
}

// Adopt moves a guest cart into the account cart. Hooked into sign-in.
func (s *Service) Adopt(w http.ResponseWriter, r *http.Request, userID int64) error {
	c, err := r.Cookie(cookieName)
	if err != nil || !uuidRe.MatchString(c.Value) {
		return nil
	}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var guest, mine string
		// Lock it, so two sign-ins in parallel can't both merge the same cart.
		err := tx.QueryRow(ctx, `SELECT id::text FROM carts WHERE id = $1 AND user_id IS NULL FOR UPDATE`, c.Value).Scan(&guest)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO carts (user_id) VALUES ($1)
			ON CONFLICT (user_id) DO UPDATE SET updated_at = now() RETURNING id::text`, userID).Scan(&mine); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO cart_items (cart_id, offer_id, qty, added_at)
			SELECT $1, offer_id, qty, added_at FROM cart_items WHERE cart_id = $2
			ON CONFLICT (cart_id, offer_id) DO UPDATE SET qty = least(cart_items.qty + excluded.qty, $3)`, mine, guest, MaxQty); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM carts WHERE id = $1`, guest)
		return err
	})
	if err == nil {
		s.setCookie(w, "", -1)
	}
	return err
}
