import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { api, ApiError, money, type Offer, type Product } from '../api'
import { useCartMutation } from '../hooks'
import { Cover, Empty, Failed, Icon, Loading, ProductCard } from '../ui'

const word = (r: number) => (r >= 9.8 ? 'Superb' : r >= 9.3 ? 'Excellent' : r >= 8.5 ? 'Good' : 'Fair')

function OfferRow({ o, list, recommended, buy, busy, add }: { o: Offer; list: number; recommended: boolean; busy: boolean; buy: () => void; add: () => void }) {
  return (
    <li className={recommended ? 'offer offer-best' : 'offer'}>
      <span className="avatar">{o.seller.slice(0, 2).toUpperCase()}</span>
      <div className="offer-seller">
        <b>{o.seller} {o.verified && <span className="verified" title="Verified seller"><Icon name="shield" size={16} /><span className="sr">Verified seller</span></span>}</b>
        <small><em>★ {o.rating.toFixed(2)}</em> {word(o.rating)} rating · {o.sales.toLocaleString('en')} sales</small>
        {recommended && <small className="green">Recommended: best mix of price and rating</small>}
        {o.stock <= 3 && <small className="warn">Only {o.stock} left</small>}
      </div>
      <div className="offer-price">{o.discount > 0 && <small className="muted"><s>{money(list)}</s> <b className="green">-{o.discount}%</b></small>}<strong>{money(o.priceCents)}</strong></div>
      <div className="offer-actions">
        <button className="btn btn-ghost" disabled={busy} onClick={buy} aria-label={`Buy now from ${o.seller}`}>Buy now</button>
        <button className="btn btn-ghost square" disabled={busy} onClick={add} aria-label={`Add offer from ${o.seller} to cart`}><Icon name="cart" size={20} /></button>
      </div>
    </li>
  )
}

