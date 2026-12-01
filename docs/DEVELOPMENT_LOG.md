# Development Log

Stage-by-stage prompts and responses reconstructing how this Eneba-style digital game key marketplace was built, from initial scoping and design tokens through backend, frontend, testing, and deployment.

---

## Stage 1: Scope, Stack & Design System Discovery

**Prompt:**
> We're building an Eneba-style digital game key marketplace for an internship take-home. Review the goal and let's lock in the stack, scope, and visual design tokens from `eneba.com` so it looks and feels like Eneba. Use Go for the backend.

**Response:**
Agreed on the stack: **Go** (standard library `net/http` with `pgx/v5`), **PostgreSQL 17**, and **React 19 + TypeScript + Vite** (with `react-router` and `@tanstack/react-query`).

Instead of building thin versions of secondary features (seller dashboards, reviews, wishlists, cashback, multi-currency, email), we'll go deep on three core areas:
1. **Checkout & key delivery** (atomic key reservations, idempotency, simulated payments, encrypted keys).
2. **Search & faceted store** (typo-tolerant search, live facet counts, URL-driven state).
3. **Modular homepage blocks** (database-driven layout and per-block endpoints).

For the UI, I inspected `eneba.com` computed styles and extracted the core design tokens:
- **Font:** `Metropolis` (400, 600, 700, 800)
- **Colors:** `#4618AC` primary background, `#351183` nav/row surface, `#1F0A4D` dark card/footer surface, `#5929CC` panel/buybox, `#FAD318` primary CTA yellow, `#63E3C2` teal accent/borders, `#84E916` discount green
- **Shape:** Square corners on buttons, cards, and inputs; high-contrast dark theme.

---

## Stage 2: Database Schema, Migrations & Key Encryption

**Prompt:**
> Design the PostgreSQL schema, embedded migration runner, and encryption layer for game keys. Stock should be derived from actual keys rather than a mutable counter column.

**Response:**
Created the database layer and key vault:
- **`backend/internal/db/migrations/001_init.sql`**:
  - Enabled `pg_trgm`, `unaccent`, and `fuzzystrmatch` extensions, plus an immutable `search_norm(text)` SQL function to strip accents, apostrophes, and punctuation consistently for both indexed documents and queries.
  - **Catalog:** `platforms`, `regions`, `genres`, `product_types`, `products` (with stored generated columns `search_doc` and `game_norm`, plus a GIN trigram index), `product_genres`, `sellers`, and `offers` (`UNIQUE (product_id, seller_id)`).
  - **Keys & Stock:** `offer_keys` stores one row per key with `code_enc` (`bytea`), `status` (`available` | `reserved` | `sold`), and a check constraint enforcing `(status = 'available') = (order_item_id IS NULL)`. `live_offers` and `product_cards` views compute live stock and lowest active price with `LATERAL` joins instead of maintaining a separate counter column.
  - **Users & Cart:** `users`, `sessions` (storing `token_hash` as SHA-256 `bytea`), `carts` (nullable `user_id` for guest carts), and `cart_items`.
  - **Orders & Payments:** `orders` (with `UNIQUE (user_id, idempotency_key)`), `order_items` (snapshotting `title`, `seller_name`, `unit_cents`), and `payments` (with a partial unique index `payments_one_success ON payments (order_id) WHERE status = 'succeeded'`).
  - **CMS/Homepage:** `home_blocks`, `banners`, `category_tiles`, `nav_links`.
- **`backend/internal/db/db.go`**: `Open` retries connections up to 30 times for container/cold-DB startup, and `Migrate` embeds `migrations/*.sql` and coordinates with `pg_advisory_xact_lock(7231)`.
- **`backend/internal/keyvault/vault.go`**: `Vault` hashes `KEY_SECRET` (minimum 16 chars) with SHA-256 and encrypts/decrypts keys using **AES-256-GCM** (`Seal` / `Open`).

---

## Stage 3: HTTP Plumbing, Auth & Sessions

**Prompt:**
> Build the shared HTTP utilities (JSON responses, error mapping, CSRF protection, rate limiting) and the authentication package with registration, login, logout, and session middleware.

**Response:**
Implemented `httpx` and `auth`:
- **`backend/internal/httpx/httpx.go`**:
  - `Handler` wrapper that maps `*httpx.Error` to structured JSON (`{"error": {"code", "message", "details"}}`) and logs unexpected errors as 500s.
  - `Decode` caps request bodies at 64 KiB and sets `DisallowUnknownFields()`.
  - `CSRF` middleware rejects non-GET/HEAD requests unless `Content-Type` is `application/json` and `Origin` (when present) matches either the request host or `FRONTEND_ORIGIN`.
  - `Limiter` provides an in-memory fixed-window rate limiter and `ClientIP` reads the last `X-Forwarded-For` hop.
