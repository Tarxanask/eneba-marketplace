// Package checkout turns a cart into an order, reserves keys, takes payment and delivers.
//
// Order lifecycle:
//
//	cart --Create--> pending (keys reserved, 10 min) --Pay ok--> paid (keys sold)
//	                    |  Pay declined: stays pending, buyer can retry
//	                    |--Cancel / new checkout--> cancelled (keys released)
//	                    '--time runs out----------> expired   (keys released)
package checkout

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"eneba-marketplace/internal/httpx"
	"eneba-marketplace/internal/keyvault"
	"eneba-marketplace/internal/payment"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	DB       *pgxpool.Pool
	Vault    *keyvault.Vault
	Provider payment.Provider
	Hold     time.Duration // how long a pending order keeps its keys
}

var (
	ErrEmptyCart    = httpx.Err(http.StatusBadRequest, "empty_cart", "Your cart is empty.")
	ErrPriceChanged = httpx.Err(http.StatusConflict, "price_changed", "A price in your cart has changed. Review the new total and try again.")
	ErrNotPayable   = httpx.Err(http.StatusConflict, "order_closed", "This order has expired or was cancelled. Your cart is still there, so you can check out again.")
)

func newNumber() string {
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return "EN-" + base32.StdEncoding.EncodeToString(b)
}

// Create reserves keys for everything in the cart and returns the order number.
//
// idemKey makes retries safe: a double click or a retried request returns the same order.
// expectedCents is the total the buyer was looking at. If it no longer matches we stop rather
// than charge something they never saw.
func (s *Service) Create(ctx context.Context, userID int64, idemKey string, expectedCents int) (string, error) {
	var number string
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		// Serialise checkouts per user. Different users never wait on each other here.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, userID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `SELECT number FROM orders WHERE user_id = $1 AND idempotency_key = $2`, userID, idemKey).Scan(&number)
		if err == nil || !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		// One open reservation per buyer, otherwise it's free to hoard stock.
		if _, err := tx.Exec(ctx, `UPDATE orders SET status = 'cancelled' WHERE user_id = $1 AND status = 'pending'`, userID); err != nil {
			return err
		}
		if err := release(ctx, tx); err != nil {
			return err
		}

		type line struct {
			OfferID, ProductID int64
			Title, Seller      string
			Cents, Qty         int
			Active             bool
		}
		// Fixed offer order means two checkouts always take their locks in the same order.
		rows, err := tx.Query(ctx, `
			SELECT o.id, p.id, p.title, se.name, o.price_cents, ci.qty, o.active
			FROM carts c JOIN cart_items ci ON ci.cart_id = c.id JOIN offers o ON o.id = ci.offer_id
			JOIN products p ON p.id = o.product_id JOIN sellers se ON se.id = o.seller_id
			WHERE c.user_id = $1 ORDER BY o.id`, userID)
		if err != nil {
			return err
		}
		lines, err := pgx.CollectRows(rows, pgx.RowToStructByPos[line])
		if err != nil {
			return err
		}
		if len(lines) == 0 {
			return ErrEmptyCart
		}
		total := 0
		for _, l := range lines {
			total += l.Cents * l.Qty
		}
		if total != expectedCents {
			return ErrPriceChanged
		}

		number = newNumber()
		var orderID int64
		if err := tx.QueryRow(ctx, `INSERT INTO orders (number, user_id, idempotency_key, total_cents, reserved_until)
			VALUES ($1,$2,$3,$4,$5) RETURNING id`, number, userID, idemKey, total, time.Now().Add(s.Hold)).Scan(&orderID); err != nil {
			return err
		}
		for _, l := range lines {
			var itemID int64
			if err := tx.QueryRow(ctx, `INSERT INTO order_items (order_id, offer_id, product_id, title, seller_name, unit_cents, qty)
				VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, orderID, l.OfferID, l.ProductID, l.Title, l.Seller, l.Cents, l.Qty).Scan(&itemID); err != nil {
				return err
			}
			// SKIP LOCKED: buyers of the same offer each grab different keys without queueing,
			// and no key can be handed to two orders.
			tag, err := tx.Exec(ctx, `
				UPDATE offer_keys SET status = 'reserved', order_item_id = $1
				WHERE id IN (SELECT id FROM offer_keys WHERE offer_id = $2 AND status = 'available' AND $4
				             ORDER BY id LIMIT $3 FOR UPDATE SKIP LOCKED)`, itemID, l.OfferID, l.Qty, l.Active)
			if err != nil {
				return err
			}
			if int(tag.RowsAffected()) < l.Qty {
				return &httpx.Error{Status: http.StatusConflict, Code: "out_of_stock",
					Message: l.Title + " is no longer available in that quantity.", Details: map[string]int64{"offerId": l.OfferID}}
			}
		}
		return nil
	})
	return number, err
}

// release returns keys of closed, unpaid orders to the shelf.
func release(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `UPDATE offer_keys k SET status = 'available', order_item_id = NULL
		FROM order_items oi JOIN orders o ON o.id = oi.order_id
		WHERE k.order_item_id = oi.id AND k.status = 'reserved' AND o.status IN ('expired','cancelled')`)
	return err
}

// Sweep expires overdue orders. An order being paid right now is row-locked, so the UPDATE waits
// for that payment and then re-checks the status.
func (s *Service) Sweep(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE orders SET status = 'expired' WHERE status = 'pending' AND reserved_until < now()`)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		slog.Info("expired orders", "count", tag.RowsAffected())
		return release(ctx, tx)
	})
}

