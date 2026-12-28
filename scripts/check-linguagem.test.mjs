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

test("a lista do app vale para o app e o console; inclusive shell e ui/celular", () => {
  const app = (src) => analisar(src, { app: true }).map((a) => a.expressao);
  assert.deepEqual(app(`<Button>Tentar de novo</Button><p>Peça ao administrador.</p>`), ["de novo", "Peça ao"]);
  assert.deepEqual(exp(`<Button>Tentar de novo</Button>`), []);
  const raiz = mkdtempSync(join(tmpdir(), "ling-"));
  mkdirSync(join(raiz, "apps/web/src/shell"), { recursive: true });
  mkdirSync(join(raiz, "apps/console/src"), { recursive: true });
  writeFileSync(join(raiz, "apps/console/src/C.tsx"), `export const C = () => <b>Tentar de novo</b>;`);
  mkdirSync(join(raiz, "api/internal"), { recursive: true });
  writeFileSync(join(raiz, "apps/web/src/A.tsx"), `export const A = () => <b>Não deu para salvar</b>;`);
  writeFileSync(join(raiz, "apps/web/src/shell/B.tsx"), `export const B = () => <b>Tentar de novo</b>;`);
  assert.deepEqual(Object.keys(Object.fromEntries(verificar(raiz, {}).erros.map((e) => [e.split(":")[0], 1]))), ["apps/web/src/A.tsx", "apps/web/src/shell/B.tsx", "apps/console/src/C.tsx"]);
});

test("comentário e pedaço de palavra não contam", () => {
  assert.deepEqual(exp(`// Costuma levar\nconst a = 1;`), []);
  assert.deepEqual(exp(`const r = "a gentileza"; const o = "Opsina";`), []);
});

test("arquivo novo é reprovado; dentro do teto passa; abaixo avisa", () => {
  const raiz = mkdtempSync(join(tmpdir(), "ling-"));
  mkdirSync(join(raiz, "apps/web/src"), { recursive: true });
  mkdirSync(join(raiz, "apps/console/src"), { recursive: true });
  mkdirSync(join(raiz, "api/internal"), { recursive: true });
  writeFileSync(join(raiz, "apps/web/src/A.tsx"), `export const A = () => <h2>Certo</h2>;`);
  const k = "apps/web/src/A.tsx";
  assert.equal(verificar(raiz, {}).erros.length, 1);
  assert.equal(verificar(raiz, { [k]: { max: 1 } }).erros.length, 0);
  assert.equal(verificar(raiz, { [k]: { max: 2 } }).avisos.length, 1);
});

test("palavras soltas do app: valem em texto de tela, não em nome, chave ou classe", () => {
  const app = (src) => analisar(src, { app: true }).map((a) => a.expressao);
  assert.deepEqual(app(`<button>Apagar</button>`), ["apagar"]);
  assert.deepEqual(app(`<Field label="Desligado" />`), ["desligad[oa]s?"]);
  assert.deepEqual(app(`toast("Nenhuma mudança registrada");`), ["mudanças?"]);
  assert.deepEqual(app(`<p>Confira o que estiver errado e escolha o item.</p>`).sort(), ["errad[oa]s?", "escolha"]);
  assert.deepEqual(app(`<td data-label="Antes">x</td>`), ["Antes"]);
  assert.deepEqual(app(`const apagar = () => mudar({ tipo: "apagar", desligado: true });`), []);
  assert.deepEqual(app(`<div className="sg desligado" data-testid="ligacao-desligar">{mudou.length}</div>`), []);
  assert.deepEqual(app(`api.post(\`/incidentes/\${id}/apagar\`)`), []);
  assert.deepEqual(app(`<p>Disponível antes do vencimento.</p>`), []);
});
