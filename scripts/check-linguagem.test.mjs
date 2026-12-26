// Testa o scripts/check-linguagem.mjs. Rode: node --test scripts/check-linguagem.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { analisar, verificar } from "./check-linguagem.mjs";

const exp = (src) => analisar(src).map((a) => a.expressao);

test("reprova a expressão coloquial em texto, atributo e Go", () => {
  assert.deepEqual(exp(`<h2>Diferente do pedido</h2>`), ["Diferente do pedido"]);
  assert.deepEqual(exp(`<Secao titulo="Costuma levar" />`), ["Costuma levar"]);
  assert.deepEqual(exp("return apperr.Campo(\"rede\", `Sem sinal no aparelho`)"), ["Sem sinal"]);
});

test("título solto só reprova quando é o texto inteiro", () => {
  assert.deepEqual(exp(`<h2>Certo</h2>`), ["Certo"]);
  assert.deepEqual(exp(`<h2>\n  Certo\n</h2>`), ["Certo"]);
  assert.deepEqual(exp(`<p>O valor certo está na nota</p>`), []);
  assert.deepEqual(exp(`<h2>Itens sem divergência</h2>`), []);
});

test("comentário e pedaço de palavra não contam", () => {
  assert.deepEqual(exp(`// Costuma levar\nconst a = 1;`), []);
  assert.deepEqual(exp(`const r = "a gentileza"; const o = "Opsina";`), []);
});

test("arquivo novo é reprovado; dentro do teto passa; abaixo avisa", () => {
  const raiz = mkdtempSync(join(tmpdir(), "ling-"));
  mkdirSync(join(raiz, "apps/web/src"), { recursive: true });
  mkdirSync(join(raiz, "api/internal"), { recursive: true });
  writeFileSync(join(raiz, "apps/web/src/A.tsx"), `export const A = () => <h2>Certo</h2>;`);
  const k = "apps/web/src/A.tsx";
  assert.equal(verificar(raiz, {}).erros.length, 1);
  assert.equal(verificar(raiz, { [k]: { max: 1 } }).erros.length, 0);
  assert.equal(verificar(raiz, { [k]: { max: 2 } }).avisos.length, 1);
});