export function ProductPage() {
  const { slug = '' } = useParams()
  const nav = useNavigate()
  const cart = useCartMutation()
  const [sort, setSort] = useState<'price' | 'rating'>('price')
  const { data: p, error, refetch } = useQuery({ queryKey: ['product', slug], queryFn: () => api<Product>('/products/' + encodeURIComponent(slug)) })

  if (error instanceof ApiError && error.status === 404) return <Empty title="Product not found" action={<Link className="btn" to="/store">Browse the store</Link>}>It may have been removed.</Empty>
  if (error) return <Failed error={error} retry={refetch} />
  if (!p) return <Loading />

  const best = p.offers.find((o) => o.id === p.recommendedOfferId)
  const offers = [...p.offers].sort((a, b) => (sort === 'price' ? a.priceCents - b.priceCents : b.rating - a.rating))
  const add = (id: number) => cart.mutate({ offerId: id, add: true })
  const buy = (id: number) => cart.mutate({ offerId: id, add: true }, { onSuccess: () => nav('/cart') })

  return (
    <div className="wrap">
      <title>{p.title + ' | eneba demo'}</title>
      <nav className="crumbs" aria-label="Breadcrumb">
        <Link to="/store">Store</Link><Icon name="right" size={12} /><Link to={'/store?type=' + p.type}>{p.typeName}</Link><Icon name="right" size={12} /><Link to={`/store?type=${p.type}&platform=${p.platformId}`}>{p.platform}</Link>
      </nav>
      <div className="product">
        <div>
          <div className="p-head">
            <div className="p-cover"><Cover key={p.slug} src={p.coverUrl} slug={p.slug} alt={p.game + ' cover'} eager /></div>
            <div>
              <h1>{p.title}</h1>
              <ul className="facts">
                <li><Icon name="globe" size={28} /><span><b>{p.region}</b>{p.regionNote}</span></li>
                <li><Icon name="gamepad" size={28} /><span><b>{p.platform}</b>Redeem on {p.platform}. <a href="#activate">Activation guide</a></span></li>
                <li><Icon name="key" size={28} /><span><b>Digital key</b>Nothing is shipped, you get a code.</span></li>
                <li><Icon name="bolt" size={28} /><span><b>Instant delivery</b>The key shows up right after payment.</span></li>
              </ul>
              {p.os.length > 0 && <p className="muted">Works on: <b className="white">{p.os.join(', ')}</b></p>}
              {p.variants.length > 1 && (
                <div className="variants"><span className="muted">Versions</span>
                  {p.variants.map((v) => <Link key={v.slug} to={'/p/' + v.slug} aria-current={v.slug === p.slug ? 'true' : undefined}>{v.platform} · {v.region}<small>{v.priceCents === null ? 'Sold out' : money(v.priceCents)}</small></Link>)}
                </div>
              )}
            </div>
          </div>

          <section>
            <div className="block-head"><h2>{p.offers.length} {p.offers.length === 1 ? 'offer' : 'offers'}</h2>
              {p.offers.length > 1 && <label className="sort"><span className="sr">Sort offers</span><select value={sort} onChange={(e) => setSort(e.target.value as typeof sort)}><option value="price">Price: low to high</option><option value="rating">Seller rating: best first</option></select></label>}
            </div>
            {offers.length === 0 && <p className="panel">No seller has this in stock right now.{p.variants.some((v) => v.priceCents !== null) && ' Another version above may be available.'}</p>}
            <ul className="offers">{offers.map((o) => <OfferRow key={o.id} o={o} list={p.listCents} recommended={o.id === p.recommendedOfferId && offers.length > 1} busy={cart.isPending} buy={() => buy(o.id)} add={() => add(o.id)} />)}</ul>
          </section>

          <section className="panel">
            <h2>Product details</h2>
            <p>{p.description}</p>
            <dl>
              {p.publisher && <><dt>Publisher</dt><dd>{p.publisher}</dd></>}
              {p.releaseDate && <><dt>Release date</dt><dd>{new Date(p.releaseDate + 'T00:00:00').toLocaleDateString('en-GB', { dateStyle: 'long' })}</dd></>}
              <dt>Type</dt><dd>{p.typeName}</dd>
            </dl>
            {p.genres.length > 0 && <div className="chips">{p.genres.map((g) => <Link key={g.slug} className="chip" to={'/store?genre=' + g.slug}>{g.name}</Link>)}</div>}
          </section>
          <section className="panel" id="activate"><h2>How to activate</h2><p>{p.activationNote}</p></section>
        </div>

        <aside className="buybox buy">
          {best ? (
            <>
              <small className="gold">RECOMMENDED OFFER</small>
              <div className="price price-big">{best.discount > 0 && <small className="muted"><s>{money(p.listCents)}</s> <b className="green">-{best.discount}%</b></small>}<strong>{money(best.priceCents)}</strong></div>
              <p>Sold by <b>{best.seller}</b> <em>★ {best.rating.toFixed(2)}</em></p>
              <div className="buy-row"><button className="btn" disabled={cart.isPending} onClick={() => buy(best.id)}>Buy now</button><button className="btn btn-ghost square" disabled={cart.isPending} onClick={() => add(best.id)} aria-label="Add to cart"><Icon name="cart" size={22} /></button></div>
              {p.offers.length > 1 && <p className="more">+{p.offers.length - 1} more from {money(Math.min(...p.offers.filter((o) => o.id !== best.id).map((o) => o.priceCents)))}</p>}
              <p className="muted safe"><Icon name="shield" size={18} /> Demo checkout, no real money</p>
            </>
          ) : <><h2>Sorry, sold out :(</h2><p className="muted">Check another version, or something similar below.</p></>}
        </aside>
      </div>
      {p.related.length > 0 && <section className="block"><div className="block-head"><h2>Similar products</h2></div><div className="grid grid-6">{p.related.map((r) => <ProductCard key={r.id} p={r} />)}</div></section>}
    </div>
  )
}
