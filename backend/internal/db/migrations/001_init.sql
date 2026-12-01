CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE EXTENSION IF NOT EXISTS unaccent;
CREATE EXTENSION IF NOT EXISTS fuzzystrmatch;

-- One definition of "normalised text", used for stored documents and for queries,
-- so both sides always agree: no accents, no apostrophes, only [a-z0-9] words.
CREATE FUNCTION search_norm(t text) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT AS $$
  SELECT btrim(regexp_replace(
    regexp_replace(lower(public.unaccent('public.unaccent'::regdictionary, t)), '[''’™®]', '', 'g'),
    '[^a-z0-9]+', ' ', 'g'))
$$;

-- ---------- catalog ----------
CREATE TABLE platforms (slug text PRIMARY KEY, name text NOT NULL, activation_note text NOT NULL DEFAULT '');
CREATE TABLE regions   (slug text PRIMARY KEY, name text NOT NULL, note text NOT NULL DEFAULT '');
CREATE TABLE genres    (slug text PRIMARY KEY, name text NOT NULL);
CREATE TABLE product_types (slug text PRIMARY KEY, name text NOT NULL);

CREATE TABLE products (
  id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  slug             text NOT NULL UNIQUE,
  game             text NOT NULL,            -- "Elden Ring": groups region/platform variants
  title            text NOT NULL,            -- "Elden Ring (PC) Steam Key GLOBAL"
  aliases          text NOT NULL DEFAULT '', -- "gta 5 gta v": things people actually type
  type             text NOT NULL REFERENCES product_types,
  platform         text NOT NULL REFERENCES platforms,
  region           text NOT NULL REFERENCES regions,
  os               text[] NOT NULL DEFAULT '{}',
  publisher        text NOT NULL DEFAULT '',
  release_date     date,
  description      text NOT NULL DEFAULT '',
  list_price_cents int NOT NULL CHECK (list_price_cents > 0),
  cover_url        text NOT NULL,
  hero_url         text NOT NULL DEFAULT '',
  popularity       int NOT NULL DEFAULT 0,
  created_at       timestamptz NOT NULL DEFAULT now(),
  search_doc       text GENERATED ALWAYS AS (search_norm(title || ' ' || aliases)) STORED,
  game_norm        text GENERATED ALWAYS AS (search_norm(game)) STORED
);
CREATE INDEX products_search_trgm ON products USING gin (search_doc gin_trgm_ops);
CREATE INDEX products_game ON products (game);
CREATE INDEX products_popularity ON products (popularity DESC);

CREATE TABLE product_genres (
  product_id bigint REFERENCES products ON DELETE CASCADE,
  genre text REFERENCES genres,
  PRIMARY KEY (product_id, genre)
);
CREATE INDEX product_genres_genre ON product_genres (genre);

CREATE TABLE sellers (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  slug text NOT NULL UNIQUE,
  name text NOT NULL,
  rating numeric(4,2) NOT NULL CHECK (rating BETWEEN 0 AND 10),
  sales int NOT NULL DEFAULT 0,
  verified boolean NOT NULL DEFAULT false
);

CREATE TABLE offers (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  product_id bigint NOT NULL REFERENCES products ON DELETE CASCADE,
  seller_id bigint NOT NULL REFERENCES sellers,
  price_cents int NOT NULL CHECK (price_cents > 0),
  active boolean NOT NULL DEFAULT true,
  UNIQUE (product_id, seller_id)
);

