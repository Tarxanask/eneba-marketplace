// Package catalog: the store listing with facets, search suggestions and product pages.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"eneba-marketplace/internal/httpx"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct{ DB *pgxpool.Pool }

// Card is what every product grid in the app shows.
type Card struct {
	ID         int64  `json:"id"`
	Slug       string `json:"slug"`
	Title      string `json:"title"`
	CoverURL   string `json:"coverUrl"`
	Type       string `json:"type"`
	Platform   string `json:"platform"`
	PlatformID string `json:"platformId"`
	Region     string `json:"region"`
	ListCents  int    `json:"listCents"`
	PriceCents *int   `json:"priceCents"` // null = sold out
	OfferID    *int64 `json:"offerId"`
	OfferCount int    `json:"offerCount"`
	Discount   int    `json:"discount"`
}

const cardCols = `c.id, c.slug, c.title, c.cover_url, c.type, c.platform_name, c.platform, c.region_name,
	c.list_price_cents, c.price_cents, c.offer_id, c.offer_count, c.discount`

// Cards runs "SELECT <card> FROM product_cards c <tail>". tail is always our own SQL, values go in args.
func (s *Service) Cards(ctx context.Context, tail string, args ...any) ([]Card, error) {
	rows, err := s.DB.Query(ctx, `SELECT `+cardCols+` FROM product_cards c `+tail, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Card])
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.Handle("GET /api/products", httpx.Handler(s.listing))
	mux.Handle("GET /api/products/{slug}", httpx.Handler(s.product))
	mux.Handle("GET /api/search/suggest", httpx.Handler(s.suggest))
}

// ---------- store listing ----------

// facets: each is a multi-select filter. Values inside one are OR, facets between them are AND.
var facets = []struct{ key, label, cond, count string }{
	{"type", "Type", `c.type = ANY(%s)`,
		`SELECT t.slug, t.name, count(*) FROM f c JOIN product_types t ON t.slug = c.type GROUP BY 1, 2`},
	{"platform", "Platforms", `c.platform = ANY(%s)`,
		`SELECT t.slug, t.name, count(*) FROM f c JOIN platforms t ON t.slug = c.platform GROUP BY 1, 2`},
	{"region", "Regions", `c.region = ANY(%s)`,
		`SELECT t.slug, t.name, count(*) FROM f c JOIN regions t ON t.slug = c.region GROUP BY 1, 2`},
	{"os", "Operating system", `c.os && %s`,
		`SELECT lower(o), o, count(*) FROM f c, unnest(c.os) o GROUP BY 1, 2`},
	{"genre", "Genres", `EXISTS (SELECT 1 FROM product_genres g WHERE g.product_id = c.id AND g.genre = ANY(%s))`,
		`SELECT t.slug, t.name, count(*) FROM f c JOIN product_genres g ON g.product_id = c.id JOIN genres t ON t.slug = g.genre GROUP BY 1, 2`},
}

type sortOpt struct {
	Value string `json:"value"`
	Label string `json:"label"`
	sql   string
}

var sorts = []sortOpt{
	{"popularity", "Popularity: Most popular", `c.popularity DESC`},
	{"price_asc", "Price: Low to high", `c.price_cents ASC NULLS LAST`},
	{"price_desc", "Price: High to low", `c.price_cents DESC NULLS LAST`},
	{"discount", "Discount: Biggest first", `c.discount DESC`},
	{"newest", "Release date: Newest first", `c.release_date DESC NULLS LAST`},
	{"name", "Name: A to Z", `c.title ASC`},
}

type FacetValue struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

type Facet struct {
	Key    string       `json:"key"`
	Label  string       `json:"label"`
	Values []FacetValue `json:"values"`
}

type Listing struct {
	Items   []Card    `json:"items"`
	Total   int       `json:"total"`
	Page    int       `json:"page"`
	Pages   int       `json:"pages"`
	Sort    string    `json:"sort"`
	Sorts   []sortOpt `json:"sorts"`
	Facets  []Facet   `json:"facets"`
	MinCent int       `json:"minCents"`
	MaxCent int       `json:"maxCents"`
	Fuzzy   bool      `json:"fuzzy"`
}

const perPage = 24

// query collects SQL conditions and their arguments.
type query struct {
	conds []string
	args  []any
}

func (q *query) add(cond string, v any) {
	q.args = append(q.args, v)
	q.conds = append(q.conds, fmt.Sprintf(cond, fmt.Sprintf("$%d", len(q.args))))
}

func (q *query) where() string {
	if len(q.conds) == 0 {
		return ""
	}
	return "WHERE " + strings.Join(q.conds, " AND ")
}