func (s *Service) RunSweeper(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.Sweep(ctx); err != nil && ctx.Err() == nil {
				slog.Error("sweep failed", "err", err)
			}
		}
	}
}

// Pay charges a pending order. Paying an already paid order is a no-op success.
func (s *Service) Pay(ctx context.Context, userID int64, number, token string) error {
	var declined *httpx.Error
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var id int64
		var status string
		var total int
		var expired bool
		err := tx.QueryRow(ctx, `SELECT id, status, total_cents, reserved_until < now() FROM orders
			WHERE number = $1 AND user_id = $2 FOR UPDATE`, number, userID).Scan(&id, &status, &total, &expired)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return httpx.ErrNotFound
		case err != nil:
			return err
		case status == "paid":
			return nil
		case status != "pending" || expired:
			return ErrNotPayable
		}

		// Holding the row lock over the charge is fine for an in-process simulator. A real provider
		// would be called outside the transaction and confirmed by webhook.
		res, err := s.Provider.Charge(ctx, token, total, number)
		if errors.Is(err, payment.ErrUnknownToken) {
			return httpx.Err(http.StatusUnprocessableEntity, "test_cards_only", "Only the listed test cards work here. Never use a real card.")
		}
		if err != nil {
			return err
		}
		state := "succeeded"
		if !res.OK() {
			state = "declined"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payments (order_id, provider, provider_ref, status, decline_code, amount_cents, card_brand, card_last4)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, id, s.Provider.Name(), res.Ref, state, res.DeclineCode, total, res.Brand, res.Last4); err != nil {
			return err
		}
		if !res.OK() {
			declined = httpx.Err(http.StatusPaymentRequired, res.DeclineCode, res.Message)
			return nil // commit, we want the declined attempt on record
		}
		for _, q := range []string{
			`UPDATE orders SET status = 'paid', paid_at = now() WHERE id = $1`,
			`UPDATE offer_keys SET status = 'sold' WHERE order_item_id IN (SELECT id FROM order_items WHERE order_id = $1)`,
			`UPDATE products p SET popularity = popularity + oi.qty FROM order_items oi WHERE oi.order_id = $1 AND oi.product_id = p.id`,
			// Only what was bought leaves the cart; something added meanwhile stays.
			`DELETE FROM cart_items ci USING carts c, orders o, order_items oi
			 WHERE o.id = $1 AND c.user_id = o.user_id AND ci.cart_id = c.id AND oi.order_id = o.id
			   AND oi.offer_id = ci.offer_id AND ci.qty <= oi.qty`,
			`UPDATE cart_items ci SET qty = ci.qty - oi.qty FROM carts c, orders o, order_items oi
			 WHERE o.id = $1 AND c.user_id = o.user_id AND ci.cart_id = c.id AND oi.order_id = o.id
			   AND oi.offer_id = ci.offer_id AND ci.qty > oi.qty`,
		} {
			if _, err := tx.Exec(ctx, q, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if declined != nil {
		return declined
	}
	return nil
}

func (s *Service) Cancel(ctx context.Context, userID int64, number string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE orders SET status = 'cancelled' WHERE number = $1 AND user_id = $2 AND status = 'pending'`, number, userID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.ErrNotFound
		}
		return release(ctx, tx)
	})
}

// Reveal decrypts one key for its owner and remembers the first time it was viewed.
func (s *Service) Reveal(ctx context.Context, userID int64, number string, keyID int64) (string, error) {
	var enc []byte
	err := s.DB.QueryRow(ctx, `
		UPDATE offer_keys k SET revealed_at = coalesce(k.revealed_at, now())
		FROM order_items oi JOIN orders o ON o.id = oi.order_id
		WHERE k.id = $1 AND k.order_item_id = oi.id AND k.status = 'sold'
		  AND o.number = $2 AND o.user_id = $3 AND o.status = 'paid'
		RETURNING k.code_enc`, keyID, number, userID).Scan(&enc)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", httpx.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return s.Vault.Open(enc)
}
