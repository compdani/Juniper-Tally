// Copies the documentation screenshots into the Vite public directory so the
// production build (and the Go binary that embeds it) serves the same images as
// the Laravel docs. The source stays in the repository's public/docs folder.
import { cp, mkdir, stat } from 'node:fs/promises'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const source = join(here, '..', '..', 'public', 'docs', 'screenshots')
const target = join(here, '..', 'public', 'docs', 'screenshots')

try {
  await stat(source)
} catch {
  console.warn(`docs screenshots not found at ${source}; skipping copy`)
  process.exit(0)
}

await mkdir(dirname(target), { recursive: true })
await cp(source, target, { recursive: true })
console.log(`copied docs screenshots to ${target}`)
