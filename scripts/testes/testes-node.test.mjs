// QUAL-06/07: teste da guarda do scripts/testes-node.sh (teste fora dos padrões reprova).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { execFileSync, spawnSync } from 'node:child_process'
import { mkdtempSync, mkdirSync, writeFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'

const script = resolve(import.meta.dirname, '..', 'testes-node.sh')

function repo(arquivos) {
  const dir = mkdtempSync(join(tmpdir(), 'testes-node-'))
  execFileSync('git', ['init', '-q'], { cwd: dir })
  for (const f of arquivos) {
    mkdirSync(join(dir, f, '..'), { recursive: true })
    writeFileSync(join(dir, f), "import { test } from 'node:test'\ntest('ok', () => {})\n")
  }
  execFileSync('git', ['add', '-A'], { cwd: dir })
  return dir
}

function rodar(dir) {
  // Sem NODE_TEST_CONTEXT: dentro do `node --test` ele vale child-v8 e o `node --test` interno
  // se comportaria como processo filho (sem relatório próprio, contagem errada).
  const env = { ...process.env, TESTES_NODE_RAIZ: dir }
  delete env.NODE_TEST_CONTEXT
  return spawnSync('bash', [script], { env, encoding: 'utf8' })
}

test('arquivos dentro dos padrões rodam e a contagem é impressa', () => {
  const dir = repo(['apps/web/tests/a.test.mjs', 'scripts/lib/b.test.mjs', 'e2e/tests/ignorado.test.mjs'])
  try {
    const r = rodar(dir)
    assert.equal(r.status, 0, r.stderr + r.stdout)
    assert.match(r.stdout, /testes de node: 2 arquivos/)
  } finally { rmSync(dir, { recursive: true, force: true }) }
})

test('teste fora dos padrões reprova e é nomeado', () => {
  const dir = repo(['apps/web/tests/a.test.mjs', 'apps/web/src/solto.test.mjs'])
  try {
    const r = rodar(dir)
    assert.notEqual(r.status, 0)
    assert.match(r.stderr, /apps\/web\/src\/solto\.test\.mjs/)
  } finally { rmSync(dir, { recursive: true, force: true }) }
})

test('teste em subpasta de tests/ fica fora do padrão (um nível) e reprova', () => {
  const dir = repo(['apps/web/tests/a.test.mjs', 'apps/web/tests/sub/x.test.mjs'])
  try {
    const r = rodar(dir)
    assert.notEqual(r.status, 0)
    assert.match(r.stderr, /apps\/web\/tests\/sub\/x\.test\.mjs/)
  } finally { rmSync(dir, { recursive: true, force: true }) }
})

test('scripts/ é recursivo: subpasta profunda roda', () => {
  const dir = repo(['scripts/a.test.mjs', 'scripts/lib/b.test.mjs', 'scripts/testes/fundo/c.test.mjs'])
  try {
    const r = rodar(dir)
    assert.equal(r.status, 0, r.stderr + r.stdout)
    assert.match(r.stdout, /testes de node: 3 arquivos/)
  } finally { rmSync(dir, { recursive: true, force: true }) }
})

test('a saída do filho é real: relatório próprio com # pass', () => {
  const dir = repo(['apps/web/tests/a.test.mjs'])
  try {
    const r = rodar(dir)
    assert.equal(r.status, 0, r.stderr + r.stdout)
    assert.match(r.stdout, /testes de node: 1 arquivos/)
    assert.match(r.stdout, /(# pass|ℹ pass) 1\b/)
  } finally { rmSync(dir, { recursive: true, force: true }) }
})
