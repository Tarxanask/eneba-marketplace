import { useMutation } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Link, Navigate, Outlet, useLocation, useSearchParams } from 'react-router'
import { api, ApiError, type User } from '../api'
import { useMe, useSessionChanged } from '../hooks'
import { Failed, Loading } from '../ui'

export function RequireAuth() {
  const { data: me, isPending, error, refetch } = useMe()
  const loc = useLocation()
  if (isPending) return <Loading />
  if (error) return <Failed error={error} retry={refetch} />
  if (!me) return <Navigate to={'/login?next=' + encodeURIComponent(loc.pathname + loc.search)} replace />
  return <Outlet />
}

function AuthForm({ register }: { register?: boolean }) {
  const [params] = useSearchParams()
  const { data: me } = useMe()
  const changed = useSessionChanged()
  const [form, setForm] = useState({ name: '', email: '', password: '' })
  // Only same-site paths, so ?next= can't be used to bounce people to another website.
  const raw = params.get('next') ?? '/'
  const next = /^\/(?![/\\])/.test(raw) ? raw : '/'

  const submit = useMutation({
    mutationFn: () => api<{ user: User }>(register ? '/auth/register' : '/auth/login', { method: 'POST', body: register ? form : { email: form.email, password: form.password } }),
    onSuccess: (r) => changed(r.user),
  })
  if (me) return <Navigate to={next} replace />

  const err = submit.error instanceof ApiError ? submit.error : undefined
  const field = (key: 'name' | 'email' | 'password', label: string, type: string, auto: string) => (
    <label className="field">{label}
      <input type={type} value={form[key]} autoComplete={auto} required aria-invalid={!!err?.details?.[key]} onChange={(e) => setForm({ ...form, [key]: e.target.value })} />
      {err?.details?.[key] ? <span className="field-error">{err.details[key]}</span> : register && key === 'password' && <span className="muted">At least 8 characters</span>}
    </label>
  )
  const keep = params.size ? '?' + params : ''
  return (
    <div className="auth">
      <title>{(register ? 'Create account' : 'Log in') + ' | eneba demo'}</title>
      <h1>{register ? 'Create account' : 'Log in'}</h1>
      {next.startsWith('/checkout') && <p className="notice">Almost there. Your cart will be waiting after this step.</p>}
      <form noValidate onSubmit={(e: FormEvent) => { e.preventDefault(); submit.mutate() }}>
        {register && field('name', 'Name', 'text', 'name')}
        {field('email', 'Email', 'email', 'email')}
        {field('password', 'Password', 'password', register ? 'new-password' : 'current-password')}
        {err && <p className="form-error" role="alert">{err.message}</p>}
        <button className="btn wide" disabled={submit.isPending}>{submit.isPending ? 'One moment…' : register ? 'Create account' : 'Log in'}</button>
      </form>
      <p className="muted">{register ? <>Already have an account? <Link to={'/login' + keep}>Log in</Link></> : <>New here? <Link to={'/register' + keep}>Create an account</Link></>}</p>
    </div>
  )
}

export const LoginPage = () => <AuthForm key="login" />
export const RegisterPage = () => <AuthForm key="register" register />
