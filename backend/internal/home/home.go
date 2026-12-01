// Package home assembles the landing page.
//
// GET /api/home returns only the layout: which blocks, in what order. The frontend then loads every
// block from its own endpoint, so each one can be slow, cached or broken without touching the others.
// Adding a block of an existing type is an INSERT; a new type is one function in the providers map.
package home

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"eneba-marketplace/internal/catalog"
	"eneba-marketplace/internal/httpx"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type provider func(ctx context.Context, cfg json.RawMessage) (any, error)

type Service struct {
	DB        *pgxpool.Pool
	Catalog   *catalog.Service
	providers map[string]provider
}

func New(db *pgxpool.Pool, c *catalog.Service) *Service {
	s := &Service{DB: db, Catalog: c}
	s.providers = map[string]provider{
		"banner":       s.banners,
		"categories":   s.categories,
		"best_sellers": s.bestSellers,
		"deals":        s.deals,
		"collection":   s.collection,
		"price_tiers":  s.priceTiers,
		"sellers":      s.topSellers,
	}
	return s
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.Handle("GET /api/home", httpx.Handler(s.layout))
	mux.Handle("GET /api/home/blocks/{slug}", httpx.Handler(s.block))
	mux.Handle("GET /api/nav", httpx.Handler(s.nav))
}

type Block struct {
	Slug  string `json:"slug"`
	Type  string `json:"type"`
	Title string `json:"title"`
}

func (s *Service) layout(w http.ResponseWriter, r *http.Request) error {
	blocks, err := list[Block](r.Context(), s.DB, `SELECT slug, type, title FROM home_blocks WHERE enabled ORDER BY position`)
	if err != nil {
		return err
	}
	return httpx.JSON(w, 200, map[string]any{"blocks": blocks})
}

func (s *Service) block(w http.ResponseWriter, r *http.Request) error {
	var b Block
	var cfg json.RawMessage
	err := s.DB.QueryRow(r.Context(), `SELECT slug, type, title, config FROM home_blocks WHERE slug = $1 AND enabled`, r.PathValue("slug")).
		Scan(&b.Slug, &b.Type, &b.Title, &cfg)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	p, ok := s.providers[b.Type]
	if !ok {
		return httpx.ErrNotFound
	}
	data, err := p(r.Context(), cfg)
	if err != nil {
		return err
	}
	return httpx.JSON(w, 200, map[string]any{"slug": b.Slug, "type": b.Type, "title": b.Title, "data": data})
}

type NavLink struct {
	Label     string `json:"label"`
	Href      string `json:"href"`
	Highlight bool   `json:"highlight"`
}

func (s *Service) nav(w http.ResponseWriter, r *http.Request) error {
	links, err := list[NavLink](r.Context(), s.DB, `SELECT label, href, highlight FROM nav_links ORDER BY position`)
	if err != nil {
		return err
	}
	return httpx.JSON(w, 200, map[string]any{"links": links})
}

// ---------- providers, one per block type ----------

type Banner struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	CTA      string `json:"cta"`
	Href     string `json:"href"`
	ImageURL string `json:"imageUrl"`
}

func (s *Service) banners(ctx context.Context, _ json.RawMessage) (any, error) {
	return list[Banner](ctx, s.DB, `SELECT id, title, subtitle, cta, href, image_url FROM banners
		WHERE enabled AND coalesce(starts_at <= now(), true) AND coalesce(ends_at > now(), true) ORDER BY position`)
}

type Tile struct {
	Label string `json:"label"`
	Icon  string `json:"icon"`
	Href  string `json:"href"`
}

func (s *Service) categories(ctx context.Context, _ json.RawMessage) (any, error) {
	return list[Tile](ctx, s.DB, `SELECT label, icon, href FROM category_tiles ORDER BY position`)
}

type products struct {
	Href  string         `json:"href"` // "Show all"
	Items []catalog.Card `json:"items"`
}

func limitOf(n int) int {
	if n < 1 || n > 24 {
		return 6
	}
	return n
}

