import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// Supports GitHub Pages subpath (/askify/), custom domain (/), or relative preview (./)
export default defineConfig({
  base: process.env.SITE_BASE ?? './',
  plugins: [react()],
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
})