- **`backend/internal/auth/auth.go`**:
  - `POST /api/auth/register`, `POST /api/auth/login`, `POST /api/auth/logout`, and `GET /api/auth/me`.
  - Validates email format, name length (2–60), and password length (8–72 bytes for bcrypt). Uses a precomputed `dummyHash` on unknown emails during login to avoid timing leaks.
  - Rate-limits login by IP (60 / 10m) and email (10 / 10m).
  - Generates 32-byte random session tokens, stores their SHA-256 hash in `sessions` for 30 days, sets an `HttpOnly`, `SameSite=Lax` cookie, and triggers an `OnSignIn` callback so the cart service can adopt guest carts.

---

## Stage 4: Catalog, Faceted Store Listing & Typo-Tolerant Search

**Prompt:**
> Implement the store listing endpoint with multi-select filters, live facet counts, sorting, pagination, and a search engine that handles partial words, aliases like `rdr2`, and typos.

**Response:**
Built `backend/internal/catalog/catalog.go` and `backend/internal/catalog/search.go`:
- **`GET /api/products`**:
  - Supports multi-select `type`, `platform`, `region`, `os`, and `genre` filters (OR within a facet, AND across facets), plus `min`/`max` price in EUR converted to cents, `sort` (`popularity`, `price_asc`, `price_desc`, `discount`, `newest`, `name`, or `relevance` when searching), and pagination (`24` per page, pushing sold-out items to the bottom).
  - Computes live facet counts using a `build(..., skip)` helper that omits the current facet's own filter so unticked options still show accurate counts.
- **`Search` (3-pass pipeline)** + **`GET /api/search/suggest`** (top 6 matches):
  - **Pass 1 (as typed):** Every normalized word matches `search_doc` (title + aliases), using prefix matching for `< 3` char words so short tokens like `"2"` or `"of"` don't match everywhere.
  - **Pass 2 (typos):** Uses `word_similarity` plus `levenshtein_less_equal` (`edits` helper) for words `>= 5` chars, and whole-query `word_similarity` for missing spaces like `"eldenring"`.
  - **Pass 3 (loose):** Falls back to `similarity` / `word_similarity` against `game_norm` and `search_doc` with score cutoffs to drop weak noise.
- **Fixed along the way:** Trigrams alone failed on `"baulders gate"` because the slip is near the start of the word; adding `levenshtein_less_equal` in `edits()` fixed it. Sound-alike queries such as `"holow nite"` remain a documented limitation.

---

## Stage 5: Product Page, Seller Offers & Recommendation Scoring

**Prompt:**
> Add the product detail endpoint returning all active seller offers, platform/region variants, related games, and a recommended offer calculation.

**Response:**
Added `GET /api/products/{slug}` in `backend/internal/catalog/catalog.go`:
- Returns product metadata, `regionNote`, `activationNote`, `genres`, `offers` (joined with `sellers` and `live_offers` where `stock > 0`), `variants` (other platform/region editions sharing the same `game` and `type`), and up to 6 `related` global products ranked by shared genre count and popularity.
- Implemented `Recommend(offers []Offer) int` to pick the featured offer by balancing price and seller rating: `PriceCents * (1 + (10 - Rating) * 0.04)`. A lower-rated seller has to be noticeably cheaper to beat a trusted seller.

---

## Stage 6: Seed Data & Fallback Artwork

**Prompt:**
> Create a deterministic seeder that populates an empty database with a realistic catalog of games, gift cards, sellers, encrypted keys, and homepage content, plus fallback cover art when external images fail.

**Response:**
Created `backend/internal/seed/games.txt` and `backend/internal/seed/seed.go`:
- Embedded `games.txt` containing 164 products across games, DLCs, gift cards, game points, and subscriptions, with Steam CDN cover/hero URLs and search aliases (`gta 5`, `rdr2`, etc.).
- `seed.Run` populates `platforms`, `regions`, `genres`, `product_types`, `sellers` (9 sellers with ratings and verified flags), `products`, `offers`, and roughly 8,000 encrypted `offer_keys` via `keyvault.Vault.Seal`.
- Also seeds `nav_links`, `category_tiles`, `banners`, and `home_blocks` so the entire homepage and header navigation are database-driven.
- Added `GET /api/art/{slug}` (`seed.Art`) to serve a generated SVG cover fallback whenever a third-party cover image is missing or fails to load.

---

## Stage 7: Modular Homepage Blocks & Navigation

**Prompt:**
> Build the homepage backend so `GET /api/home` only returns the block layout, and each block loads independently from its own endpoint and provider.

