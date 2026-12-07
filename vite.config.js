import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],

  // Root zeigt auf frontend/ Ordner
  root: 'frontend',

  // Public dir für Favicons
  publicDir: '../static',

  server: {
    port: 8001,

    // Proxy API requests to backend
    proxy: {
      '/api': {
        target: 'http://localhost:5000',
        changeOrigin: true
      },
      '/socket.io': {
        target: 'http://localhost:5000',
        changeOrigin: true,
        ws: true
      },
      '/static': {
        target: 'http://localhost:5000',
        changeOrigin: true
      }
    }
  },

  build: {
    // Output ins Root /dist
    outDir: '../dist',
    emptyOutDir: true,
    assetsDir: 'assets'
  }
});