// bestSellers: real sales from the last 30 days first, popularity decides the rest. One card per game.
func (s *Service) bestSellers(ctx context.Context, cfg json.RawMessage) (any, error) {
	var c struct {
		Limit int `json:"limit"`
	}
	if err := json.Unmarshal(cfg, &c); err != nil {
		return nil, err
	}
	items, err := s.Catalog.Cards(ctx, `
		LEFT JOIN (SELECT oi.product_id, sum(oi.qty) AS sold FROM order_items oi JOIN orders o ON o.id = oi.order_id
		           WHERE o.status = 'paid' AND o.paid_at > now() - interval '30 days' GROUP BY 1) s ON s.product_id = c.id
		WHERE c.id IN (SELECT DISTINCT ON (game) id FROM product_cards WHERE price_cents IS NOT NULL AND type = 'game'
		               ORDER BY game, popularity DESC, id)
		ORDER BY coalesce(s.sold, 0) * 250 + c.popularity DESC, c.id LIMIT $1`, limitOf(c.Limit))
	return products{"/store?type=game&sort=popularity", items}, err
}

// deals: biggest discounts, one per game so a title's regions don't fill the row.
func (s *Service) deals(ctx context.Context, cfg json.RawMessage) (any, error) {
	var c struct {
		Limit       int `json:"limit"`
		MinDiscount int `json:"minDiscount"`
	}
	if err := json.Unmarshal(cfg, &c); err != nil {
		return nil, err
	}
	items, err := s.Catalog.Cards(ctx, `
		WHERE c.id IN (SELECT DISTINCT ON (game) id FROM product_cards WHERE price_cents IS NOT NULL AND discount >= $2
		               ORDER BY game, discount DESC, id)
		ORDER BY c.discount DESC, c.popularity DESC LIMIT $1`, limitOf(c.Limit), c.MinDiscount)
	return products{"/store?sort=discount", items}, err
}

// collection: any slice of the catalog described by config, e.g. {"type":"gift-card"}.
func (s *Service) collection(ctx context.Context, cfg json.RawMessage) (any, error) {
	var c struct {
		Type   string `json:"type"`
		Genre  string `json:"genre"`
		Newest bool   `json:"newest"`
		Limit  int    `json:"limit"`
		Href   string `json:"href"`
	}
	if err := json.Unmarshal(cfg, &c); err != nil {
		return nil, err
	}
	items, err := s.Catalog.Cards(ctx, `
		WHERE c.price_cents IS NOT NULL AND ($1 = '' OR c.type = $1)
		  AND ($2 = '' OR EXISTS (SELECT 1 FROM product_genres g WHERE g.product_id = c.id AND g.genre = $2))
		  AND (NOT $3 OR c.release_date <= current_date)
		  AND c.id IN (SELECT DISTINCT ON (game) id FROM product_cards WHERE price_cents IS NOT NULL ORDER BY game, popularity DESC, id)
		ORDER BY CASE WHEN $3 THEN c.release_date END DESC NULLS LAST, c.popularity DESC, c.id LIMIT $4`,
		c.Type, c.Genre, c.Newest, limitOf(c.Limit))
	return products{c.Href, items}, err
}

type Tier struct {
	MaxCents int    `json:"maxCents"`
	Count    int    `json:"count"`
	Href     string `json:"href"`
}

func (s *Service) priceTiers(ctx context.Context, cfg json.RawMessage) (any, error) {
	var c struct {
		Euros []int `json:"euros"`
	}
	if err := json.Unmarshal(cfg, &c); err != nil {
		return nil, err
	}
	return list[Tier](ctx, s.DB, `SELECT e * 100, (SELECT count(*)::int FROM product_cards WHERE type = 'game' AND price_cents <= e * 100),
		'/store?type=game&max=' || e FROM unnest($1::int[]) e ORDER BY e`, c.Euros)
}

type Seller struct {
	Name     string  `json:"name"`
	Rating   float64 `json:"rating"`
	Sales    int     `json:"sales"`
	Verified bool    `json:"verified"`
	Offers   int     `json:"offers"`
}

func (s *Service) topSellers(ctx context.Context, _ json.RawMessage) (any, error) {
	return list[Seller](ctx, s.DB, `SELECT se.name, se.rating::float8, se.sales, se.verified, count(lo.id)::int
		FROM sellers se JOIN live_offers lo ON lo.seller_id = se.id AND lo.stock > 0
		WHERE se.verified GROUP BY se.id ORDER BY se.rating DESC LIMIT 4`)
}

func list[T any](ctx context.Context, db *pgxpool.Pool, sql string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}
