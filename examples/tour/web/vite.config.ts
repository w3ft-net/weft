import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import { execSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'

function resolveBuildSHA(): string {
  try {
    return execSync('git rev-parse --short HEAD').toString().trim()
  } catch {
    return 'dev'
  }
}

export default defineConfig({
  plugins: [react()],
  // The shell's wasm and glue are core's.
  publicDir: 'core-web/public',
  resolve: {
    // @weft/web is core's app, reached through the core-web link so its files
    // find this app's node_modules and there is one React.
    alias: { '@weft/web': fileURLToPath(new URL('./core-web/src/index.ts', import.meta.url)) },
    preserveSymlinks: true,
    dedupe: ['react', 'react-dom', 'react-router-dom'],
  },
  define: { __WEFT_WEB_SHA__: JSON.stringify(resolveBuildSHA()) },
  server: {
    host: true,
    proxy: {
      '/api': {
        target: process.env.WEFT_API_URL ?? 'http://localhost:8080',
        changeOrigin: true,
        // The tour is a local demo: the dev server signs in for the browser, so
        // nobody meets a Basic-auth prompt. Set the same credential the api has.
        headers: process.env.WEFT_BASIC_AUTH_USER
          ? {
              Authorization:
                'Basic ' +
                Buffer.from(`${process.env.WEFT_BASIC_AUTH_USER}:${process.env.WEFT_BASIC_AUTH_PASSWORD ?? ''}`).toString('base64'),
            }
          : undefined,
      },
    },
  },
})
