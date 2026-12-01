import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { Link, Navigate, useNavigate, useParams } from 'react-router'
import { api, money, type Order, type TestCard } from '../api'
import { errorCode, useCart, useCountdown } from '../hooks'
import { Cover, Empty, Failed, Icon, Loading } from '../ui'

/** /checkout reserves the keys, then hands over to /checkout/:number. */
export function StartCheckout() {
  const nav = useNavigate()
  const qc = useQueryClient()
  const { data: cart, isFetching, error: cartError, refetch } = useCart()
  // One key per visit: a retry or a double-run effect gets the same order back.
  const [idempotencyKey] = useState(() => crypto.randomUUID())
  const start = useMutation({
    mutationFn: (totalCents: number) => api<Order>('/orders', { method: 'POST', body: { idempotencyKey, totalCents } }),
    onSuccess: (o) => { qc.setQueryData(['order', o.number], o); nav('/checkout/' + o.number, { replace: true }) },
    onError: () => void qc.invalidateQueries({ queryKey: ['cart'] }),
  })
  const { mutate, isIdle } = start
  useEffect(() => { if (cart?.items.length && !isFetching && isIdle) mutate(cart.totalCents) }, [cart, isFetching, isIdle, mutate])

  if (cartError) return <Failed error={cartError} retry={refetch} />
  if (start.error) return <Empty title="Checkout stopped" action={<Link className="btn" to="/cart">Review cart</Link>}>{start.error.message}</Empty>
  if (cart && !isFetching && !cart.items.length && isIdle) return <Navigate to="/cart" replace />
  return <Loading />
}

export function PayPage() {
  const { number = '' } = useParams()
  const nav = useNavigate()
  const qc = useQueryClient()
  const { data: order, error, refetch } = useQuery({ queryKey: ['order', number], queryFn: () => api<Order>('/orders/' + number) })
  const { data: cards } = useQuery({ queryKey: ['cards'], queryFn: () => api<TestCard[]>('/payment/test-cards'), staleTime: Infinity })
  const [token, setToken] = useState<string>()
  const left = useCountdown(order?.secondsLeft)
  const chosen = token ?? cards?.[0]?.token

  const pay = useMutation({
    mutationFn: () => api<Order>(`/orders/${number}/pay`, { method: 'POST', body: { token: chosen } }),
    onSuccess: (o) => {
      qc.setQueryData(['order', number], o)
      for (const k of ['cart', 'orders', 'products', 'product', 'block']) void qc.invalidateQueries({ queryKey: [k] })
    },
    onError: (e) => { if (errorCode(e) === 'order_closed') void refetch() },
  })
  const cancel = useMutation({
    mutationFn: () => api<Order>(`/orders/${number}/cancel`, { method: 'POST' }),
    onSettled: () => { void qc.invalidateQueries({ queryKey: ['order', number] }); void qc.invalidateQueries({ queryKey: ['cart'] }); nav('/cart') },
  })

  if (error) return <Failed error={error} retry={refetch} />
  if (!order) return <Loading />
  if (order.status === 'paid') return <Navigate to={'/orders/' + number} replace state={{ fresh: !pay.isIdle }} />
  if (order.status !== 'pending' || left === 0 && order.secondsLeft === 0)
    return <Empty title="Reservation ended" action={<Link className="btn" to="/checkout">Check out again</Link>}>The keys went back on the shelf and nothing was charged. Your cart is still here.</Empty>

  return (
    <div className="wrap">
      <title>Checkout | eneba demo</title>
      <h1>Checkout</h1>
      <div className="product">
        <div>
          <p className={left < 60 ? 'notice hurry' : 'notice'} role="timer"><Icon name="clock" size={20} />
            {left > 0 ? <>Your keys are reserved for <b>{Math.floor(left / 60)}:{String(left % 60).padStart(2, '0')}</b></> : <>Time is up. <Link to="/checkout">Check out again</Link></>}
          </p>
          <section className="panel">
            <h2>Payment</h2>
            <p className="muted">Payments are simulated. Pick a test card; there is no field for a real one on purpose.</p>
            <fieldset className="cards"><legend className="sr">Test card</legend>
              {cards?.map((c) => (
                <label key={c.token} className={c.token === chosen ? 'on' : ''}>
                  <input type="radio" name="card" checked={c.token === chosen} onChange={() => { setToken(c.token); pay.reset() }} />
                  <span><b>{c.brand}</b> •••• {c.number.slice(-4)}</span><small>{c.label}</small>
                </label>
              ))}
            </fieldset>
            {pay.error && <p className="form-error" role="alert">{pay.error.message}</p>}
            <button className="btn wide" disabled={pay.isPending || !chosen || left === 0} onClick={() => pay.mutate()}>{pay.isPending ? 'Paying…' : 'Pay ' + money(order.totalCents)}</button>
            <button className="link" disabled={cancel.isPending || pay.isPending} onClick={() => cancel.mutate()}>Cancel and go back to cart</button>
          </section>
        </div>
        <aside className="buybox">
          <h2>Order {order.number}</h2>
          {order.lines.map((l) => <div key={l.id} className="mini"><Cover src={l.coverUrl} slug={l.slug} /><span>{l.title}<small className="muted">{l.qty} × {money(l.unitCents)} · {l.seller}</small></span></div>)}
          <div className="sum total"><span>Total</span><strong>{money(order.totalCents)}</strong></div>
        </aside>
      </div>
    </div>
  )
}
