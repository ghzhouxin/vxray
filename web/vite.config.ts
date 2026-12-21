import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { resolve } from 'path'

export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: {
      '@': resolve(import.meta.dirname, 'src')
    }
  },
  build: {
    outDir: '../server/cmd/webdist',
    emptyOutDir: true,
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [
            { name: 'codemirror', test: /node_modules\/(@codemirror|@lezer|style-mod|crelt)/ },
            { name: 'element-plus', test: /node_modules\/element-plus/ }
          ]
        }
      }
    }
  },
  server: {
    port: 11889,
    strictPort: true,
    proxy: {
      '/api': {
        target: 'http://localhost:11888',
        changeOrigin: true
      }
    }
  }
})