**Response:**
Implemented `backend/internal/home/home.go`:
- `GET /api/nav` serves header navigation links from `nav_links`.
- `GET /api/home` returns the ordered, enabled rows from `home_blocks` (`slug`, `type`, `title`).
- `GET /api/home/blocks/{slug}` looks up the block's `type` and `config` JSON and dispatches to its dedicated provider in the `providers` map: `banner`, `categories`, `best_sellers` (combining 30-day paid sales with popularity), `deals` (filtering by `minDiscount`), `collection` (configurable by `type`, `genre`, `newest`), `price_tiers` (under €5/€10/€20/€30 counts), and `sellers` (top verified sellers).
- **Fixed along the way:** `best_sellers`, `deals`, and `collection` initially showed the same game multiple times due to regional variants; added `SELECT DISTINCT ON (game)` subqueries so each title appears once per row.

---

## Stage 8: Checkout, Key Reservation, Payment Simulator & Delivery

**Prompt:**
> Implement the full checkout flow: reserving keys for 10 minutes, preventing double-selling and double-charges, simulating card payments, expiring stale holds, and revealing encrypted keys on demand.

**Response:**
Built `backend/internal/payment/payment.go`, `backend/internal/checkout/checkout.go`, and `backend/internal/checkout/http.go`:
- **Payment simulator (`payment.Simulated`)**: Exposes 4 public test cards (`GET /api/payment/test-cards`) — two succeeding (Visa/Mastercard), one declined (`card_declined`), and one with insufficient funds (`insufficient_funds`). Only card tokens are accepted; real card numbers are never collected.
- **Order creation (`Create`)**:
  - Locks the user row (`FOR UPDATE`) to serialize checkouts per buyer, checks `(user_id, idempotency_key)` for safe retries, cancels any prior `pending` order for that user (preventing stock hoarding), and verifies `total == expectedCents` (`ErrPriceChanged`).
  - Claims keys with `ORDER BY id LIMIT $3 FOR UPDATE SKIP LOCKED` so concurrent buyers grab distinct keys without blocking each other.
- **Payment (`Pay`)**:
  - Locks the order row (`FOR UPDATE`), treats already-`paid` orders as a no-op success, rejects `expired`/`cancelled` orders (`order_closed`), and records every attempt in `payments`.
  - On a declined card, the transaction commits the declined payment record and keeps the order `pending` so the buyer can retry without losing their reserved keys.
  - On success, marks the order `paid`, keys `sold`, bumps `products.popularity`, and removes/decrements only the purchased quantities from `cart_items`.
- **Expiry & Reveal**:
  - `RunSweeper` runs `Sweep` every 15 seconds to expire overdue `pending` orders and release their keys back to `available`.
  - `Reveal` (`POST /api/orders/{number}/keys/{key}/reveal`) verifies ownership and `paid` status, sets `revealed_at`, and decrypts `code_enc` via `Vault.Open`.

---

## Stage 9: Cart, Guest-to-Account Adoption & API Wiring

**Prompt:**
> Add the cart service so guests can add items before signing in and have their cart merged upon login/registration, then wire up `main.go` and Docker Compose.

**Response:**
Implemented `backend/internal/cart/cart.go`, `backend/cmd/api/main.go`, `backend/Dockerfile`, and `docker-compose.yml`:
- **Cart (`cart.Service`)**:
  - `GET /api/cart`, `POST /api/cart/items`, `PATCH /api/cart/items/{offer}`, `DELETE /api/cart/items/{offer}`.
  - Issues an `HttpOnly` `cart` UUID cookie for guests, strictly scoped with `user_id IS NULL`.
  - `Adopt` hooks into `auth.Service.OnSignIn` to lock the guest cart (`FOR UPDATE`), merge quantities into the user's cart (capped at `MaxQty = 10`), delete the guest cart, and clear the guest cookie.
- **Fixed along the way:** When a user had a `pending` order holding the last available key and navigated back to their cart, `live_offers.stock` showed `0` and marked their cart item unavailable. Added the `mine` subquery to include the caller's own `pending` reservations in their visible stock.
- **Wiring & Docker:** `main.go` connects `db`, `keyvault`, `auth`, `cart`, `catalog`, `home`, `checkout`, and `seed`, starts `orders.RunSweeper`, registers `/api/health`, and wraps the server in `logging` + `httpx.CSRF` + `accounts.Middleware`. `docker-compose.yml` defines `db` (Postgres 17), `api`, `web` (Node 22 / Vite), and a `test` profile (`golang:1.27-alpine`).

---

## Stage 10: Frontend Shell, Styling, Search Box & Homepage

**Prompt:**
> Build the React frontend shell matching the Eneba design system: global styles, API client, TanStack Query hooks, header with live search suggestions, and the block-driven homepage.

