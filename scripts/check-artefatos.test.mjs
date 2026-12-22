// Testa o scripts/check-artefatos.mjs. Rode: node --test scripts/check-artefatos.test.mjs
import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";
import { analisar, motivo } from "./check-artefatos.mjs";

const grande = () => 2 * 1024 * 1024;
const pequeno = () => 10;

test("caminhos legítimos passam", () => {
  for (const a of ["design/screenshots/rv-02/a.png", "apps/web/public/icone.png", "e2e/tests/a.spec.ts", "e2e/tests/a.spec.ts-snapshots/x.png", "docs/a.md"]) assert.equal(motivo(a, pequeno), null, a);
  assert.equal(motivo("design/screenshots/grande.png", grande), null);
  assert.equal(motivo("apps/web/public/grande.png", grande), null);
});

test("artefatos reprovam", () => {
  for (const a of ["e2e/test-results-x/a.png", "e2e/test-results/a.json", "e2e/playwright-report-b/index.html", "apps/web/dist/a.js", "apps/web/tsconfig.tsbuildinfo", "api/x.log", "x/trace.zip"]) assert.ok(motivo(a, pequeno), a);
  assert.ok(motivo("docs/foto.png", grande));
  assert.equal(motivo("docs/foto.png", pequeno), null);
});

test("exceção com motivo libera", () => {
  assert.deepEqual(analisar(["e2e/test-results-x/a.png"], pequeno, { "e2e/test-results-x/a.png": "ok" }), []);
});

test("arquivo plantado num repositório git falha; limpo passa", () => {
  const dir = mkdtempSync(join(tmpdir(), "artefatos-"));
  try {
    const git = (...a) => execFileSync("git", ["-C", dir, ...a], { stdio: "ignore" });
    git("init", "-q");
    writeFileSync(join(dir, "ok.txt"), "x");
    git("add", ".");
    const script = join(dirname(fileURLToPath(import.meta.url)), "check-artefatos.mjs");
    const roda = () => spawnSync("node", [script], { env: { ...process.env, ARTEFATOS_RAIZ: dir }, encoding: "utf8" });
    assert.equal(roda().status, 0);
    mkdirSync(join(dir, "e2e/test-results-x"), { recursive: true });
    writeFileSync(join(dir, "e2e/test-results-x/a.png"), "x");
    git("add", "-f", ".");
    const r = roda();
    assert.equal(r.status, 1);
    assert.match(r.stderr, /e2e\/test-results-x\/a\.png/);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