// build turns URL parameters into a filter. Passing skip leaves one facet out, which is how a
// facet keeps showing counts for its own unticked values.
func build(p url.Values, match *Match, skip string) *query {
	q := &query{}
	if match != nil {
		ids := match.IDs
		if ids == nil {
			ids = []int64{}
		}
		q.add(`c.id = ANY(%s)`, ids)
	}
	for _, f := range facets {
		if f.key == skip {
			continue
		}
		var vals []string
		for _, v := range strings.Split(p.Get(f.key), ",") {
			if v != "" {
				if f.key == "os" {
					v = osName(v)
				}
				vals = append(vals, v)
			}
		}
		if len(vals) > 0 {
			q.add(f.cond, vals)
		}
	}
	if skip != "price" {
		if n, ok := cents(p.Get("min")); ok {
			q.add(`c.price_cents >= %s`, n)
		}
		if n, ok := cents(p.Get("max")); ok {
			q.add(`c.price_cents <= %s`, n)
		}
	}
	return q
}

func osName(v string) string {
	for _, n := range []string{"Windows", "Mac", "Linux"} {
		if strings.EqualFold(n, v) {
			return n
		}
	}
	return v
}

// cents parses a price typed by a person, "12.5" or "12,50", into cents.
func cents(s string) (int, bool) {
	f, err := strconv.ParseFloat(strings.Replace(strings.TrimSpace(s), ",", ".", 1), 64)
	if err != nil || !(f >= 0 && f <= 1_000_000) { // written this way so NaN fails too
		return 0, false
	}
	return int(f*100 + 0.5), true
}

