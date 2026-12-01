# Development log

One section per task: what the brief asked for, and what Claude Code did for it. This is a summary
written afterwards, not a transcript of the conversation. Scope was decided in planning: Go, React,
REST and Postgres, going deep on checkout, search and the homepage.

## 1. Eneba styling

**Task:** the app should look and feel like Eneba; colors, typography, spacing and components follow the design reference.

**Done:** opened the home, store and product pages of eneba.com and read computed styles: Metropolis, `#4618AC` background, `#FAD318` buttons, `#1F0A4D` cards with a teal border, square corners. These became the CSS variables in `frontend/src/styles.css`.

## 2. Data model

**Task:** any database, decide on the data you need yourself.

**Done:** a product is a game on a platform in a region, an offer is one seller's price, and every key is its own row. Stock is counted from keys. Seeded 164 products and about 8,000 demo keys.

## 3. Store

**Task:** browse every product, narrow with filters, change the order, search by name.

**Done:** filters for price, type, platform, region, OS and genre with live counts, sorting and paging, all kept in the URL.

**Fixed on the way:** opening a page in the same tab could inherit the previous scroll position.

## 4. Search

**Task:** search from anywhere; cope with typos and partial names.

**Done:** Postgres trigrams in three passes, suggestions in the header with keyboard control, and a table of test queries.

**Fixed on the way:** "baulders gate" found nothing with trigrams alone, so an edit-distance check was added. "holow nite" still finds nothing; it is listed as a known limit.

## 5. Homepage

**Task:** several blocks, each with content from its own backend service or database, nothing hardcoded in the frontend.

**Done:** one endpoint for the layout and one per block, each with its own provider. Titles, order, banners and links are database rows.

**Fixed on the way:** best sellers showed the same game several times through its regional variants.

## 6. Product page

**Task:** details and offers from several sellers, so a buyer can compare and choose.

**Done:** sortable offers, other versions of the game, and a recommended offer that weighs price against seller rating. On phones the buy box sticks to the bottom.

**Fixed on the way:** the "more offers from" price counted the featured offer itself.

## 7. Cart and authentication

**Task:** create an account and sign in; checkout and order history are for signed-in users.

**Done:** hashed server-side sessions, bcrypt, rate limits, and a guest cart that moves into the account at sign-in.

**Fixed on the way:** a buyer's own reservation made the last key show as sold out in their own cart.

## 8. Checkout, payment and keys

**Task:** put products in a cart, pay (simulated) and receive the digital key.

**Done:** ten-minute reservations with `SKIP LOCKED`, idempotent checkout and payment, a price check, test cards only, encrypted keys and reveal on demand.

**Fixed on the way:** the success message was lost in a redirect after payment.

## 9. Testing

**Done:** integration tests on real Postgres, including 50 buyers for 5 keys and 10 parallel payments. The purchase was also walked through in a browser: guest cart, registration, declined card, retry, key. No frontend tests.
