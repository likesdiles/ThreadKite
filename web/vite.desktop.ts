import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import { copyFileSync } from 'node:fs'
import { resolve } from 'node:path'

const outDir = resolve('..', 'cmd/threadline/panel/dist')
export default defineConfig({
  root: 'desktop',
  plugins: [
    vue(),
    {
      name: 'desktop-brand',
      closeBundle() {
        for (const icon of ['icon-192.png', 'favicon.ico'])
          copyFileSync(resolve('public', icon), resolve(outDir, icon))
      },
    },
  ],
  build: { outDir, emptyOutDir: true },
})
