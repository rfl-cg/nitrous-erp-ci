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

test("reprova as expressões tiradas da migração pela API, em tela e em Go", () => {
  assert.deepEqual(exp(`<p>Nada vem marcado: escolha o que trazer.</p>`), ["Nada vem marcado", "O que trazer"]);
  assert.deepEqual(exp(`<p className="muted">Nada importado ainda.</p><Button>{x ? "Guardando…" : "Salvar"}</Button>`), ["Nada importado", "Guardando"]);
  assert.deepEqual(exp(`return apperr.Conflict("Cole-os de novo.")`), ["Cole-os de novo"]);
  assert.deepEqual(exp("s := `Os cadastros viraram um só`"), ["viraram um só"]);
  assert.deepEqual(exp(`<p>Selecione os dados a importar. Nenhum registro importado.</p>`), []);
});

test("lista do servidor vale só em Go, fora de log e comentário", () => {
  const go = (src) => analisar(src, { go: true }).map((a) => a.expressao);
  assert.deepEqual(go(`return apperr.Conflict("Falha na leitura. Tente de novo.")`), ["de novo"]);
  assert.deepEqual(go(`return apperr.Conflict("Não dá para apagar: ficou de fora.")`), ["dá para", "ficou de fora"]);
  assert.deepEqual(go(`slog.Warn("não consegui ler o arquivo", "err", err)\n// tenta de novo\nx := 1`), []);
  assert.deepEqual(go(`return apperr.Conflict("A liberação depende de um novo consentimento.")`), []);
  assert.deepEqual(exp(`<p>Tente de novo</p>`), []);
  assert.deepEqual(go(`x := "O curinga não vale e o item fica de fora: esperando aprovação."`), ["não vale", "fica de fora", "esperando aprovação"]);
});

test("servidor: expressões tiradas na revisão da LING-64 B", () => {
  const go = (src) => analisar(src, { go: true }).map((a) => a.expressao);
  assert.deepEqual(go(`x := "Escreva o texto. O nome vai até 80 caracteres."`), ["Escreva o", "vai até"]);
  assert.deepEqual(go(`x := "Peça ao responsável; a vírgula também vale."`), ["Peça ao", "também vale"]);
  assert.deepEqual(go(`x := "Informe o texto, de até 80 caracteres. Ligar para o cliente."`), []);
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
