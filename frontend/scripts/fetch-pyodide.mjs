// Downloads Pyodide and the bundled Python libraries of ADR 0087 into
// public/pyodide, from the versions and SHA-256 digests pinned in
// pyodide.lock.json. A file already there with the right digest is kept, so
// a second run reads the disk only. A digest that does not match fails the
// build: nothing unpinned is ever shipped.
import { createHash } from 'node:crypto'
import { mkdir, readFile, rename, writeFile } from 'node:fs/promises'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = dirname(dirname(fileURLToPath(import.meta.url)))
const target = join(root, 'public', 'pyodide')
const lock = JSON.parse(await readFile(join(root, 'pyodide.lock.json'), 'utf8'))

const sha256 = (bytes) => createHash('sha256').update(bytes).digest('hex')

async function present(path, digest) {
  try {
    return sha256(await readFile(path)) === digest
  } catch {
    return false
  }
}

let downloaded = 0
for (const file of lock.files) {
  const path = join(target, file.path)
  if (await present(path, file.sha256)) {
    continue
  }
  const response = await fetch(file.url)
  if (!response.ok) {
    throw new Error(`${file.url}: HTTP ${response.status}`)
  }
  const bytes = Buffer.from(await response.arrayBuffer())
  if (sha256(bytes) !== file.sha256) {
    throw new Error(`${file.path}: the download does not match the SHA-256 of pyodide.lock.json`)
  }
  await mkdir(dirname(path), { recursive: true })
  await writeFile(`${path}.part`, bytes)
  await rename(`${path}.part`, path)
  downloaded++
}

// What the engine reads at run time: the files to hand to the frame.
const manifest = {
  version: lock.version,
  packages: lock.packages,
  wheels: lock.wheels,
  files: lock.files.map((file) => file.path),
}
await mkdir(target, { recursive: true })
await writeFile(join(target, 'manifest.json'), `${JSON.stringify(manifest, null, 2)}\n`)
if (downloaded > 0) {
  console.log(`pyodide ${lock.version}: ${downloaded} file(s) downloaded into public/pyodide`)
}
