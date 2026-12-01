// Package payment simulates a card provider behind the kind of interface a real one would have.
//
// The buyer picks a test card and only its token is sent. There is no card number field anywhere,
// so nobody can type a real card into a demo by mistake.
package payment

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
)

type TestCard struct {
	Number  string `json:"number"`
	Token   string `json:"token"`
	Brand   string `json:"brand"`
	Label   string `json:"label"`
	decline string
}

// Cards are the well-known public test numbers. None of them can be charged.
var Cards = []TestCard{
	{"4242424242424242", "tok_visa", "Visa", "Payment succeeds", ""},
	{"5555555555554444", "tok_mastercard", "Mastercard", "Payment succeeds", ""},
	{"4000000000000002", "tok_declined", "Visa", "Card is declined", "card_declined"},
	{"4000000000009995", "tok_no_funds", "Visa", "Insufficient funds", "insufficient_funds"},
}

var messages = map[string]string{
	"card_declined":      "Your card was declined. Try another card.",
	"insufficient_funds": "Your card has insufficient funds. Try another card.",
}

var ErrUnknownToken = errors.New("unknown payment token")

type Result struct{ Ref, Brand, Last4, DeclineCode, Message string }

func (r Result) OK() bool { return r.DeclineCode == "" }

type Provider interface {
	Name() string
	Charge(ctx context.Context, token string, amountCents int, idempotencyKey string) (Result, error)
}

type Simulated struct{}

func (Simulated) Name() string { return "simulated" }

func (Simulated) Charge(_ context.Context, token string, _ int, _ string) (Result, error) {
	for _, c := range Cards {
		if c.Token == token {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			return Result{"sim_" + hex.EncodeToString(b), c.Brand, c.Number[12:], c.decline, messages[c.decline]}, nil
		}
	}
	return Result{}, ErrUnknownToken
}
