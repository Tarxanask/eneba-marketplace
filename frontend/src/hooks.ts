import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState, useSyncExternalStore } from 'react'
import { api, ApiError, type Cart, type User } from './api'

export function useMe() {
  return useQuery({ queryKey: ['me'], queryFn: () => api<{ user: User | null }>('/auth/me').then((r) => r.user), staleTime: 60_000 })
}

export function useCart() {
  return useQuery({ queryKey: ['cart'], queryFn: () => api<Cart>('/cart') })
}

// Every cart call answers with the whole cart, so the cache is simply replaced.
export function useCartMutation() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { offerId: number; qty?: number; remove?: boolean; add?: boolean }) =>
      v.add
        ? api<Cart>('/cart/items', { method: 'POST', body: { offerId: v.offerId } })
        : api<Cart>('/cart/items/' + v.offerId, v.remove ? { method: 'DELETE' } : { method: 'PATCH', body: { qty: v.qty } }),
    onSuccess: (cart, v) => {
      qc.setQueryData(['cart'], cart)
      if (v.add) toast('Added to cart', { href: '/cart', label: 'View cart' })
    },
    onError: (e) => {
      toast(e.message, undefined, true)
      void qc.invalidateQueries({ queryKey: ['cart'] })
    },
  })
}

// Signing in or out changes what nearly everything user-specific should show.
export function useSessionChanged() {
  const qc = useQueryClient()
  return async (user: User | null) => {
    qc.removeQueries({ queryKey: ['orders'] })
    qc.removeQueries({ queryKey: ['order'] })
    qc.setQueryData(['me'], user)
    await qc.invalidateQueries({ queryKey: ['cart'] })
  }
}

export function useDebounced<T>(value: T, ms: number) {
  const [v, set] = useState(value)
  useEffect(() => {
    const t = setTimeout(() => set(value), ms)
    return () => clearTimeout(t)
  }, [value, ms])
  return v
}

/** Counts down from a server-provided number of seconds, so the client's clock doesn't matter. */
export function useCountdown(seconds: number | undefined) {
  const [left, setLeft] = useState(seconds ?? 0)
  useEffect(() => {
    if (seconds === undefined) return
    const end = performance.now() + seconds * 1000
    const tick = () => setLeft(Math.max(0, Math.ceil((end - performance.now()) / 1000)))
    tick()
    const t = setInterval(tick, 500)
    return () => clearInterval(t)
  }, [seconds])
  return left
}

export const errorCode = (e: unknown) => (e instanceof ApiError ? e.code : '')

// ---- toasts ----
type Toast = { id: number; text: string; link?: { href: string; label: string }; error?: boolean }
let toasts: Toast[] = []
let nextId = 1
const subs = new Set<() => void>()
const set = (t: Toast[]) => { toasts = t; subs.forEach((f) => f()) }

export function toast(text: string, link?: Toast['link'], error?: boolean) {
  const id = nextId++
  set([...toasts.slice(-2), { id, text, link, error }])
  setTimeout(() => set(toasts.filter((t) => t.id !== id)), 4500)
}
export const useToasts = () => useSyncExternalStore((f) => { subs.add(f); return () => { subs.delete(f) } }, () => toasts)