-- ---------- users ----------
CREATE TABLE users (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  email text NOT NULL UNIQUE CHECK (email = lower(email)),
  name text NOT NULL,
  password_hash text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE sessions (
  token_hash bytea PRIMARY KEY,              -- sha256 of the cookie: a DB leak is not a login
  user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  expires_at timestamptz NOT NULL
);
CREATE INDEX sessions_user ON sessions (user_id);

-- ---------- cart ----------
CREATE TABLE carts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id bigint UNIQUE REFERENCES users ON DELETE CASCADE,  -- NULL = guest cart
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE cart_items (
  cart_id uuid NOT NULL REFERENCES carts ON DELETE CASCADE,
  offer_id bigint NOT NULL REFERENCES offers ON DELETE CASCADE,
  qty int NOT NULL CHECK (qty BETWEEN 1 AND 10),
  added_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (cart_id, offer_id)
);

-- ---------- orders ----------
CREATE TABLE orders (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  number text NOT NULL UNIQUE,
  user_id bigint NOT NULL REFERENCES users,
  idempotency_key text NOT NULL,
  status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','paid','expired','cancelled')),
  total_cents int NOT NULL DEFAULT 0,
  reserved_until timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  paid_at timestamptz,
  UNIQUE (user_id, idempotency_key)
);
CREATE INDEX orders_user ON orders (user_id, created_at DESC);
CREATE INDEX orders_pending ON orders (reserved_until) WHERE status = 'pending';

-- Title, seller and price are snapshots: a later catalog edit must not rewrite a receipt.
CREATE TABLE order_items (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  order_id bigint NOT NULL REFERENCES orders ON DELETE CASCADE,
  offer_id bigint NOT NULL REFERENCES offers,
  product_id bigint NOT NULL REFERENCES products,
  title text NOT NULL,
  seller_name text NOT NULL,
  unit_cents int NOT NULL,
  qty int NOT NULL CHECK (qty > 0)
);
CREATE INDEX order_items_order ON order_items (order_id);

CREATE TABLE payments (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  order_id bigint NOT NULL REFERENCES orders,
  provider text NOT NULL,
  provider_ref text NOT NULL,
  status text NOT NULL CHECK (status IN ('succeeded','declined')),
  decline_code text NOT NULL DEFAULT '',
  amount_cents int NOT NULL,
  card_brand text NOT NULL DEFAULT '',
  card_last4 text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payments_order ON payments (order_id);
-- Belt and braces: the database itself refuses to charge an order twice.
CREATE UNIQUE INDEX payments_one_success ON payments (order_id) WHERE status = 'succeeded';

-- One row per key. available -> reserved -> sold (or back to available).
CREATE TABLE offer_keys (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  offer_id bigint NOT NULL REFERENCES offers,
  code_enc bytea NOT NULL,                   -- AES-256-GCM
  status text NOT NULL DEFAULT 'available' CHECK (status IN ('available','reserved','sold')),
  order_item_id bigint REFERENCES order_items,
  revealed_at timestamptz,
  CHECK ((status = 'available') = (order_item_id IS NULL))
);
CREATE INDEX offer_keys_available ON offer_keys (offer_id, id) WHERE status = 'available';
CREATE INDEX offer_keys_item ON offer_keys (order_item_id) WHERE order_item_id IS NOT NULL;

-- ---------- homepage & navigation content ----------
CREATE TABLE home_blocks (
  slug text PRIMARY KEY,
  type text NOT NULL,
  title text NOT NULL DEFAULT '',
  position int NOT NULL,
  enabled boolean NOT NULL DEFAULT true,
  config jsonb NOT NULL DEFAULT '{}'
);
CREATE TABLE banners (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  title text NOT NULL, subtitle text NOT NULL DEFAULT '', cta text NOT NULL,
  href text NOT NULL, image_url text NOT NULL,
  position int NOT NULL, enabled boolean NOT NULL DEFAULT true,
  starts_at timestamptz, ends_at timestamptz
);
CREATE TABLE category_tiles (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  label text NOT NULL, icon text NOT NULL, href text NOT NULL, position int NOT NULL
);
CREATE TABLE nav_links (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  label text NOT NULL, href text NOT NULL, highlight boolean NOT NULL DEFAULT false, position int NOT NULL
);

-- ---------- read models ----------
CREATE VIEW live_offers AS
SELECT o.id, o.product_id, o.seller_id, o.price_cents,
       (SELECT count(*)::int FROM offer_keys k WHERE k.offer_id = o.id AND k.status = 'available') AS stock
FROM offers o WHERE o.active;

CREATE VIEW product_cards AS
SELECT p.*, pl.name AS platform_name, r.name AS region_name, b.price_cents, b.offer_id,
       coalesce(b.offer_count, 0) AS offer_count,
       CASE WHEN b.price_cents < p.list_price_cents
            THEN round(100.0 * (p.list_price_cents - b.price_cents) / p.list_price_cents)::int ELSE 0 END AS discount
FROM products p
JOIN platforms pl ON pl.slug = p.platform
JOIN regions r ON r.slug = p.region
LEFT JOIN LATERAL (
  SELECT (array_agg(lo.price_cents ORDER BY lo.price_cents, lo.id))[1] AS price_cents,
         (array_agg(lo.id ORDER BY lo.price_cents, lo.id))[1] AS offer_id,
         nullif(count(*), 0)::int AS offer_count
  FROM live_offers lo WHERE lo.product_id = p.id AND lo.stock > 0
) b ON true;
