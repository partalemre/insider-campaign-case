import { createHash } from 'node:crypto'
import vue from '@vitejs/plugin-vue'
import { defineConfig, type Plugin } from 'vite'

// Writes the id of the build into the page: a hash of the finished page,
// which names every script and style by the hash of its content, so another
// build has another id and the same build the same. The server reads it there
// (guard.go), and so does the page (src/version.ts).
const buildId: Plugin = {
  name: 'build-id',
  apply: 'build',
  transformIndexHtml: {
    order: 'post',
    handler: (html) => [
      { tag: 'meta', attrs: { name: 'build', content: createHash('sha256').update(html).digest('hex').slice(0, 16) }, injectTo: 'head' },
    ],
  },
}

export default defineConfig({
  plugins: [vue(), buildId],
  // Every asset is a file. A small one inside the page as a data: address
  // would be blocked by the policy of guard.go.
  build: { assetsInlineLimit: 0 },
})
