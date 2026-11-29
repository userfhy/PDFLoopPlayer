import { defineConfig, lazyPlugins } from 'vite-plus'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  fmt: {},
  lint: {"jsPlugins":[{"name":"vite-plus","specifier":"vite-plus/oxlint-plugin"}],"rules":{"vite-plus/prefer-vite-plus-imports":"error"},"options":{"typeAware":true,"typeCheck":true}},
  plugins: lazyPlugins(() => [vue()]),
  base: './',
  server: {
    // Wails' development asset proxy dials IPv4 explicitly.
    host: '127.0.0.1',
    port: 9245,
    strictPort: true
  }
})
