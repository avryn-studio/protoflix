// Generates src/api/schema.d.ts from api/openapi.yaml (decision D1), or with
// --check, fails when the committed file differs from a fresh generation.
// openapi-typescript needs TypeScript 5's JS API, which the project's
// TypeScript 7 no longer has: it runs in its own pinned npx environment.
import { execFileSync } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const OUT = 'src/api/schema.d.ts'
const check = process.argv.includes('--check')
const dir = check ? mkdtempSync(join(tmpdir(), 'pf-api-')) : null
const target = check ? join(dir, 'schema.d.ts') : OUT
const npx = process.platform === 'win32' ? 'npx.cmd' : 'npx'

execFileSync(npx, ['--yes', '-p', 'openapi-typescript@7.13.0', '-p', 'typescript@5.9.3', 'openapi-typescript', '../api/openapi.yaml', '-o', target], {
  stdio: check ? 'pipe' : 'inherit',
  shell: process.platform === 'win32',
})

if (check) {
  const fresh = readFileSync(target, 'utf8')
  const committed = readFileSync(OUT, 'utf8')
  rmSync(dir, { recursive: true, force: true })
  if (fresh !== committed) {
    console.error(`${OUT} is out of date with api/openapi.yaml: run "npm run api:types" and commit the result.`)
    process.exit(1)
  }
  console.log(`${OUT} matches api/openapi.yaml`)
}