**Response:**
Created the frontend foundation:
- **`frontend/src/styles.css`**: Defined Eneba CSS variables, square buttons/cards, hover-reveal card actions (plus keyboard `:focus-visible` and touch `@media (hover: none)` support), skeleton shimmer animations, and responsive breakpoints at `1080px` and `800px`.
- **`frontend/src/api.ts` & `frontend/src/hooks.ts`**: Typed API wrapper (`ApiError` parsing backend error codes/details), `money()` EUR formatter, `useMe`, `useCart`, `useCartMutation`, `useSessionChanged`, `useDebounced`, `useCountdown` (driven by server `secondsLeft` so client clock skew doesn't matter), and `useToasts`.
- **`frontend/src/ui.tsx` & `frontend/src/layout.tsx`**: SVG `Icon` set, `Logo`, `Cover` with `/api/art/{slug}` `onError` fallback, `ProductCard`, and `Layout` with `SearchBox` (debounced `/api/search/suggest`, keyboard `ArrowUp`/`ArrowDown`/`Escape` combobox navigation, fuzzy-match notice) and `ScrollRestoration`.
- **`frontend/src/pages/home.tsx`**: `HomePage` fetches `/api/home` and renders each `HomeBlock` with its own query so one failing block returns `null` without taking down the page. Includes the interactive `Hero` accordion banner, `Categories`, `Grid`, `Tiers`, and `Sellers` views.

---

## Stage 11: Store, Product, Cart, Auth, Checkout & Orders Pages

**Prompt:**
> Build the remaining pages: store with URL-synced filters, product comparison page, auth forms, cart, checkout countdown/payment, and order history with key reveal.

**Response:**
Implemented all remaining routes in `frontend/src/main.tsx` and `frontend/src/pages/`:
- **`store.tsx`**: Reads/writes all filters, price range, sort, and page directly in `useSearchParams`. Includes removable filter chips, mobile slide-over filter drawer, fuzzy-search notice, and scroll-to-top on page change.
- **`product.tsx`**: Breadcrumbs, activation/region facts, platform/region `variants`, sortable `offers` list with `Recommended` badge, `Product details`, `How to activate`, `Similar products`, and a sticky buybox (docked to the bottom on mobile).
  - **Fixed along the way:** The `"more offers from"` price in the buybox initially included the featured offer itself; filtered `o.id !== best.id` to show the cheapest *other* offer.
- **`auth.tsx`**: `RequireAuth` wrapper plus `LoginPage`/`RegisterPage` with field-level server validation errors and a same-site regex check on `?next=` to prevent open redirects.
- **`cart.tsx` & `checkout.tsx`**: `CartPage` with quantity controls and savings summary; `StartCheckout` generating a per-visit `crypto.randomUUID()` idempotency key; `PayPage` with live reservation timer, test-card radio list, decline error handling, and cancel action.
  - **Fixed along the way:** A redirect after payment dropped the "Payment went through" banner; passed `state={{ fresh: !pay.isIdle }}` in `<Navigate>` to preserve it.
- **`orders.tsx`**: `OrdersPage` and `OrderPage` with status badges, masked keys, one-click `Reveal key` mutation updating the query cache, and clipboard copy with toast feedback.

---

## Stage 12: Integration Tests, Browser Walkthrough & Deployment Config

**Prompt:**
> Write integration tests against real Postgres covering concurrency, idempotency, expiry, and search, then add deployment configs for Render and Vercel and document the project.

**Response:**
Added comprehensive backend tests and deployment configuration:
- **`backend/internal/checkout/checkout_test.go`**:
  - `TestMain` creates a throwaway Postgres database per test run, migrates, and seeds it.
  - Concurrency & correctness tests: `TestFiftyBuyersFiveKeys` (50 goroutines competing for 5 keys), `TestDoubleClickMakesOneOrder` (10 parallel checkouts with the same idempotency key), `TestDoublePayChargesOnce` (10 parallel `Pay` calls), `TestDeclineKeepsReservationAndAllowsRetry`, `TestExpiryReleasesKeysAndBlocksPayment`, `TestOutOfStockReservesNothing`, `TestPriceChangeStopsCheckout`, `TestNewCheckoutReplacesOldReservation`, and `TestKeysAreOnlyForTheirBuyer`.
  - Search & recommendation tests: `TestSearch` (23-case table covering exact, case, partial, accents, aliases, typos, missing spaces, and junk queries) and `TestRecommendPrefersTrustedWhenPricesAreClose`.
- **Browser verification**: Walked through the full purchase flow in a browser at desktop and mobile sizes (guest cart -> registration -> declined card -> retry -> key reveal).
- **Deployment & docs**: Added `render.yaml` for the Go API, `frontend/vercel.json` for first-party `/api/*` rewrites (avoiding cross-site cookie/CORS issues), and updated `README.md` with architecture notes, security table, and known limits.
