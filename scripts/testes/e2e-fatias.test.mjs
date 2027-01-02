// TEST-131: o E2E da CI local roda por perfil, guarda o resultado e retoma. Cobre o auxiliar (scripts/e2e-fatias.mjs) e o
// script (scripts/e2e-fatias.sh) com um Playwright falso (CI_LOCAL_E2E_CMD), sem navegador, pilha nem banco.
// Uso: node --test scripts/testes/e2e-fatias.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { falhas, mesclar, perfisDoConfig, resumir } from "../e2e-fatias.mjs";

const SCRIPT = resolve(dirname(fileURLToPath(import.meta.url)), "../e2e-fatias.sh");
const CONFIG = `export default defineConfig({
  testDir: "./tests",
  use: { viewport: { name: "nao-e-perfil" } },
  projects: [
    { name: "desktop" },
    { name: "celular", testMatch: toque, use: { viewport: { width: 390, height: 844 } } },
    { name: "tablet-1024", testMatch: toque },
  ],
});`;

const spec = (file, titulo, projectName, status) => ({ file, title: titulo, tests: [{ projectName, status, results: [{ status: status === "unexpected" ? "failed" : "passed" }] }] });
const relatorio = (projeto, status, extra = {}) => ({
  config: {},
  suites: [{ title: "a.spec.ts", file: "a.spec.ts", specs: [spec("a.spec.ts", `abre ${projeto}`, projeto, status)] }],
  errors: [],
  stats: { startTime: extra.inicio ?? "2026-12-17T10:00:00.000Z", duration: 10, expected: status === "unexpected" ? 0 : 1, skipped: 0, unexpected: status === "unexpected" ? 1 : 0, flaky: 0 },
});

test("perfisDoConfig lê só o bloco projects, na ordem", () => {
  assert.deepEqual(perfisDoConfig(CONFIG), ["desktop", "celular", "tablet-1024"]);
  assert.deepEqual(perfisDoConfig("export default {}"), []);
});

test("perfisDoConfig confere com o playwright.config.ts real e o README", () => {
  const real = readFileSync(resolve(dirname(SCRIPT), "../e2e/playwright.config.ts"), "utf8");
  assert.deepEqual([...perfisDoConfig(real)].sort(), ["celular", "celular-pequeno", "desktop", "tablet-1024", "tablet-paisagem", "tablet-retrato"]);
});

test("mesclar soma suites e stats e guarda o menor início", () => {
  const m = mesclar([relatorio("desktop", "expected", { inicio: "2026-12-17T12:00:00.000Z" }), relatorio("celular", "unexpected", { inicio: "2026-12-17T09:00:00.000Z" })]);
  assert.equal(m.suites.length, 2);
  assert.deepEqual([m.stats.expected, m.stats.unexpected, m.stats.duration, m.stats.startTime], [1, 1, 20, "2026-12-17T09:00:00.000Z"]);
});

test("falhas lista só o desfecho inesperado, com perfil", () => {
  assert.deepEqual(falhas(mesclar([relatorio("desktop", "expected"), relatorio("celular", "unexpected")])), ["a.spec.ts › abre celular [celular]"]);
});

test("resumir: perfil sem .ok é reprovado mesmo com relatório verde (execução interrompida)", () => {
  const r = resumir(["desktop", "celular"], { desktop: { ok: true, relatorio: relatorio("desktop", "expected") }, celular: { ok: false, relatorio: relatorio("celular", "expected") } }, ["desktop"]);
  assert.equal(r.algumFalhou, true);
  assert.match(r.linhas[0], /desktop\s+VERDE.*retomado/);
  assert.match(r.linhas[1], /celular\s+FALHOU/);
});

