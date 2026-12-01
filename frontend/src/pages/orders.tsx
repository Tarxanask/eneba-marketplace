import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useLocation, useParams } from 'react-router'
import { api, ApiError, money, type Order, type OrderLine } from '../api'
import { toast } from '../hooks'
import { Cover, Empty, Failed, Icon, Loading } from '../ui'

const labels = { pending: 'Awaiting payment', paid: 'Paid', expired: 'Expired', cancelled: 'Cancelled' }
const date = (s: string) => new Date(s).toLocaleString('en-GB', { dateStyle: 'medium', timeStyle: 'short' })
const Status = ({ o }: { o: Order }) => <span className={'status status-' + o.status}>{labels[o.status]}</span>

function KeyRow({ number, k, n }: { number: string; k: OrderLine['keys'][number]; n: number }) {
  const qc = useQueryClient()
  const reveal = useMutation({
    mutationFn: () => api<{ code: string }>(`/orders/${number}/keys/${k.id}/reveal`, { method: 'POST' }),
    onSuccess: ({ code }) => qc.setQueryData<Order>(['order', number], (o) => o && ({
      ...o, lines: o.lines.map((l) => ({ ...l, keys: l.keys.map((x) => (x.id === k.id ? { ...x, code, revealedAt: new Date().toISOString() } : x)) })),
    })),
    onError: (e) => toast(e.message, undefined, true),
  })
  if (!k.code) return <div className="key"><code>•••••-•••••-•••••</code><button className="btn" disabled={reveal.isPending} onClick={() => reveal.mutate()}>{reveal.isPending ? 'Opening…' : `Reveal key${n ? ' ' + n : ''}`}</button></div>
  return (
    <div className="key open"><code>{k.code}</code>
      <button className="btn btn-ghost" onClick={() => navigator.clipboard.writeText(k.code!).then(() => toast('Key copied'), () => toast("Couldn't copy, select it by hand.", undefined, true))}><Icon name="copy" size={16} /> Copy</button>
    </div>
  )
}

export function OrderPage() {
  const { number = '' } = useParams()
  const fresh = useLocation().state?.fresh
  const { data: o, error, refetch } = useQuery({ queryKey: ['order', number], queryFn: () => api<Order>('/orders/' + number) })
  if (error instanceof ApiError && error.status === 404) return <Empty title="Order not found" action={<Link className="btn" to="/orders">My orders</Link>} />
  if (error) return <Failed error={error} retry={refetch} />
  if (!o) return <Loading />
  return (
    <div className="wrap narrow">
      <title>{`Order ${o.number} | eneba demo`}</title>
      {fresh && <div className="success"><Icon name="check" size={40} /><div><b>Payment went through</b><span>Your {o.lines.reduce((n, l) => n + l.qty, 0) > 1 ? 'keys are' : 'key is'} ready below.</span></div></div>}
      <div className="block-head"><h1>Order {o.number}</h1><Status o={o} /></div>
      <p className="muted">{date(o.paidAt ?? o.createdAt)}{o.card && ` · Paid with ${o.card.replace(/ (\d+)$/, ' •••• $1')}`}</p>
      {o.status === 'pending' && <p className="notice">Not paid yet. <Link to={'/checkout/' + o.number}>Continue to payment</Link></p>}
      <ul className="offers">
        {o.lines.map((l) => (
          <li key={l.id} className="order-line">
            <Cover src={l.coverUrl} slug={l.slug} />
            <div>
              <Link to={'/p/' + l.slug}><b>{l.title}</b></Link>
              <small className="muted">Sold by {l.seller} · {l.qty} × {money(l.unitCents)}</small>
              {l.keys.map((k, i) => <KeyRow key={k.id} number={o.number} k={k} n={l.keys.length > 1 ? i + 1 : 0} />)}
              {o.status === 'paid' && <small className="muted">{l.activationNote}</small>}
            </div>
          </li>
        ))}
      </ul>
      <div className="sum total panel"><span>Total</span><strong>{money(o.totalCents)}</strong></div>
      <Link to="/orders">All my orders</Link>
    </div>
  )
}

export function OrdersPage() {
  const { data, error, refetch } = useQuery({ queryKey: ['orders'], queryFn: () => api<Order[]>('/orders') })
  if (error) return <Failed error={error} retry={refetch} />
  if (!data) return <Loading />
  return (
    <div className="wrap narrow">
      <title>My orders | eneba demo</title>
      <h1>My orders</h1>
      {data.length === 0 && <Empty title="No orders yet" action={<Link className="btn" to="/store">Browse the store</Link>}>Your keys will be kept here.</Empty>}
      <ul className="offers">
        {data.map((o) => (
          <li key={o.number}><Link className="order-row" to={'/orders/' + o.number}>
            <span className="covers">{o.lines.slice(0, 3).map((l) => <Cover key={l.id} src={l.coverUrl} slug={l.slug} />)}</span>
            <span><b>{o.number}</b><small className="muted">{date(o.createdAt)} · {o.lines.reduce((n, l) => n + l.qty, 0)} item(s)</small></span>
            <Status o={o} /><strong>{money(o.totalCents)}</strong>
          </Link></li>
        ))}
      </ul>
    </div>
  )
}
