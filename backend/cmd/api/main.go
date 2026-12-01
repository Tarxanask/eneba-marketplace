package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"eneba-marketplace/internal/auth"
	"eneba-marketplace/internal/cart"
	"eneba-marketplace/internal/catalog"
	"eneba-marketplace/internal/checkout"
	"eneba-marketplace/internal/db"
	"eneba-marketplace/internal/home"
	"eneba-marketplace/internal/httpx"
	"eneba-marketplace/internal/keyvault"
	"eneba-marketplace/internal/payment"
	"eneba-marketplace/internal/seed"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	vault, err := keyvault.New(os.Getenv("KEY_SECRET"))
	if err != nil {
		return err
	}
	pool, err := db.Open(ctx, env("DATABASE_URL", "postgres://market:market@localhost:5432/market"))
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	if os.Getenv("SEED") == "true" {
		if err := seed.Run(ctx, pool, vault); err != nil {
			return err
		}
	}

	secure := os.Getenv("COOKIE_SECURE") == "true"
	accounts := auth.New(pool, secure)
	carts := &cart.Service{DB: pool, Secure: secure}
	accounts.OnSignIn = carts.Adopt
	store := &catalog.Service{DB: pool}
	orders := &checkout.Service{DB: pool, Vault: vault, Provider: payment.Simulated{}, Hold: 10 * time.Minute}

	mux := http.NewServeMux()
	accounts.Routes(mux)
	carts.Routes(mux)
	store.Routes(mux)
	home.New(pool, store).Routes(mux)
	orders.Routes(mux)
	mux.HandleFunc("GET /api/art/{slug}", seed.Art)
	mux.Handle("GET /api/health", httpx.Handler(func(w http.ResponseWriter, r *http.Request) error {
		if err := pool.Ping(r.Context()); err != nil {
			return httpx.Err(503, "db_down", "Database is not reachable.")
		}
		return httpx.JSON(w, 200, map[string]string{"status": "ok"})
	}))
	mux.Handle("/api/", httpx.Handler(func(http.ResponseWriter, *http.Request) error { return httpx.ErrNotFound }))

	go orders.RunSweeper(ctx, 15*time.Second)

	srv := &http.Server{
		Addr:              ":" + env("PORT", "8080"),
		Handler:           logging(httpx.CSRF(os.Getenv("FRONTEND_ORIGIN"), accounts.Middleware(mux))),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	slog.Info("listening", "addr", srv.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		slog.Info("request", "method", r.Method, "path", r.URL.Path, "ms", time.Since(start).Milliseconds())
	})
}
