// Package auth: accounts, server-side sessions and the middleware that resolves them.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"eneba-marketplace/internal/httpx"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

const (
	cookieName = "session"
	ttl        = 30 * 24 * time.Hour
)

type User struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

type Service struct {
	DB     *pgxpool.Pool
	Secure bool
	// OnSignIn runs after a session is created (the cart uses it to adopt a guest cart).
	OnSignIn func(w http.ResponseWriter, r *http.Request, userID int64) error
	byIP     *httpx.Limiter
	byEmail  *httpx.Limiter
}

func New(db *pgxpool.Pool, secure bool) *Service {
	return &Service{DB: db, Secure: secure,
		byIP: httpx.NewLimiter(60, 10*time.Minute), byEmail: httpx.NewLimiter(10, 10*time.Minute)}
}

type ctxKey struct{}

func From(ctx context.Context) *User {
	u, _ := ctx.Value(ctxKey{}).(*User)
	return u
}

func hash(token string) []byte { h := sha256.Sum256([]byte(token)); return h[:] }

func (s *Service) Middleware(next http.Handler) http.Handler {
	return httpx.Handler(func(w http.ResponseWriter, r *http.Request) error {
		if c, err := r.Cookie(cookieName); err == nil {
			var u User
			err := s.DB.QueryRow(r.Context(), `SELECT u.id, u.email, u.name FROM sessions s JOIN users u ON u.id = s.user_id
				WHERE s.token_hash = $1 AND s.expires_at > now()`, hash(c.Value)).Scan(&u.ID, &u.Email, &u.Name)
			switch {
			case err == nil:
				r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, &u))
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			}
		}
		next.ServeHTTP(w, r)
		return nil
	})
}

// Required wraps handlers that only make sense for a signed-in user.
func Required(h httpx.Handler) httpx.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		if From(r.Context()) == nil {
			return httpx.Err(http.StatusUnauthorized, "unauthorized", "Please log in to continue.")
		}
		return h(w, r)
	}
}

func (s *Service) Routes(mux *http.ServeMux) {
	mux.Handle("POST /api/auth/register", httpx.Handler(s.register))
	mux.Handle("POST /api/auth/login", httpx.Handler(s.login))
	mux.Handle("POST /api/auth/logout", httpx.Handler(s.logout))
	mux.Handle("GET /api/auth/me", httpx.Handler(func(w http.ResponseWriter, r *http.Request) error {
		return httpx.JSON(w, 200, map[string]any{"user": From(r.Context())})
	}))
}

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Name     string `json:"name"`
}

var errTooMany = httpx.Err(429, "too_many_attempts", "Too many attempts. Wait a few minutes and try again.")

func (s *Service) register(w http.ResponseWriter, r *http.Request) error {
	if !s.byIP.Allow(httpx.ClientIP(r)) {
		return errTooMany
	}
	var in credentials
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	in.Email, in.Name = strings.ToLower(strings.TrimSpace(in.Email)), strings.TrimSpace(in.Name)
	fields := map[string]string{}
	if a, err := mail.ParseAddress(in.Email); err != nil || a.Address != in.Email || len(in.Email) > 254 {
		fields["email"] = "Enter a valid email address."
	}
	if n := utf8.RuneCountInString(in.Name); n < 2 || n > 60 {
		fields["name"] = "Name must be 2 to 60 characters."
	}
	if utf8.RuneCountInString(in.Password) < 8 {
		fields["password"] = "Use at least 8 characters."
	} else if len(in.Password) > 72 { // bcrypt's limit
		fields["password"] = "Password is too long."
	}
	if len(fields) > 0 {
		return &httpx.Error{Status: 422, Code: "invalid", Message: "Please fix the highlighted fields.", Details: fields}
	}
	pw, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	u := User{Email: in.Email, Name: in.Name}
	err = s.DB.QueryRow(r.Context(), `INSERT INTO users (email, name, password_hash) VALUES ($1,$2,$3) RETURNING id`,
		in.Email, in.Name, string(pw)).Scan(&u.ID)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return &httpx.Error{Status: 409, Code: "email_taken", Message: "An account with this email already exists.",
			Details: map[string]string{"email": "Already registered. Try logging in."}}
	}
	if err != nil {
		return err
	}
	return s.signIn(w, r, u, http.StatusCreated)
}

// Compared against when the email is unknown, so both paths take as long.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("not-a-password"), bcrypt.DefaultCost)

func (s *Service) login(w http.ResponseWriter, r *http.Request) error {
	var in credentials
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if !s.byIP.Allow(httpx.ClientIP(r)) || !s.byEmail.Allow(in.Email) {
		return errTooMany
	}
	var u User
	pw := string(dummyHash)
	err := s.DB.QueryRow(r.Context(), `SELECT id, email, name, password_hash FROM users WHERE email = $1`, in.Email).
		Scan(&u.ID, &u.Email, &u.Name, &pw)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(pw), []byte(in.Password)) != nil || u.ID == 0 {
		return httpx.Err(401, "bad_credentials", "Wrong email or password.")
	}
	return s.signIn(w, r, u, http.StatusOK)
}

func (s *Service) signIn(w http.ResponseWriter, r *http.Request, u User, status int) error {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	if _, err := s.DB.Exec(r.Context(), `INSERT INTO sessions VALUES ($1,$2,$3)`, hash(token), u.ID, time.Now().Add(ttl)); err != nil {
		return err
	}
	s.setCookie(w, token, int(ttl.Seconds()))
	if s.OnSignIn != nil {
		if err := s.OnSignIn(w, r, u.ID); err != nil {
			return err
		}
	}
	return httpx.JSON(w, status, map[string]any{"user": u})
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(cookieName); err == nil {
		if _, err := s.DB.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash = $1`, hash(c.Value)); err != nil {
			return err
		}
	}
	s.setCookie(w, "", -1)
	return httpx.JSON(w, 200, map[string]any{"user": nil})
}

func (s *Service) setCookie(w http.ResponseWriter, v string, age int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: v, Path: "/", MaxAge: age,
		HttpOnly: true, Secure: s.Secure, SameSite: http.SameSiteLaxMode})
}
