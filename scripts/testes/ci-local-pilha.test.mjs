// TEST-26: o E2E principal e a rodada de estabilidade do scripts/ci-local.sh recebem as mesmas
// variáveis E2E_* da pilha, definidas uma vez no array PILHA_E2E. Reprova se uma chamada de
// `playwright`, de `e2e-fatias.sh rodar` (que roda o Playwright por perfil) ou de `estabilidade.sh` não tiver todas elas (cópia escrita à mão que diverge).
// Uso: node --test scripts/testes/ci-local-pilha.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const CI_LOCAL = resolve(dirname(fileURLToPath(import.meta.url)), "../ci-local.sh");

// As variáveis da pilha que o E2E precisa (TEST-25 e TEST-26).
const OBRIGATORIAS = [
  "E2E_DB", "E2E_DB_LIMITES", "E2E_MARKETING_WEBHOOK", "E2E_CONSOLE_URL", "E2E_PWA_URL", "E2E_DEV_URL", "E2E_WEB_URL", "E2E_API_URL",
  "E2E_ML_URL", "E2E_SHOPEE_URL", "E2E_NUVEMSHOP_URL", "E2E_SHOPIFY_URL", "E2E_TRAY_URL",
];

const CHAMADA = /npx playwright test|estabilidade\.sh|e2e-fatias\.sh rodar/;
const NOME_E2E = /(?:^|\s)(E2E_[A-Z0-9_]+)=/g;

// Devolve os problemas do texto do ci-local.sh (lista vazia = ok).
function analisar(texto) {
  const linhas = texto.split("\n");
  const definicoes = linhas
    .map((l, i) => ({ n: i + 1, l }))
    .filter(({ l }) => /^\s*PILHA_E2E=\(/.test(l));
  if (definicoes.length !== 1) return [`PILHA_E2E deve ser definido uma vez (achei ${definicoes.length})`];

  const def = definicoes[0];
  const fecho = def.l.match(/PILHA_E2E=\((.*)\)\s*$/);
  if (!fecho) return [`linha ${def.n}: PILHA_E2E sem ')' na mesma linha`];
  const nomes = [...fecho[1].matchAll(NOME_E2E)].map((m) => m[1]);

  const problemas = [];
  for (const v of OBRIGATORIAS) if (!nomes.includes(v)) problemas.push(`PILHA_E2E sem ${v}`);

  const chamadas = linhas
    .map((l, i) => ({ n: i + 1, l }))
    .filter(({ l }) => !/^\s*#/.test(l) && CHAMADA.test(l));
  if (chamadas.length === 0) problemas.push("nenhuma chamada de playwright/estabilidade.sh achada (o padrão quebrou?)");

  for (const { n, l } of chamadas) {
    if (n < def.n) problemas.push(`linha ${n}: chamada antes de PILHA_E2E ser definido (linha ${def.n})`);
    const usaArray = l.includes('"${PILHA_E2E[@]}"');
    const inline = [...l.matchAll(NOME_E2E)].map((m) => m[1]);
    const tem = new Set([...inline, ...(usaArray ? nomes : [])]);
    const faltam = nomes.filter((v) => !tem.has(v));
    if (faltam.length) problemas.push(`linha ${n}: chamada sem ${faltam.join(", ")}`);
  }
  return problemas;
}

const real = readFileSync(CI_LOCAL, "utf8");

test("ci-local.sh: E2E principal e estabilidade recebem a pilha inteira", () => {
  assert.deepEqual(analisar(real), []);
});

test("caso plantado: chamada sem E2E_TRAY_URL reprova", () => {
  const semTray = OBRIGATORIAS.filter((v) => v !== "E2E_TRAY_URL").map((v) => `${v}=x`).join(" ");
  const plantado = [
    `PILHA_E2E=(${OBRIGATORIAS.map((v) => `${v}=x`).join(" ")})`,
    `(cd e2e && env "\${PILHA_E2E[@]}" npx playwright test)`,
    `ESTABILIDADE_AVISO=1 ${semTray} bash scripts/estabilidade.sh || true`,
  ].join("\n");
  const problemas = analisar(plantado);
  assert.equal(problemas.length, 1, JSON.stringify(problemas));
  assert.match(problemas[0], /linha 3: chamada sem E2E_TRAY_URL/);
});

test("caso real mutado: estabilidade sem o array reprova", () => {
  const mutado = real.replace('env "${PILHA_E2E[@]}" bash scripts/estabilidade.sh', "bash scripts/estabilidade.sh");
  assert.notEqual(mutado, real, "mutação não aplicou: a linha da estabilidade mudou");
  const problemas = analisar(mutado);
  assert.ok(problemas.some((p) => /chamada sem.*E2E_TRAY_URL/.test(p)), JSON.stringify(problemas));
});

test("caso real mutado: E2E por perfil sem o array reprova", () => {
  const mutado = real.replace('env "${PILHA_E2E[@]}" bash scripts/e2e-fatias.sh rodar', "bash scripts/e2e-fatias.sh rodar");
  assert.notEqual(mutado, real, "mutação não aplicou: a linha do E2E por perfil mudou");
  const problemas = analisar(mutado);
  assert.ok(problemas.some((p) => /chamada sem.*E2E_TRAY_URL/.test(p)), JSON.stringify(problemas));
});

test("os dois nomes de banco apontam para a mesma pilha efêmera do E2E", () => {
  const pilha = real.split("\n").find((linha) => linha.startsWith("PILHA_E2E=("));
  for (const nome of ["E2E_DB", "E2E_DB_LIMITES"]) {
    assert.ok(pilha.includes(nome + '="$DB_E2E"'), nome);
  }
});
