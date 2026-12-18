// Espelho público de testes: o scripts/ci-local.sh tem três variáveis opcionais para o E2E em partes não repetir, nas 23 partes, a
// etapa 3/4 (checagens da web e build) nem o build da imagem da API (CI_LOCAL_SO_WEB, CI_LOCAL_PULAR_WEB e CI_LOCAL_API_IMAGEM_PRONTA).
// Sem elas o script faz tudo como sempre: este teste confere a posição de cada uma. Uso: node --test scripts/testes/ci-local-espelho.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const texto = readFileSync(resolve(dirname(fileURLToPath(import.meta.url)), "../ci-local.sh"), "utf8");
const pos = (re) => {
  const i = texto.search(re);
  assert.notEqual(i, -1, `não achei ${re}`);
  return i;
};

test("PULAR_WEB abre o bloco da etapa 3/4 e o fecha antes do OpenAPI; o check-bundle e o build ficam dentro", () => {
  const abre = pos(/if \[ -n "\$\{CI_LOCAL_PULAR_WEB:-\}" \]; then/);
  const fecha = pos(/codigo-morto\.sh \|\| true\nfi\n/);
  for (const dentro of [/bash scripts\/testes-node\.sh/, /node scripts\/check-bundle\.mjs/, /npx vite build/, /cd e2e && npx tsc/]) {
    const i = pos(dentro);
    assert.ok(i > abre && i < fecha, `${dentro} fora do bloco que PULAR_WEB pula`);
  }
  assert.ok(fecha < pos(/etapa "API-01/));
});

test("PULAR_WEB reprova se faltar o dist (não testa um build que não existe)", () => {
  assert.match(texto, /CI_LOCAL_PULAR_WEB exige apps\/web\/dist e apps\/console\/dist/);
});

test("SO_WEB termina depois da etapa 3/4 e antes de OpenAPI, segurança e E2E", () => {
  const i = pos(/CI_LOCAL_SO_WEB:-\}" \]; then etapa .*; exit 0; fi/);
  assert.ok(i > pos(/codigo-morto\.sh \|\| true/));
  assert.ok(i < pos(/etapa "API-01/) && i < pos(/etapa "4\/4 E2E/));
});

test("IMAGEM_PRONTA só troca o docker build (o padrão continua construindo a imagem)", () => {
  assert.match(texto, /if \[ -n "\$\{CI_LOCAL_API_IMAGEM_PRONTA:-\}" \]; then docker image inspect "\$IMAGEM"/);
  assert.match(texto, /else docker build -q -t "\$IMAGEM" api >\/dev\/null; fi/);
});

test("o teto do bundle continua reprovando no ci-local (sem sed nem `|| echo`)", () => {
  assert.match(texto, /^BASE_REF=origin\/main BND_TETOS_AVISO=1 node scripts\/check-bundle\.mjs$/m);
});
