import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// The API is always reached through this origin (Vite in dev, a Vercel rewrite in production),
// so session cookies are first-party and no CORS is needed.
export default defineConfig({
  plugins: [react()],
  server: { port: 5173, proxy: { '/api': { target: process.env.API_URL ?? 'http://localhost:8080' } } },
})