// ---- script, com um Playwright falso ----
function montar() {
  const raiz = mkdtempSync(join(tmpdir(), "fatias-"));
  mkdirSync(join(raiz, "e2e"), { recursive: true });
  writeFileSync(join(raiz, "e2e/playwright.config.ts"), CONFIG);
  const falso = join(raiz, "falso.sh");
  // Grava a chamada em chamadas.log e o relatório em $PLAYWRIGHT_JSON_OUTPUT_FILE; FAKE_FALHAR=perfil falha (código 1);
  // FAKE_MORRER=perfil morre sem relatório (como uma trava da máquina).
  writeFileSync(falso, `#!/usr/bin/env bash
perfil=args; for a in "$@"; do case $a in --project=*) perfil=\${a#--project=};; esac; done
echo "$perfil|$*" >> "${raiz}/chamadas.log"
case " $FAKE_MORRER " in *" $perfil "*) exit 143;; esac
st=expected; rc=0; case " $FAKE_FALHAR " in *" $perfil "*) st=unexpected; rc=1;; esac
n=1; [ $st = unexpected ] && n=0
exp=$n; [ -n "$FAKE_VAZIO" ] && exp=0
mkdir -p test-results; echo "trace de $perfil" > test-results/trace-$perfil.txt   # o Playwright de verdade apaga isto a cada execução
echo '{"config":{},"suites":[{"title":"a","file":"a.spec.ts","specs":[{"file":"a.spec.ts","title":"abre '$perfil'","tests":[{"projectName":"'$perfil'","status":"'$st'","results":[]}]}]}],"errors":[],"stats":{"startTime":"2026-12-17T10:00:00.000Z","duration":5,"expected":'$exp',"skipped":0,"unexpected":'$((1-n))',"flaky":0}}' > "$PLAYWRIGHT_JSON_OUTPUT_FILE"
exit $rc
`);
  chmodSync(falso, 0o755);
  const rodar = (extra = {}, cmd = "rodar") => {
    const r = spawnSync("bash", [SCRIPT, cmd, "teste"], {
      cwd: raiz,
      encoding: "utf8",
      env: { PATH: process.env.PATH, HOME: raiz, E2E_FATIAS_RAIZ: raiz, E2E_FATIAS_COMMIT: "c1", CI_LOCAL_ESTADO_DIR: join(raiz, "estado"), CI_LOCAL_E2E_CMD: falso, ...extra },
    });
    return { rc: r.status, saida: r.stdout + r.stderr };
  };
  const chamadas = () => (existsSync(join(raiz, "chamadas.log")) ? readFileSync(join(raiz, "chamadas.log"), "utf8").trim().split("\n").map((l) => l.split("|")[0]) : []);
  const apagarChamadas = () => rmSync(join(raiz, "chamadas.log"), { force: true });
  return { raiz, rodar, chamadas, apagarChamadas, relatorio: () => JSON.parse(readFileSync(join(raiz, "e2e/test-results/relatorio.json"), "utf8")) };
}

test("roda um perfil de cada vez, continua depois de uma falha e sai com 1; a retomada repete só o que não ficou verde", () => {
  const t = montar();
  try {
    let r = t.rodar({ FAKE_FALHAR: "celular" });
    assert.equal(r.rc, 1, r.saida);
    assert.deepEqual(t.chamadas(), ["desktop", "celular", "tablet-1024"]);
    assert.match(r.saida, /celular\s+FALHOU/);
    assert.match(r.saida, /Testes que falharam \(1\):\n\s+\[celular\] a\.spec\.ts › abre celular \[celular\]/);
    assert.equal(t.relatorio().suites.length, 3, "relatorio.json junta os 3 perfis");

    t.apagarChamadas();
    r = t.rodar({ CI_LOCAL_RETOMAR: "1" });
    assert.equal(r.rc, 0, r.saida);
    assert.deepEqual(t.chamadas(), ["celular"], "só o perfil que falhou roda de novo");
    assert.match(r.saida, /desktop\s+VERDE.*retomado/);
    assert.match(r.saida, /celular\s+VERDE.*nesta rodada/);
    assert.equal(t.relatorio().suites.length, 3);

    t.apagarChamadas();
    r = t.rodar({ CI_LOCAL_RETOMAR: "1" });
    assert.equal(r.rc, 0, r.saida);
    assert.deepEqual(t.chamadas(), [], "tudo verde: nada roda");

    t.apagarChamadas();
    r = t.rodar({});
    assert.deepEqual(t.chamadas(), ["desktop", "celular", "tablet-1024"], "sem CI_LOCAL_RETOMAR parte do zero");
  } finally { rmSync(t.raiz, { recursive: true, force: true }); }
});

test("perfil interrompido (sem relatório) reprova e é repetido na retomada; outro commit não aproveita nada", () => {
  const t = montar();
  try {
    let r = t.rodar({ FAKE_MORRER: "celular" });
    assert.equal(r.rc, 1, r.saida);
    assert.match(r.saida, /celular\s+SEM RESULTADO/);
    t.apagarChamadas();
    r = t.rodar({ CI_LOCAL_RETOMAR: "1" });
    assert.equal(r.rc, 0, r.saida);
    assert.deepEqual(t.chamadas(), ["celular"]);
    t.apagarChamadas();
    r = t.rodar({ CI_LOCAL_RETOMAR: "1", E2E_FATIAS_COMMIT: "c2" });
    assert.deepEqual(t.chamadas(), ["desktop", "celular", "tablet-1024"], "commit novo = estado novo");
  } finally { rmSync(t.raiz, { recursive: true, force: true }); }
});

