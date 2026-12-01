import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useEffect, useId, useRef, useState } from 'react'
import { Link, Outlet, ScrollRestoration, useLocation, useNavigate, useSearchParams } from 'react-router'
import { api, money, type Card } from './api'
import { toast, useCart, useDebounced, useMe, useSessionChanged } from './hooks'
import { Cover, Icon, Logo, Toasts } from './ui'

function SearchBox() {
  const nav = useNavigate()
  const loc = useLocation()
  const [params] = useSearchParams()
  const urlQ = loc.pathname === '/store' ? (params.get('q') ?? '') : ''
  const [text, setText] = useState(urlQ)
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(-1)
  const box = useRef<HTMLFormElement>(null)
  const listId = useId()

  useEffect(() => { setText(urlQ); setOpen(false) }, [urlQ, loc.pathname])
  useEffect(() => {
    const away = (e: PointerEvent) => { if (!box.current?.contains(e.target as Node)) setOpen(false) }
    document.addEventListener('pointerdown', away)
    return () => document.removeEventListener('pointerdown', away)
  }, [])

  const q = useDebounced(text.trim(), 180)
  const { data } = useQuery({
    queryKey: ['suggest', q],
    queryFn: ({ signal }) => api<{ items: Card[]; total: number; fuzzy: boolean }>('/search/suggest?q=' + encodeURIComponent(q), { signal }),
    enabled: q.length >= 2 && open,
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  })
  const items = q.length >= 2 ? (data?.items ?? []) : []
  useEffect(() => setActive(-1), [q])

  const go = (to: string) => { setOpen(false); nav(to) }
  const submit = () => go(active >= 0 && items[active] ? '/p/' + items[active].slug : '/store' + (text.trim() ? '?q=' + encodeURIComponent(text.trim()) : ''))
  const show = open && q.length >= 2 && !!data

  return (
    <form ref={box} className="search" role="search" onSubmit={(e) => { e.preventDefault(); submit() }}>
      <Icon name="search" size={24} />
      <input
        value={text} placeholder="Search for games, top-ups and more" aria-label="Search products" maxLength={100} autoComplete="off" spellCheck={false}
        role="combobox" aria-expanded={show} aria-controls={listId} aria-autocomplete="list" aria-activedescendant={active >= 0 ? `${listId}-${active}` : undefined}
        onChange={(e) => { setText(e.target.value); setOpen(true) }}
        onFocus={() => setOpen(true)}
        onKeyDown={(e) => {
          if (e.key === 'Escape') setOpen(false)
          if (e.key === 'Tab') setOpen(false)
          if (!show || !items.length) return
          if (e.key === 'ArrowDown') { e.preventDefault(); setActive((a) => (a + 1) % items.length) }
          if (e.key === 'ArrowUp') { e.preventDefault(); setActive((a) => (a <= 0 ? items.length - 1 : a - 1)) }
        }}
      />
      {text && <button type="button" className="icon-btn" aria-label="Clear search" onClick={() => { setText(''); box.current?.querySelector('input')?.focus() }}><Icon name="close" size={18} /></button>}
      {show && (
        <div className="suggest">
          {data.fuzzy && items.length > 0 && <p className="muted suggest-note">No exact match. Did you mean:</p>}
          <ul id={listId} role="listbox" aria-label="Suggestions">
            {items.map((p, i) => (
              <li key={p.id} id={`${listId}-${i}`} role="option" aria-selected={i === active} className={i === active ? 'active' : ''}
                onMouseEnter={() => setActive(i)} onMouseDown={(e) => e.preventDefault()} onClick={() => go('/p/' + p.slug)}>
                <Cover src={p.coverUrl} slug={p.slug} />
                <span><b>{p.title}</b><small className="region">{p.platform} · {p.region}</small></span>
                <strong>{p.priceCents === null ? 'Sold out' : money(p.priceCents)}</strong>
              </li>
            ))}
          </ul>
          {items.length ? <button className="suggest-all">See all {data.total} results</button> : <p className="suggest-note">Nothing found for “{q}”.</p>}
        </div>
      )}
    </form>
  )
}

function Account() {
  const { data: me } = useMe()
  const changed = useSessionChanged()
  const loc = useLocation()
  const nav = useNavigate()
  const menu = useRef<HTMLDetailsElement>(null)
  useEffect(() => { if (menu.current) menu.current.open = false }, [loc])
  if (!me) {
    const next = ['/login', '/register'].includes(loc.pathname) ? '' : '?next=' + encodeURIComponent(loc.pathname + loc.search)
    return <span className="account"><Icon name="user" size={24} /><Link to={'/login' + next}>Log in</Link><i>|</i><Link to={'/register' + next}>Register</Link></span>
  }
  return (
    <details className="menu" ref={menu}>
      <summary><Icon name="user" size={24} /><span>{me.name}</span><Icon name="chevron" size={16} /></summary>
      <div>
        <Link to="/orders">My orders</Link>
        <button onClick={async () => {
          try { await api('/auth/logout', { method: 'POST' }); await changed(null); nav('/') } catch (e) { toast((e as Error).message, undefined, true) }
        }}>Log out</button>
      </div>
    </details>
  )
}

export function Layout() {
  const { data: cart } = useCart()
  const { data: nav } = useQuery({ queryKey: ['nav'], queryFn: () => api<{ links: { label: string; href: string; highlight: boolean }[] }>('/nav'), staleTime: 300_000 })
  return (
    <>
      <a className="skip" href="#main">Skip to content</a>
      <header>
        <div className="wrap top">
          <Link to="/" aria-label="Home"><Logo /></Link>
          <SearchBox />
          <span className="locale">English EU | EUR</span>
          <div className="top-right">
            <Link to="/cart" className="cart-link" aria-label={`Cart, ${cart?.count ?? 0} items`}><Icon name="cart" size={26} />{!!cart?.count && <b>{cart.count}</b>}</Link>
            <Account />
          </div>
        </div>
        <nav aria-label="Main"><div className="wrap nav">
          {nav?.links.map((l) => <Link key={l.href} to={l.href} className={l.highlight ? 'nav-hot' : ''}>{l.label}</Link>)}
        </div></nav>
      </header>
      <main id="main"><Outlet /></main>
      <footer><div className="wrap foot">
        <Logo />
        <p>An internship take-home project styled after eneba.com. Not affiliated with Eneba: sellers, prices and keys are made up, and no real money is involved. Game artwork belongs to its publishers.</p>
      </div></footer>
      <Toasts />
      <ScrollRestoration getKey={(l) => (l.key === 'default' ? l.pathname + l.search : l.key)} />
    </>
  )
}
