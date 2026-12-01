// Types mirror the Go structs. Money is always integer cents.
export type Card = {
  id: number; slug: string; title: string; coverUrl: string; type: string; platform: string; platformId: string
  region: string; listCents: number; priceCents: number | null; offerId: number | null; offerCount: number; discount: number
}
export type Facet = { key: string; label: string; values: { value: string; label: string; count: number }[] }
export type Listing = {
  items: Card[]; total: number; page: number; pages: number; sort: string; sorts: { value: string; label: string }[]
  facets: Facet[]; minCents: number; maxCents: number; fuzzy: boolean
}
export type Offer = {
  id: number; seller: string; rating: number; sales: number; verified: boolean; priceCents: number; discount: number; stock: number
}
export type Product = Card & {
  game: string; description: string; publisher: string; releaseDate: string | null; heroUrl: string; os: string[]; typeName: string
  regionNote: string; activationNote: string; genres: { slug: string; name: string }[]; offers: Offer[]
  recommendedOfferId: number | null; variants: { slug: string; platform: string; region: string; priceCents: number | null }[]; related: Card[]
}
export type User = { id: number; email: string; name: string }
export type CartItem = {
  offerId: number; slug: string; title: string; coverUrl: string; platform: string; region: string; seller: string
  unitCents: number; listCents: number; qty: number; stock: number; available: boolean
}
export type Cart = { items: CartItem[]; count: number; totalCents: number; ready: boolean }
export type OrderLine = {
  id: number; slug: string; title: string; coverUrl: string; seller: string; unitCents: number; qty: number
  platform: string; activationNote: string; keys: { id: number; revealedAt: string | null; code?: string }[]
}
export type Order = {
  number: string; status: 'pending' | 'paid' | 'expired' | 'cancelled'; totalCents: number; createdAt: string
  secondsLeft: number; paidAt: string | null; card: string; lines: OrderLine[]
}
export type TestCard = { number: string; token: string; brand: string; label: string }
export type Block = { slug: string; type: string; title: string }

export class ApiError extends Error {
  constructor(public status: number, public code: string, message: string, public details?: Record<string, string>) {
    super(message)
  }
}

export async function api<T>(path: string, init?: { method?: string; body?: unknown; signal?: AbortSignal }): Promise<T> {
  const write = init?.method && init.method !== 'GET'
  let res: Response
  try {
    res = await fetch('/api' + path, {
      method: init?.method,
      signal: init?.signal,
      headers: write ? { 'Content-Type': 'application/json' } : undefined,
      body: write ? JSON.stringify(init?.body ?? {}) : undefined,
    })
  } catch (e) {
    if (init?.signal?.aborted) throw e
    throw new ApiError(0, 'offline', "Can't reach the server. Check your connection and try again.")
  }
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    const e = data?.error
    throw new ApiError(res.status, e?.code ?? 'unknown', e?.message ?? 'Something went wrong. Please try again.', e?.details)
  }
  return data as T
}

const fmt = new Intl.NumberFormat('en-IE', { style: 'currency', currency: 'EUR' })
export const money = (cents: number) => fmt.format(cents / 100)
