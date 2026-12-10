import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

export default defineConfig({
  base: '/assets/',
  plugins: [react()],
  build: {
    outDir: '../public/assets',
    emptyOutDir: true,
    rollupOptions: {
      input: './src/app.jsx',
      output: {
        entryFileNames: 'app.js',
        chunkFileNames: 'chunks/[name]-[hash].js',
        assetFileNames: 'assets/[name]-[hash][extname]',
      },
    },
  },
})