test("CI_LOCAL_E2E_ARGS: com --project roda uma fatia só; sem, os argumentos vão em cada perfil; argumentos diferentes não misturam estado", () => {
  const t = montar();
  try {
    let r = t.rodar({ CI_LOCAL_E2E_ARGS: "--project=desktop --project=celular" });
    assert.equal(r.rc, 0, r.saida);
    assert.equal(t.chamadas().length, 1, "uma chamada só (o falso registra o último --project)");
    assert.match(readFileSync(join(t.raiz, "chamadas.log"), "utf8"), /--project=desktop --project=celular/);
    t.apagarChamadas();
    r = t.rodar({ CI_LOCAL_E2E_ARGS: "tests/a.spec.ts" });
    assert.equal(r.rc, 0, r.saida);
    assert.deepEqual(t.chamadas(), ["desktop", "celular", "tablet-1024"]);
    assert.match(readFileSync(join(t.raiz, "chamadas.log"), "utf8"), /--project=celular --pass-with-no-tests tests\/a\.spec\.ts/);
    t.apagarChamadas();
    r = t.rodar({ CI_LOCAL_RETOMAR: "1" });
    assert.deepEqual(t.chamadas(), ["desktop", "celular", "tablet-1024"], "sem args é outra chave: nada aproveitado");
  } finally { rmSync(t.raiz, { recursive: true, force: true }); }
});

test("perfil que falha guarda traces e relatório antes do próximo perfil apagá-los", () => {
  const t = montar();
  try {
    const r = t.rodar({ FAKE_FALHAR: "celular" });
    assert.equal(r.rc, 1, r.saida);
    assert.match(r.saida, /celular: traces, capturas e relatório HTML guardados em/);
    const guardado = readdirSync(join(t.raiz, "estado")).map((d) => join(t.raiz, "estado", d, "artefatos-celular/test-results/trace-celular.txt"));
    assert.ok(guardado.some((f) => existsSync(f)), "trace do perfil que falhou guardado");
    assert.ok(!readdirSync(join(t.raiz, "estado")).some((d) => existsSync(join(t.raiz, "estado", d, "artefatos-desktop"))), "perfil verde não guarda nada");
  } finally { rmSync(t.raiz, { recursive: true, force: true }); }
});

test("nenhum teste rodou em nenhum perfil (spec digitado errado) reprova, mesmo com todos os códigos 0", () => {
  const t = montar();
  try {
    const r = t.rodar({ CI_LOCAL_E2E_ARGS: "tests/nao-existe.spec.ts", FAKE_VAZIO: "1" });
    assert.equal(r.rc, 1, r.saida);
    assert.match(r.saida, /nenhum teste rodou em nenhum perfil/);
  } finally { rmSync(t.raiz, { recursive: true, force: true }); }
});

test("config sem perfis reprova em vez de parecer verde", () => {
  const t = montar();
  try {
    writeFileSync(join(t.raiz, "e2e/playwright.config.ts"), "export default {}");
    const r = t.rodar({});
    assert.equal(r.rc, 1, r.saida);
    assert.deepEqual(t.chamadas(), []);
  } finally { rmSync(t.raiz, { recursive: true, force: true }); }
});

test("resumir: .ok com relatório que registra falha não é verde", () => {
  const r = resumir(["celular"], { celular: { ok: true, relatorio: relatorio("celular", "unexpected") } });
  assert.equal(r.algumFalhou, true);
  assert.match(r.linhas[0], /celular\s+FALHOU/);
});

test("limpar apaga o estado da rodada", () => {
  const t = montar();
  try {
    t.rodar({});
    assert.ok(existsSync(join(t.raiz, "estado")));
    t.rodar({}, "limpar");
    t.apagarChamadas();
    t.rodar({ CI_LOCAL_RETOMAR: "1" });
    assert.deepEqual(t.chamadas(), ["desktop", "celular", "tablet-1024"]);
  } finally { rmSync(t.raiz, { recursive: true, force: true }); }
});
