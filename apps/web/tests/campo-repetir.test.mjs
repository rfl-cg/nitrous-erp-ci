import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// VU-21 e VU-18: o que entra no pedido ao repetir uma compra, o que fica de fora (nunca calado) e o que mudou. Regra pura.
const R = await carregar("pages/campo/repetir-regras.ts");
const F = await carregar("pages/campo/catalogo-filtro.ts");

const preco = (valor, tabela_id = "t1", nome = "Varejo", padrao = true) => ({ tabela_id, nome, valor, padrao });
const item = (id, extra = {}) => ({ id, nome: id, codigo: id, codigo_barras: "", grupo_id: null, grupo_nome: "", estoque: "50", unidade: "UN", precos: [preco("10.00")], variacoes: [], tipo: "produto", possui_variacoes: false, ...extra });
const linha = (item_id, extra = {}) => ({ item_id, pai_id: item_id, nome: item_id, variacao: "", quantidade: "2", valor_anterior: "10.00", tabela_id: "t1", tabela_nome: "Varejo", fora: "", kit: false, sem_estoque: false, com_desconto: false, ...extra });
const planejar = (linhas, catalogo, noPedido = () => 0) => R.planejarRepeticao(linhas, catalogo, noPedido, "2026-12-24");
const textos = (p, tipo) => p.notas.filter((n) => n.tipo === tipo).map((n) => `${n.nome}|${n.texto}`);

test("linhas do mesmo item somam, e a quantidade é a da compra", () => {
  const p = planejar([linha("a", { quantidade: "2" }), linha("a", { quantidade: "3" })], [item("a")]);
  assert.equal(p.entrar.length, 1);
  assert.equal(p.entrar[0].quantidade, 5);
  assert.deepEqual(p.notas, []);
});

test("o que não pode mais ser vendido vira nota, nunca some", () => {
  const p = planejar(
    [linha("inativo", { fora: "inativo" }), linha("excluido", { fora: "excluido" }), linha("sumido"), linha("zerado", { sem_estoque: true }), linha("semsaldo"), linha("cor", { pai_id: "pai", variacao: "Azul" }), linha("virou")],
    [item("semsaldo", { estoque: "0" }), item("pai", { possui_variacoes: true, variacoes: [] }), item("virou", { possui_variacoes: true, variacoes: [{ item_id: "v", variacao: "P", estoque: "1", precos: [] }] })],
  );
  assert.equal(p.entrar.length, 0);
  assert.equal(p.notas.length, 7);
  assert.ok(p.notas.every((n) => n.tipo === "fora"));
  assert.match(textos(p, "fora").join("\n"), /zerado\|sem estoque nesta loja/);
  assert.match(textos(p, "fora").join("\n"), /cor Azul\|essa variação não existe mais/);
  assert.match(textos(p, "fora").join("\n"), /virou\|agora tem variações/);
});

test("preço de hoje, saldo curto, tabela que não vale e desconto não copiado", () => {
  const p = planejar(
    [linha("a", { com_desconto: true }), linha("b", { quantidade: "9" }), linha("c", { tabela_id: null, tabela_nome: "Atacado" })],
    [item("a", { precos: [preco("12.00")] }), item("b", { estoque: "5" }), item("c")],
    (id) => (id === "b" ? 1 : 0),
  );
  assert.equal(p.entrar.length, 3);
  assert.match(textos(p, "preco")[0], /^a\|preço subiu de .*10,00 para .*12,00$/);
  assert.deepEqual(textos(p, "estoque"), ["b|há só 5 em estoque e o pedido leva 10"]);
  assert.ok(textos(p, "atencao").includes("c|a tabela «Atacado» não vale hoje: entrou na «Varejo»"));
  assert.ok(textos(p, "atencao").includes("|O desconto daquela compra não foi copiado."));
});

test("item sem controle de saldo entra mesmo zerado, e «Pôr N» não compara preço", () => {
  const p = planejar([linha("s", { valor_anterior: "", tabela_id: null, tabela_nome: "" })], [item("s", { estoque: "0", sem_saldo_ok: true, precos: [preco("99.00")] })]);
  assert.equal(p.entrar.length, 1);
  assert.deepEqual(p.notas, []);
});

test("o catálogo do aparelho filtra pelos ids pedidos", () => {
  const r = F.filtrarCatalogo([item("a"), item("b"), item("c")], { ids: "a,c" }, { loja_id: "l1", visao_completa: true, sincronizado_em: "2026-12-24T08:00:00Z" });
  assert.deepEqual(r.items.map((i) => i.id).sort(), ["a", "c"]);
});
