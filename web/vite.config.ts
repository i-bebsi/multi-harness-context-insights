import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

export default defineConfig({
  plugins: [react()],
  // Relative assets so the same build works both at / and under a
  // subpath proxy such as /app/context-insights/.
  base: './',
  build: {
    outDir: '../internal/api/static/dist',
    emptyOutDir: true,
  },
})