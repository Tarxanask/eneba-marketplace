package checkout

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"eneba-marketplace/internal/auth"
	"eneba-marketplace/internal/httpx"
	"eneba-marketplace/internal/payment"

	"github.com/jackc/pgx/v5"
)

type Key struct {
	ID         int64      `json:"id"`
	RevealedAt *time.Time `json:"revealedAt"`
	Code       string     `json:"code,omitempty"` // only once the buyer has revealed it
}

type Line struct {
	ID        int64  `json:"id"`
	Slug      string `json:"slug"`
	Title     string `json:"title"`
	CoverURL  string `json:"coverUrl"`
	Seller    string `json:"seller"`
	UnitCents int    `json:"unitCents"`
	Qty       int    `json:"qty"`
	Platform  string `json:"platform"`
	Activate  string `json:"activationNote"`
	Keys      []Key  `json:"keys"`
}

type Order struct {
	Number        string     `json:"number"`
	Status        string     `json:"status"`
	TotalCents    int        `json:"totalCents"`
	CreatedAt     time.Time  `json:"createdAt"`
	ReservedUntil time.Time  `json:"reservedUntil"`
	SecondsLeft   int        `json:"secondsLeft"` // server-computed, so a wrong client clock doesn't matter
	PaidAt        *time.Time `json:"paidAt"`
	Card          string     `json:"card"`
	Lines         []Line     `json:"lines"`
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.Handle("GET /api/payment/test-cards", httpx.Handler(func(w http.ResponseWriter, r *http.Request) error {
		return httpx.JSON(w, 200, payment.Cards)
	}))
	mux.Handle("POST /api/orders", auth.Required(s.create))
	mux.Handle("GET /api/orders", auth.Required(s.list))
	mux.Handle("GET /api/orders/{number}", auth.Required(s.get))
	mux.Handle("POST /api/orders/{number}/pay", auth.Required(s.pay))
	mux.Handle("POST /api/orders/{number}/cancel", auth.Required(s.cancel))
	mux.Handle("POST /api/orders/{number}/keys/{key}/reveal", auth.Required(s.reveal))
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		IdempotencyKey string `json:"idempotencyKey"`
		TotalCents     int    `json:"totalCents"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	if n := len(in.IdempotencyKey); n < 8 || n > 64 {
		return httpx.Err(400, "bad_request", "idempotencyKey must be 8 to 64 characters.")
	}
	u := auth.From(r.Context())
	number, err := s.Create(r.Context(), u.ID, in.IdempotencyKey, in.TotalCents)
	if err != nil {
		return err
	}
	return s.respond(w, r, number, http.StatusCreated)
}

func (s *Service) pay(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Token string `json:"token"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	number := r.PathValue("number")
	if err := s.Pay(r.Context(), auth.From(r.Context()).ID, number, in.Token); err != nil {
		return err
	}
	return s.respond(w, r, number, 200)
}

func (s *Service) cancel(w http.ResponseWriter, r *http.Request) error {
	number := r.PathValue("number")
	if err := s.Cancel(r.Context(), auth.From(r.Context()).ID, number); err != nil {
		return err
	}
	return s.respond(w, r, number, 200)
}

func (s *Service) reveal(w http.ResponseWriter, r *http.Request) error {
	id, err := strconv.ParseInt(r.PathValue("key"), 10, 64)
	if err != nil {
		return httpx.ErrNotFound
	}
	code, err := s.Reveal(r.Context(), auth.From(r.Context()).ID, r.PathValue("number"), id)
	if err != nil {
		return err
	}
	return httpx.JSON(w, 200, map[string]string{"code": code})
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) error {
	return s.respond(w, r, r.PathValue("number"), 200)
}

func (s *Service) respond(w http.ResponseWriter, r *http.Request, number string, status int) error {
	list, err := s.load(r.Context(), auth.From(r.Context()).ID, number)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return httpx.ErrNotFound
	}
	return httpx.JSON(w, status, list[0])
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) error {
	list, err := s.load(r.Context(), auth.From(r.Context()).ID, "")
	if err != nil {
		return err
	}
	return httpx.JSON(w, 200, list)
}

// load reads one order (number set) or the 50 latest, always scoped to the user.
func (s *Service) load(ctx context.Context, userID int64, number string) ([]Order, error) {
	out := []Order{}
	at := map[int64]int{} // order id -> index in out
	ids := []int64{}

	rows, err := s.DB.Query(ctx, `
		SELECT o.id, o.number, CASE WHEN o.status = 'pending' AND o.reserved_until < now() THEN 'expired' ELSE o.status END,
		       o.total_cents, o.created_at, o.reserved_until,
		       greatest(0, extract(epoch FROM o.reserved_until - now()))::int, o.paid_at,
		       coalesce((SELECT card_brand || ' ' || card_last4 FROM payments p WHERE p.order_id = o.id AND p.status = 'succeeded'), '')
		FROM orders o WHERE o.user_id = $1 AND ($2 = '' OR o.number = $2)
		ORDER BY o.created_at DESC LIMIT 50`, userID, number)
	if err != nil {
		return nil, err
	}
	var id int64
	var o Order
	if _, err = pgx.ForEachRow(rows, []any{&id, &o.Number, &o.Status, &o.TotalCents, &o.CreatedAt, &o.ReservedUntil, &o.SecondsLeft, &o.PaidAt, &o.Card}, func() error {
		o.Lines = []Line{}
		at[id] = len(out)
		ids = append(ids, id)
		out = append(out, o)
		return nil
	}); err != nil {
		return nil, err
	}

	rows, err = s.DB.Query(ctx, `
		SELECT oi.order_id, oi.id, p.slug, oi.title, p.cover_url, oi.seller_name, oi.unit_cents, oi.qty, pl.name, pl.activation_note
		FROM order_items oi JOIN products p ON p.id = oi.product_id JOIN platforms pl ON pl.slug = p.platform
		WHERE oi.order_id = ANY($1) ORDER BY oi.id`, ids)
	if err != nil {
		return nil, err
	}
	var l Line
	type pos struct{ order, line int }
	lineAt := map[int64]pos{}
	if _, err = pgx.ForEachRow(rows, []any{&id, &l.ID, &l.Slug, &l.Title, &l.CoverURL, &l.Seller, &l.UnitCents, &l.Qty, &l.Platform, &l.Activate}, func() error {
		l.Keys = []Key{}
		ord := &out[at[id]]
		lineAt[l.ID] = pos{at[id], len(ord.Lines)}
		ord.Lines = append(ord.Lines, l)
		return nil
	}); err != nil {
		return nil, err
	}

	// Only sold keys of paid orders, and the code only if the buyer already revealed it.
	rows, err = s.DB.Query(ctx, `
		SELECT k.order_item_id, k.id, k.revealed_at, CASE WHEN k.revealed_at IS NOT NULL THEN k.code_enc END
		FROM offer_keys k JOIN order_items oi ON oi.id = k.order_item_id
		WHERE oi.order_id = ANY($1) AND k.status = 'sold' ORDER BY k.id`, ids)
	if err != nil {
		return nil, err
	}
	var k Key
	var enc []byte
	_, err = pgx.ForEachRow(rows, []any{&id, &k.ID, &k.RevealedAt, &enc}, func() error {
		k.Code = ""
		if enc != nil {
			code, err := s.Vault.Open(enc)
			if err != nil {
				return err
			}
			k.Code = code
		}
		p := lineAt[id]
		line := &out[p.order].Lines[p.line]
		line.Keys = append(line.Keys, k)
		return nil
	})
	return out, err
}