func (s *Service) listing(w http.ResponseWriter, r *http.Request) error {
	ctx, p := r.Context(), r.URL.Query()
	out := Listing{Sorts: sorts, Page: 1, Sort: "popularity"}

	var match *Match
	if strings.TrimSpace(p.Get("q")) != "" {
		m, err := s.Search(ctx, p.Get("q"))
		if err != nil {
			return err
		}
		match, out.Fuzzy = &m, m.Fuzzy
		out.Sorts = append([]sortOpt{{"relevance", "Relevance: Best match", ""}}, sorts...)
		out.Sort = "relevance"
	}
	for _, o := range out.Sorts {
		if o.Value == p.Get("sort") {
			out.Sort = o.Value
		}
	}

	q := build(p, match, "")
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM product_cards c `+q.where(), q.args...).Scan(&out.Total); err != nil {
		return err
	}
	out.Pages = max(1, (out.Total+perPage-1)/perPage)
	if n, err := strconv.Atoi(p.Get("page")); err == nil {
		out.Page = min(max(1, n), out.Pages)
	}

	order := ""
	for _, o := range sorts {
		if o.Value == out.Sort {
			order = o.sql
		}
	}
	if out.Sort == "relevance" {
		order = `array_position($1, c.id)` // $1 is the match, best first
	}
	// Sold-out products sink below buyable ones; id last keeps pages stable.
	tail := fmt.Sprintf(`%s ORDER BY (c.price_cents IS NULL), %s, c.id LIMIT %d OFFSET %d`, q.where(), order, perPage, (out.Page-1)*perPage)
	var err error
	if out.Items, err = s.Cards(ctx, tail, q.args...); err != nil {
		return err
	}

	for _, f := range facets {
		fq := build(p, match, f.key)
		rows, err := s.DB.Query(ctx, `WITH f AS (SELECT c.id, c.type, c.platform, c.region, c.os FROM product_cards c `+fq.where()+`) `+
			f.count+` ORDER BY 3 DESC, 2`, fq.args...)
		if err != nil {
			return err
		}
		vals, err := pgx.CollectRows(rows, pgx.RowToStructByPos[FacetValue])
		if err != nil {
			return err
		}
		out.Facets = append(out.Facets, Facet{f.key, f.label, vals})
	}
	pq := build(p, match, "price")
	if err := s.DB.QueryRow(ctx, `SELECT coalesce(min(c.price_cents),0), coalesce(max(c.price_cents),0) FROM product_cards c `+pq.where(), pq.args...).
		Scan(&out.MinCent, &out.MaxCent); err != nil {
		return err
	}
	return httpx.JSON(w, 200, out)
}

func (s *Service) suggest(w http.ResponseWriter, r *http.Request) error {
	m, err := s.Search(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		return err
	}
	items := []Card{}
	if len(m.IDs) > 0 {
		if items, err = s.Cards(r.Context(), `WHERE c.id = ANY($1) ORDER BY array_position($1, c.id) LIMIT 6`, m.IDs); err != nil {
			return err
		}
	}
	return httpx.JSON(w, 200, map[string]any{"items": items, "total": len(m.IDs), "fuzzy": m.Fuzzy})
}

// ---------- product page ----------

type Offer struct {
	ID         int64   `json:"id"`
	Seller     string  `json:"seller"`
	Rating     float64 `json:"rating"`
	Sales      int     `json:"sales"`
	Verified   bool    `json:"verified"`
	PriceCents int     `json:"priceCents"`
	Discount   int     `json:"discount"`
	Stock      int     `json:"stock"`
}

type Variant struct {
	Slug       string `json:"slug"`
	Platform   string `json:"platform"`
	Region     string `json:"region"`
	PriceCents *int   `json:"priceCents"`
}

type Genre struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type Product struct {
	Card
	Game           string    `json:"game"`
	Description    string    `json:"description"`
	Publisher      string    `json:"publisher"`
	ReleaseDate    *string   `json:"releaseDate"`
	HeroURL        string    `json:"heroUrl"`
	OS             []string  `json:"os"`
	TypeName       string    `json:"typeName"`
	RegionNote     string    `json:"regionNote"`
	ActivationNote string    `json:"activationNote"`
	Genres         []Genre   `json:"genres"`
	Offers         []Offer   `json:"offers"`
	Recommended    *int64    `json:"recommendedOfferId"`
	Variants       []Variant `json:"variants"`
	Related        []Card    `json:"related"`
}

func (s *Service) product(w http.ResponseWriter, r *http.Request) error {
	ctx, slug := r.Context(), r.PathValue("slug")
	cards, err := s.Cards(ctx, `WHERE c.slug = $1`, slug)
	if err != nil {
		return err
	}
	if len(cards) == 0 {
		return httpx.ErrNotFound
	}
	p := Product{Card: cards[0]}
	err = s.DB.QueryRow(ctx, `SELECT p.game, p.description, p.publisher, to_char(p.release_date, 'YYYY-MM-DD'), p.hero_url, p.os, t.name, r.note, pl.activation_note
		FROM products p JOIN product_types t ON t.slug = p.type JOIN regions r ON r.slug = p.region JOIN platforms pl ON pl.slug = p.platform
		WHERE p.id = $1`, p.ID).Scan(&p.Game, &p.Description, &p.Publisher, &p.ReleaseDate, &p.HeroURL, &p.OS, &p.TypeName, &p.RegionNote, &p.ActivationNote)
	if err != nil {
		return err
	}
	if p.Genres, err = collect[Genre](ctx, s.DB, `SELECT g.slug, g.name FROM product_genres pg JOIN genres g ON g.slug = pg.genre WHERE pg.product_id = $1 ORDER BY 2`, p.ID); err != nil {
		return err
	}
	if p.Offers, err = collect[Offer](ctx, s.DB, `
		SELECT lo.id, se.name, se.rating::float8, se.sales, se.verified, lo.price_cents,
		       greatest(0, round(100.0 * ($2 - lo.price_cents) / $2))::int, lo.stock
		FROM live_offers lo JOIN sellers se ON se.id = lo.seller_id
		WHERE lo.product_id = $1 AND lo.stock > 0 ORDER BY lo.price_cents, se.rating DESC`, p.ID, p.ListCents); err != nil {
		return err
	}
	if i := Recommend(p.Offers); i >= 0 {
		p.Recommended = &p.Offers[i].ID
	}
	if p.Variants, err = collect[Variant](ctx, s.DB, `SELECT slug, platform_name, region_name, price_cents FROM product_cards
		WHERE game = $1 AND type = $2 ORDER BY platform_name, region_name`, p.Game, p.Type); err != nil {
		return err
	}
	if p.Related, err = s.Cards(ctx, `
		JOIN (SELECT b.product_id, count(*) AS shared FROM product_genres a JOIN product_genres b USING (genre)
		      WHERE a.product_id = $1 GROUP BY 1) m ON m.product_id = c.id
		WHERE c.game <> $2 AND c.price_cents IS NOT NULL AND c.region = 'global'
		ORDER BY m.shared DESC, c.popularity DESC LIMIT 6`, p.ID, p.Game); err != nil {
		return err
	}
	return httpx.JSON(w, 200, p)
}

// Recommend picks the offer to feature: cheapest after charging a seller 4% for every rating point
// short of 10. A shaky seller has to be clearly cheaper to win the spot.
func Recommend(offers []Offer) int {
	best, bestCost := -1, 0.0
	for i, o := range offers {
		cost := float64(o.PriceCents) * (1 + (10-o.Rating)*0.04)
		if best < 0 || cost < bestCost {
			best, bestCost = i, cost
		}
	}
	return best
}

func collect[T any](ctx context.Context, db *pgxpool.Pool, sql string, args ...any) ([]T, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	if errors.Is(err, pgx.ErrNoRows) || out == nil {
		out = []T{}
	}
	return out, err
}
