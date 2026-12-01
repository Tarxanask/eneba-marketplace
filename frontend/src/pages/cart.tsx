import { Link } from 'react-router'
import { money } from '../api'
import { useCart, useCartMutation, useMe } from '../hooks'
import { Cover, Empty, Failed, Icon, Loading } from '../ui'

export function CartPage() {
  const { data: cart, error, refetch } = useCart()
  const { data: me } = useMe()
  const change = useCartMutation()
  if (error) return <Failed error={error} retry={refetch} />
  if (!cart) return <Loading />
  if (!cart.items.length) return <><title>Cart | eneba demo</title><Empty title="Your cart is empty" action={<Link className="btn" to="/store">Browse the store</Link>}>Find something worth staying up for.</Empty></>

  const saved = cart.items.reduce((n, i) => n + Math.max(0, i.listCents - i.unitCents) * i.qty, 0)
  return (
    <div className="wrap">
      <title>Cart | eneba demo</title>
      <h1>My cart</h1>
      <div className="product">
        <ul className="offers">
          {cart.items.map((i) => (
            <li key={i.offerId} className="line">
              <Link to={'/p/' + i.slug} tabIndex={-1} aria-hidden="true"><Cover src={i.coverUrl} slug={i.slug} /></Link>
              <div className="line-main">
                <Link to={'/p/' + i.slug}><b>{i.title}</b></Link>
                <small className="muted">Sold by {i.seller} · <span className="region">{i.region}</span></small>
                {!i.available && <small className="warn">{i.stock ? `Only ${i.stock} left, lower the quantity.` : 'Sold out. Remove it to continue.'}</small>}
              </div>
              <div className="qty" role="group" aria-label={'Quantity of ' + i.title}>
                <button aria-label="Decrease" disabled={i.qty <= 1 || change.isPending} onClick={() => change.mutate({ offerId: i.offerId, qty: Math.max(1, Math.min(i.qty - 1, i.stock || 1)) })}><Icon name="minus" size={16} /></button>
                <span>{i.qty}</span>
                <button aria-label="Increase" disabled={i.qty >= Math.min(i.stock, 10) || change.isPending} onClick={() => change.mutate({ offerId: i.offerId, qty: i.qty + 1 })}><Icon name="plus" size={16} /></button>
              </div>
              <strong className="line-price">{money(i.unitCents * i.qty)}</strong>
              <button className="icon-btn" aria-label={'Remove ' + i.title} disabled={change.isPending} onClick={() => change.mutate({ offerId: i.offerId, remove: true })}><Icon name="trash" size={20} /></button>
            </li>
          ))}
        </ul>
        <aside className="buybox">
          <h2>Summary</h2>
          {saved > 0 && <div className="sum"><span>You save</span><b className="green">{money(saved)}</b></div>}
          <div className="sum total"><span>Total</span><strong>{money(cart.totalCents)}</strong></div>
          {cart.ready ? <Link className="btn wide" to="/checkout">Proceed to checkout</Link> : <button className="btn wide" disabled>Proceed to checkout</button>}
          <p className="muted">{me ? 'Keys are held for you for 10 minutes once you continue.' : "You'll be asked to log in or register first. Your cart comes with you."}</p>
        </aside>
      </div>
    </div>
  )
}
