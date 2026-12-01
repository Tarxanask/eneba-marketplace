import { useState, type ReactNode } from 'react'
import { Link } from 'react-router'
import { money, type Card } from './api'
import { useCartMutation, useToasts } from './hooks'

const paths: Record<string, string> = {
  search: 'M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zm5 12 5 5',
  cart: 'M3 4h3l2 11h10l2-8H7M9 20h.01M17 20h.01',
  user: 'M12 4a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM4 21c1-5 4-7 8-7s7 2 8 7',
  chevron: 'm6 9 6 6 6-6', right: 'm9 6 6 6-6 6', close: 'M6 6l12 12M18 6 6 18', check: 'm5 12 5 5 9-10', filter: 'M4 6h16M7 12h10M10 18h4',
  sort: 'M8 4v16m0 0-4-4m4 4 4-4M14 6h7M14 11h5M14 16h3',
  gamepad: 'M8 8h8a5 5 0 0 1 5 5c0 3-1 5-3 5s-2-3-4-3h-4c-2 0-2 3-4 3s-3-2-3-5a5 5 0 0 1 5-5zM8 11v3M6.5 12.500h3M16 12h.01M14 13.500h.01M12 8V5',
  gift: 'M4 10h16v10H4zM3 7h18v3H3zM12 7v13M12 7c-5 0-5-5-2-4 1.500.500 2 4 2 4zm0 0c5 0 5-5 2-4-1.500.500-2 4-2 4z',
  coins: 'M9 5a6 3 0 1 0 0 6 6 3 0 0 0 0-6zM3 8v6c0 1.700 2.700 3 6 3M15 8v2M9 17v1c0 1.700 2.700 3 6 3s6-1.300 6-3v-5M15 10a6 3 0 1 0 0 6 6 3 0 0 0 0-6z',
  repeat: 'M4 11a8 8 0 0 1 14-4l2 2M20 4v5h-5M20 13a8 8 0 0 1-14 4l-2-2M4 20v-5h5',
  puzzle: 'M4 8h4c-1-4 5-4 4 0h4v4c4-1 4 5 0 4v4H4z',
  steam: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM15.500 7a2.500 2.500 0 1 0 0 5 2.500 2.500 0 0 0 0-5zM9 14a2 2 0 1 0 0 4 2 2 0 0 0 0-4zM3.500 13l5 2M10.500 14.500l3.500-3',
  xbox: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM7 5c3 1 7 5 11 13M17 5C14 6 10 10 6 18',
  psn: 'M10 20V4c4 1 6 2 6 5s-2 4-4 3M10 14c-4 1-7 2-7 4s4 2 7 1M13 19c4 0 8-1 8-3s-4-2-8-1',
  switch: 'M10 4H8a4 4 0 0 0-4 4v8a4 4 0 0 0 4 4h2zM14 4h2a4 4 0 0 1 4 4v8a4 4 0 0 1-4 4h-2zM7 9h.01M17 14h.01',
  tag: 'M4 4h8l8 8-8 8-8-8zM8 8h.01',
  key: 'M15 4a5 5 0 1 0 0 10 5 5 0 0 0 0-10zM11.500 12.500 3 21m3-3 2 2m1-5 2 2',
  globe: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM3 12h18M12 3c3 3 3 15 0 18M12 3c-3 3-3 15 0 18',
  bolt: 'M13 3 5 14h6l-1 7 8-11h-6z', shield: 'M12 3 4 6v6c0 5 4 8 8 9 4-1 8-4 8-9V6zM9 12l2 2 4-4', clock: 'M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 7v5l3 2',
  trash: 'M5 7h14M9 7V4h6v3M7 7l1 13h8l1-13', plus: 'M12 5v14M5 12h14', minus: 'M5 12h14', copy: 'M9 9h11v11H9zM5 15H4V4h11v1',
}

export const Icon = ({ name, size = 22 }: { name: string; size?: number }) => (
  <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <path d={paths[name] ?? paths.tag} />
  </svg>
)

export const Logo = () => (
  <span className="logo">
    <svg width="38" height="38" viewBox="0 0 32 32" aria-hidden="true">
      <path d="M15 2a13 13 0 0 0-13 13h8a5 5 0 0 1 5-5z" fill="#fad318" />
      <path d="M17 2v8a5 5 0 0 1 5 5h8A13 13 0 0 0 17 2z" fill="#f0457a" />
      <path d="M2 17a13 13 0 0 0 13 13v-8a5 5 0 0 1-5-5z" fill="#63e3c2" />
    </svg>
    eneba
  </span>
)

/** Cover art with a drawn fallback, because third-party images do go missing. */
export function Cover({ src, slug, alt = '', eager }: { src: string; slug: string; alt?: string; eager?: boolean }) {
  const [broken, setBroken] = useState<string>()
  return <img src={broken === src ? `/api/art/${slug}` : src} alt={alt} loading={eager ? 'eager' : 'lazy'} decoding="async" onError={() => setBroken(src)} />
}

export function Price({ cents, list, discount, big }: { cents: number | null; list: number; discount: number; big?: boolean }) {
  if (cents === null) return <div className="price"><span className="muted">Sold out</span></div>
  return (
    <div className={big ? 'price price-big' : 'price'}>
      <small className="muted">From {discount > 0 && <><s>{money(list)}</s> <b className="green">-{discount}%</b></>}</small>
      <strong>{money(cents)}</strong>
    </div>
  )
}

export function ProductCard({ p }: { p: Card }) {
  const cart = useCartMutation()
  return (
    <article className="card">
      <Link to={'/p/' + p.slug} className="card-cover" tabIndex={-1} aria-hidden="true">
        <Cover src={p.coverUrl} slug={p.slug} />
        {p.discount >= 70 && <span className="badge"><Icon name="bolt" size={14} /> HOT DEAL</span>}
        <span className="platform">{p.platform}</span>
      </Link>
      <div className="card-body">
        <Link to={'/p/' + p.slug} className="card-title" title={p.title}>{p.title}</Link>
        <span className="region">{p.region}</span>
        <Price cents={p.priceCents} list={p.listCents} discount={p.discount} />
        <div className="card-actions">
          {p.offerId !== null && (
            <button className="btn" disabled={cart.isPending} onClick={() => cart.mutate({ offerId: p.offerId!, add: true })} aria-label={'Add to cart: ' + p.title}>Add to cart</button>
          )}
          <Link className="btn btn-ghost" to={'/p/' + p.slug}>{p.offerCount > 1 ? `View ${p.offerCount} offers` : 'View'}</Link>
        </div>
      </div>
    </article>
  )
}

export const CardSkeletons = ({ n }: { n: number }) => <>{Array.from({ length: n }, (_, i) => <div key={i} className="card skeleton" aria-hidden="true" />)}</>

export function Empty({ title, children, action }: { title: string; children?: ReactNode; action?: ReactNode }) {
  return <div className="empty"><h2>{title}</h2>{children && <p className="muted">{children}</p>}{action}</div>
}

export function Failed({ error, retry }: { error: Error; retry: () => void }) {
  return <Empty title="That didn't load" action={<button className="btn" onClick={retry}>Try again</button>}>{error.message}</Empty>
}

export const Loading = () => <div className="empty" role="status"><span className="spinner" /><span className="sr">Loading</span></div>

export function Toasts() {
  return (
    <div className="toasts" role="status" aria-live="polite">
      {useToasts().map((t) => (
        <div key={t.id} className={t.error ? 'toast toast-error' : 'toast'}>{t.text}{t.link && <Link to={t.link.href}>{t.link.label}</Link>}</div>
      ))}
    </div>
  )
}
