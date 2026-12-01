import '@fontsource/metropolis/400.css'
import '@fontsource/metropolis/600.css'
import '@fontsource/metropolis/700.css'
import '@fontsource/metropolis/800.css'
import './styles.css'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { createBrowserRouter, Link, RouterProvider } from 'react-router'
import { ApiError } from './api'
import { Layout } from './layout'
import { LoginPage, RegisterPage, RequireAuth } from './pages/auth'
import { CartPage } from './pages/cart'
import { PayPage, StartCheckout } from './pages/checkout'
import { HomePage } from './pages/home'
import { OrderPage, OrdersPage } from './pages/orders'
import { ProductPage } from './pages/product'
import { StorePage } from './pages/store'
import { Empty } from './ui'

const qc = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 10_000,
      // Retrying a 4xx only delays the message.
      retry: (n, e) => n < 2 && !(e instanceof ApiError && e.status >= 400 && e.status < 500),
    },
  },
})

const NotFound = () => <Empty title="Page not found" action={<Link className="btn" to="/">Go home</Link>}>That link doesn't lead anywhere.</Empty>
const Crash = () => <Empty title="Something broke" action={<a className="btn" href="/">Reload the shop</a>}>An unexpected error stopped this page.</Empty>

const router = createBrowserRouter([
  {
    element: <Layout />,
    errorElement: <Crash />,
    children: [
      { path: '/', element: <HomePage /> },
      { path: '/store', element: <StorePage /> },
      { path: '/p/:slug', element: <ProductPage /> },
      { path: '/cart', element: <CartPage /> },
      { path: '/login', element: <LoginPage /> },
      { path: '/register', element: <RegisterPage /> },
      {
        element: <RequireAuth />,
        children: [
          { path: '/checkout', element: <StartCheckout /> },
          { path: '/checkout/:number', element: <PayPage /> },
          { path: '/orders', element: <OrdersPage /> },
          { path: '/orders/:number', element: <OrderPage /> },
        ],
      },
      { path: '*', element: <NotFound /> },
    ],
  },
])

createRoot(document.getElementById('root')!).render(
  <StrictMode><QueryClientProvider client={qc}><RouterProvider router={router} /></QueryClientProvider></StrictMode>,
)
