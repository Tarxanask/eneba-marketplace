# Game key marketplace, Eneba style

Internship take-home: browse, search, compare sellers, pay (simulated) and get a digital key.

React 19 + TypeScript + Vite, Go (standard library HTTP), REST, PostgreSQL 17. Built with Claude Code; see the [development log](docs/DEVELOPMENT_LOG.md) for a stage-by-stage summary.

## Run it

Only Docker is needed.

```sh
docker compose up --build
```

Open http://localhost:5173. The first start migrates and seeds the database (164 products, about 8,000 keys) and installs the frontend.

```sh
docker compose run --rm test        # integration tests against real Postgres
docker compose down -v              # wipe the data, next start seeds again
```

Register any account. At payment, pick a test card: two succeed, one is declined, one has no funds.

## Scope, and why

The brief says a few features done extensively beat many at the minimum, so the time went into three things.

**1. Checkout and keys.** It's a marketplace for things that can be sold exactly once, so this is where a bug costs money.

| Risk | What prevents it |
|---|---|
| Two buyers get the same key | One row per key, claimed with `FOR UPDATE SKIP LOCKED` |
| Key sells out while you're paying | Keys are reserved for 10 minutes, then a sweeper releases them |
| Double click, retry, flaky network | Idempotency key per checkout; paying a paid order is a no-op; a unique index allows one successful payment per order |
| Price changes after you saw it | Client sends the total it showed, a mismatch stops checkout |
| Declined card loses your key | The reservation survives, so you can retry |
| Hoarding stock | One open reservation per buyer |
| Database leak | Keys are AES-256-GCM encrypted, sessions stored as hashes, passwords bcrypt |
| Receipt changes later | Orders keep their own copy of title, seller and price |

**2. Search and store.** Three passes, stopping at the first with results: as typed (partial words, accents and apostrophes ignored, aliases such as `rdr2`), then typos (trigrams plus edit distance), then loose similarity. Passes rather than one blended score, because if what you typed exists, guesses are noise. Filters live in the URL, and every facet shows live counts.

**3. Homepage blocks.** `GET /api/home` returns only the layout. Each block then loads from `GET /api/home/blocks/{slug}`, served by its own provider in Go. Titles, order, banners, tiles and nav links are database rows. Adding a block is an `INSERT`, and one that fails disappears without taking the page down.

**Left out on purpose:** seller dashboard, reviews, wishlist, cashback, currencies, languages, email. Each would have been a thin version of something; none is in the required flow.

## Design

Colours, type (Metropolis), square corners and card layout were measured on eneba.com with `getComputedStyle`. The logo is a redrawn stand-in. Covers are hotlinked from Steam's CDN with a drawn fallback (`/api/art/…`), which gift cards use too.

## Layout

```
backend/cmd/api            wiring
backend/internal/catalog   store, facets, search, product page
backend/internal/home      homepage blocks and navigation
backend/internal/cart      guest cart, adopted on sign-in
backend/internal/checkout  orders, reservations, payment, delivery + tests
backend/internal/payment   provider interface and the simulator
backend/internal/{auth,keyvault,db,seed,httpx}
frontend/src/pages         one file per screen
```

Data model: `products` (a game on a platform in a region) → `offers` (one seller's price) → `offer_keys` (one row per key). `orders` → `order_items` → keys; `payments` keeps every attempt. See [001_init.sql](backend/internal/db/migrations/001_init.sql).

Stock is counted from available keys rather than stored. A counter column would make buyers of the same offer queue on one row, and it can drift.

## Tests

They cover what would hurt: 50 parallel buyers for 5 keys, 10 parallel clicks on checkout and on pay, decline and retry, expiry, out of stock, price change, key ownership, and a table of search queries. There are no frontend tests; the purchase flow was checked by hand in a browser at desktop and phone size.

## Known limits

- Search matches spelling, not sound: "holow nite" finds nothing.
- The search query scans products for typos. Fine for thousands; past that, a search engine.
- A real payment provider would be called outside the transaction and confirmed by webhook.
- Rate limits are in memory, so per instance. Behind Vercel's proxy, visitors can share an IP bucket.
- Under heavy contention `SKIP LOCKED` may report sold out while another buyer's transaction is still rolling back.
- The key encryption secret can't be rotated yet.

## Deploy

1. **Neon**: create a database, copy the connection string.
2. **Render**: New → Blueprint → this repo. Set `DATABASE_URL`, and `FRONTEND_ORIGIN` to the Vercel URL.
3. **Vercel**: import the repo with root directory `frontend`, after putting the Render URL in `frontend/vercel.json`.

Keep the same `KEY_SECRET` for the life of a database, otherwise stored keys can't be opened.

Not affiliated with Eneba. Sellers, prices and keys are made up and no real money is involved.
