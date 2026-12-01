import { useQuery } from '@tanstack/react-query'
import { useEffect, useState, type ReactNode } from 'react'
import { Link } from 'react-router'
import { api, money, type Block, type Card } from '../api'
import { CardSkeletons, Failed, Icon, ProductCard } from '../ui'

type Banner = { id: number; title: string; subtitle: string; cta: string; href: string; imageUrl: string }
type Products = { href: string; items: Card[] }

function Hero({ data }: { data: Banner[] }) {
  const [active, setActive] = useState(0)
  const [paused, setPaused] = useState(false)
  useEffect(() => {
    if (paused || data.length < 2 || matchMedia('(prefers-reduced-motion: reduce)').matches) return
    const t = setTimeout(() => setActive((a) => (a + 1) % data.length), 6000)
    return () => clearTimeout(t)
  }, [active, paused, data.length])
  return (
    <div className="hero" onMouseEnter={() => setPaused(true)} onMouseLeave={() => setPaused(false)} onFocus={() => setPaused(true)} onBlur={() => setPaused(false)}>
      {data.map((b, i) => (
        <div key={b.id} className={i === active ? 'slide on' : 'slide'} style={{ backgroundImage: `url(${JSON.stringify(b.imageUrl)})` }}>
          {i === active
            ? <div className="slide-text"><h2>{b.title}</h2><p>{b.subtitle}</p><Link className="btn" to={b.href}>{b.cta}</Link></div>
            : <button aria-label={'Show: ' + b.title} onClick={() => setActive(i)}><span>{b.title}</span></button>}
        </div>
      ))}
    </div>
  )
}

const Categories = ({ data }: { data: { label: string; icon: string; href: string }[] }) => (
  <div className="tiles">{data.map((t) => <Link key={t.label} to={t.href}><Icon name={t.icon} size={34} />{t.label}</Link>)}</div>
)

const Grid = ({ data }: { data: Products }) => <div className="grid grid-6">{data.items.map((p) => <ProductCard key={p.id} p={p} />)}</div>

const Tiers = ({ data }: { data: { maxCents: number; count: number; href: string }[] }) => (
  <div className="tiers">{data.map((t) => <Link key={t.maxCents} to={t.href}><small>Under</small><b>{money(t.maxCents).replace('.00', '')}</b><span>{t.count} games</span></Link>)}</div>
)

const Sellers = ({ data }: { data: { name: string; rating: number; sales: number; offers: number }[] }) => (
  <div className="tiers sellers">{data.map((s) => (
    <div key={s.name}><span className="avatar">{s.name.slice(0, 2).toUpperCase()}</span><b>{s.name}</b><span><em>★ {s.rating.toFixed(2)}</em> · {s.sales.toLocaleString('en')} sales</span><span>{s.offers} live offers</span></div>
  ))}</div>
)

// How each block *type* looks. What is in it, its title, order and number come from the API.
// eslint-disable-next-line @typescript-eslint/no-explicit-any
const views: Record<string, (d: any) => ReactNode> = {
  banner: (d) => <Hero data={d} />,
  categories: (d) => <Categories data={d} />,
  best_sellers: (d) => <Grid data={d} />,
  deals: (d) => <Grid data={d} />,
  collection: (d) => <Grid data={d} />,
  price_tiers: (d) => <Tiers data={d} />,
  sellers: (d) => <Sellers data={d} />,
}

function HomeBlock({ block }: { block: Block }) {
  const { data, error, isPending } = useQuery({
    queryKey: ['block', block.slug],
    queryFn: () => api<{ data: unknown }>('/home/blocks/' + block.slug).then((r) => r.data),
    staleTime: 60_000,
  })
  const view = views[block.type]
  if (error || !view) return null // one broken block must not take the page with it
  if (block.type === 'banner') return isPending ? <div className="hero skeleton" /> : view(data)
  const href = (data as Products | undefined)?.href
  return (
    <section className="wrap block">
      {block.title && <div className="block-head"><h2>{block.title}</h2>{href && <Link to={href}>Show all</Link>}</div>}
      {!isPending ? view(data) : block.type === 'categories' ? <div className="tiles skeleton" /> : <div className="grid grid-6"><CardSkeletons n={6} /></div>}
    </section>
  )
}

export function HomePage() {
  const { data, error, refetch } = useQuery({ queryKey: ['home'], queryFn: () => api<{ blocks: Block[] }>('/home'), staleTime: 60_000 })
  if (error) return <Failed error={error} retry={refetch} />
  return <><title>Games, gift cards and top-ups | eneba demo</title><h1 className="sr">Games, gift cards and top-ups</h1>{data?.blocks.map((b) => <HomeBlock key={b.slug} block={b} />)}</>
}
