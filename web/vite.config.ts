import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    {
      name: 'admin-spa-entries',
      configureServer(server) {
        server.middlewares.use((req, _res, next) => {
          const current = (req as { url?: string }).url ?? ''
          const path = current.split('?')[0]
          if ((path === '/admin' || path.startsWith('/admin/')) && !path.includes('.')) {
            (req as { url?: string }).url = '/admin/index.html' + current.slice(path.length)
          }
          next()
        })
      },
    },
  ],
  envDir: false,
  server: {
    proxy: {
      '/api': 'http://127.0.0.1:8888',
    },
  },
  build: {
    rollupOptions: {
      input: {
        app: 'index.html',
        admin: 'admin/index.html',
      },
    },
  },
})
