import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// campo-54: o preço «de/por» do aparelho. Os casos de `promocoes_casos.json` são os mesmos do teste Go (`promocoes_casos_test.go`):
// uma diferença entre as duas contas vira um total diferente do que o vendedor disse ao cliente.

const { calcularPromocoes, promocaoDoProduto } = await carregar("pages/campo/promocoes-calculo.ts");
const { comPromocoes, subCampo, linhaDoItem } = await carregar("pages/campo/carrinho-calculo.ts");

const casos = JSON.parse(readFileSync(new URL("../../../api/internal/itens/testdata/promocoes_casos.json", import.meta.url), "utf8"));

for (const c of casos) {
  test(`promoção no aparelho: ${c.nome}`, () => {
    const linhas = c.linhas.map((l) => ({ ...l, qtd: Number(l.qtd), valor: Number(l.valor), desconto: Number(l.manual ?? 0) }));
    const got = calcularPromocoes(linhas, c.promocoes, "2026-03-10").map((d) => (d?.desconto ?? 0).toFixed(2));
    assert.deepEqual(got, c.esperado);
  });
}

const A = "item-a";
const promo = (extra) => ({ id: "p", nome: "Semana", tipo: "percentual", escopo: "item", valor: "20", leve_n: 0, pague_m: 0, qtd_minima: "0", valor_minimo: "0", prioridade: 0, criada: "2026-01-01T00:00:00.000000Z", inicio: "", fim: "", alvos: [{ item_id: A, qtd: "1" }], ...extra });

test("vigência: as duas pontas entram, fora delas não há promoção", () => {
  const p = [promo({ inicio: "2026-03-05", fim: "2026-03-10" })];
  const em = (dia) => calcularPromocoes([{ item_id: A, qtd: 1, valor: 10 }], p, dia)[0]?.desconto ?? 0;
  assert.deepEqual(["2026-03-04", "2026-03-05", "2026-03-10", "2026-03-11"].map(em), [0, 2, 2, 0]);
});

test("cartão do produto: «por» quando vale com 1 un, condição quando pede quantidade", () => {
  assert.deepEqual(promocaoDoProduto({ item_id: A }, 10, [promo({})], "2026-03-10"), { por: 8, texto: "Semana · 20%" });
  assert.deepEqual(promocaoDoProduto({ item_id: A }, 10, [promo({ tipo: "leve_n_pague_m", leve_n: 3, pague_m: 2 })], "2026-03-10"), { texto: "Semana · leve 3 pague 2" });
  assert.equal(promocaoDoProduto({ item_id: "outro" }, 10, [promo({})], "2026-03-10"), null);
});

const item = { id: A, tipo: "produto", codigo: "1", nome: "Arroz", unidade: "un", grupo_id: null, estoque: "10", variacoes: [], precos: [{ tabela_id: "t", nome: "Varejo", padrao: true, valor: "10.00" }] };

test("linha do pedido: promoção entra no total; preço combinado não recebe; sem promoção a linha não muda", () => {
  const regras = { promocoes: [promo({})], regras_de_preco: false };
  const [normal] = comPromocoes([linhaDoItem(item, { quantidade: 2 })], regras, "2026-03-10");
  assert.equal(subCampo(normal), 16);
  const [combinado] = comPromocoes([linhaDoItem(item, { quantidade: 2, valor_unit: "9,00", negociado: true })], regras, "2026-03-10");
  assert.equal(subCampo(combinado), 18);
  // preço de embalagem (diferente da tabela, sem ser digitado): só trava na empresa com regra de preço, como no servidor
  const caixa = linhaDoItem(item, { quantidade: 2, valor_unit: "9,00" });
  assert.equal(subCampo(comPromocoes([caixa], regras, "2026-03-10")[0]), 14.4);
  assert.equal(subCampo(comPromocoes([caixa], { ...regras, regras_de_preco: true }, "2026-03-10")[0]), 18);
  const linhas = [linhaDoItem(item)];
  assert.equal(comPromocoes(linhas, { promocoes: [] }, "2026-03-10"), linhas);
  assert.equal(comPromocoes([normal], { promocoes: [] }, "2026-03-10")[0].promo, undefined);
});
