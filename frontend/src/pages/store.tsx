import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router'
import { api, type Facet, type Listing } from '../api'
import { CardSkeletons, Empty, Failed, Icon, ProductCard } from '../ui'

const SHOWN = 8

function FacetBox({ f, selected, toggle }: { f: Facet; selected: string[]; toggle: (v: string) => void }) {
  const [all, setAll] = useState(false)
  const values = all ? f.values : f.values.filter((v, i) => i < SHOWN || selected.includes(v.value))
  if (!f.values.length && !selected.length) return null
  return (
    <details className="facet" open>
      <summary>{f.label}{selected.length > 0 && <b className="pill">{selected.length}</b>}<Icon name="chevron" size={16} /></summary>
      {values.map((v) => (
        <label key={v.value} className="check"><input type="checkbox" checked={selected.includes(v.value)} onChange={() => toggle(v.value)} /><span>{v.label}</span><small>{v.count}</small></label>
      ))}
      {f.values.length > SHOWN && <button className="link" onClick={() => setAll(!all)}>{all ? 'Show less' : `${f.values.length - SHOWN} more`}</button>}
    </details>
  )
}

function PriceBox({ min, max, range, apply }: { min: string; max: string; range: [number, number]; apply: (min: string, max: string) => void }) {
  const [lo, setLo] = useState(min)
  const [hi, setHi] = useState(max)
  useEffect(() => { setLo(min); setHi(max) }, [min, max])
  const commit = () => { if (lo !== min || hi !== max) apply(lo, hi) }
  const bad = lo !== '' && hi !== '' && Number(lo) > Number(hi)
  const field = (label: string, v: string, set: (s: string) => void, hint: number) => (
    <input inputMode="decimal" aria-label={label} placeholder={(hint / 100).toFixed(0)} value={v}
      onChange={(e) => set(e.target.value.replace(',', '.').replace(/[^\d.]/g, '').slice(0, 8))} onBlur={commit} />
  )
  return (
    <details className="facet" open>
      <summary>Price range (EUR)<Icon name="chevron" size={16} /></summary>
      <form className="range" onSubmit={(e) => { e.preventDefault(); commit() }}>
        {field('Minimum price', lo, setLo, Math.floor(range[0]))}<span>-</span>{field('Maximum price', hi, setHi, Math.ceil(range[1] / 100) * 100)}
        <button className="sr">Apply price</button>
      </form>
      {bad && <p className="field-error">Minimum is higher than maximum.</p>}
    </details>
  )
}

export function StorePage() {
  // The URL is the only place filter state lives: links, reload and the back button just work.
  const [params, setParams] = useSearchParams()
  const [drawer, setDrawer] = useState(false)
  const top = useRef<HTMLDivElement>(null)
  const q = params.get('q') ?? ''
  const { data, error, refetch, isPending, isPlaceholderData } = useQuery({
    queryKey: ['products', params.toString()],
    queryFn: ({ signal }) => api<Listing>('/products?' + params, { signal }),
    placeholderData: keepPreviousData,
  })

  const update = (changes: Record<string, string>, keepPage = false) => {
    const p = new URLSearchParams(params)
    for (const [k, v] of Object.entries(changes)) v ? p.set(k, v) : p.delete(k)
    if (!keepPage) p.delete('page')
    setParams(p, { preventScrollReset: true })
  }
  const selected = (key: string) => (params.get(key) ?? '').split(',').filter(Boolean)
  const toggle = (key: string, v: string) => {
    const s = selected(key)
    update({ [key]: (s.includes(v) ? s.filter((x) => x !== v) : [...s, v]).join(',') })
  }
  const goPage = (n: number) => { update({ page: n > 1 ? String(n) : '' }, true); top.current?.scrollIntoView() }

  if (error) return <Failed error={error} retry={refetch} />

  const labelOf = (key: string, v: string) => data?.facets.find((f) => f.key === key)?.values.find((x) => x.value === v)?.label ?? v
  const chips = (data?.facets ?? []).flatMap((f) => selected(f.key).map((v) => ({ text: labelOf(f.key, v), off: () => toggle(f.key, v) })))
  const min = params.get('min') ?? '', max = params.get('max') ?? ''
  if (min) chips.push({ text: 'From €' + min, off: () => update({ min: '' }) })
  if (max) chips.push({ text: 'Up to €' + max, off: () => update({ max: '' }) })
  const clear = () => { const p = new URLSearchParams(); if (q) p.set('q', q); setParams(p) }
  const heading = q ? `Results for “${q}”` : chips.length === 1 ? chips[0].text : 'All products'

  return (
    <div className="wrap" ref={top}>
      <title>{heading + ' | eneba demo'}</title>
      <h1>{heading}</h1>
      {data?.fuzzy && data.total > 0 && <p className="notice">Nothing matches “{q}” exactly, so here are the closest names.</p>}
      <div className="store">
        <aside className={drawer ? 'filters open' : 'filters'} aria-label="Filters">
          <div className="drawer-head"><b>Filters</b><button className="icon-btn" aria-label="Close filters" onClick={() => setDrawer(false)}><Icon name="close" /></button></div>
          <PriceBox min={min} max={max} range={[data?.minCents ?? 0, data?.maxCents ?? 0]} apply={(lo, hi) => update({ min: lo, max: hi })} />
          {data?.facets.map((f) => <FacetBox key={f.key} f={f} selected={selected(f.key)} toggle={(v) => toggle(f.key, v)} />)}
          <div className="drawer-foot"><button className="btn" onClick={() => setDrawer(false)}>Show {data?.total ?? ''} results</button></div>
        </aside>
        <div>
          {chips.length > 0 && <div className="chips">{chips.map((c) => <button key={c.text} className="chip" onClick={c.off} aria-label={'Remove filter ' + c.text}>{c.text}<Icon name="close" size={14} /></button>)}<button className="link" onClick={clear}>Clear all</button></div>}
          <div className="toolbar">
            <span aria-live="polite">Results found: <b>{data?.total ?? '…'}</b></span>
            <button className="btn btn-ghost only-mobile" onClick={() => setDrawer(true)}><Icon name="filter" size={18} /> Filters{chips.length > 0 && ` (${chips.length})`}</button>
            <label className="sort"><Icon name="sort" size={20} /><span className="sr">Sort by</span>
              <select value={data?.sort ?? ''} onChange={(e) => update({ sort: e.target.value })}>{data?.sorts.map((s) => <option key={s.value} value={s.value}>{s.label}</option>)}</select>
            </label>
          </div>
          {data?.total === 0
            ? <Empty title="No products found" action={chips.length > 0 ? <button className="btn" onClick={clear}>Clear filters</button> : undefined}>{chips.length ? 'Try removing a filter.' : 'Check the spelling or try a shorter name.'}</Empty>
            : <div className={isPlaceholderData ? 'grid grid-4 dim' : 'grid grid-4'}>{isPending ? <CardSkeletons n={12} /> : data?.items.map((p) => <ProductCard key={p.id} p={p} />)}</div>}
          {data && data.pages > 1 && (
            <nav className="pages" aria-label="Pages">
              {Array.from({ length: data.pages }, (_, i) => i + 1).map((n) => <button key={n} aria-current={n === data.page ? 'page' : undefined} onClick={() => goPage(n)}>{n}</button>)}
            </nav>
          )}
        </div>
      </div>
    </div>
  )
}
