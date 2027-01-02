import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// VU-21 e VU-18: o que entra no pedido ao repetir uma compra, o que fica de fora (nunca calado) e o que mudou. Regra pura.
const R = await carregar("pages/campo/repetir-regras.ts");
const F = await carregar("pages/campo/catalogo-filtro.ts");
const C = await carregar("pages/campo/carrinho-calculo.ts");

const preco = (valor, tabela_id = "t1", nome = "Varejo", padrao = true) => ({ tabela_id, nome, valor, padrao });
const item = (id, extra = {}) => ({ id, nome: id, codigo: id, codigo_barras: "", grupo_id: null, grupo_nome: "", estoque: "50", unidade: "UN", precos: [preco("10.00")], variacoes: [], tipo: "produto", possui_variacoes: false, ...extra });
const linha = (item_id, extra = {}) => ({ item_id, pai_id: item_id, nome: item_id, variacao: "", quantidade: "2", valor_anterior: "10.00", tabela_id: "t1", tabela_nome: "Varejo", fora: "", motivo: "", embalagem: "", embalagem_id: null, kit: false, kit_por_componentes: false, sem_estoque: false, com_desconto: false, ...extra });
const planejar = (linhas, catalogo, noPedido = () => 0, atual) => R.planejarRepeticao(linhas, catalogo, noPedido, "2026-12-24", atual);
const textos = (p, tipo) => p.notas.filter((n) => n.tipo === tipo).map((n) => `${n.nome}|${n.texto}`);

test("linhas do mesmo item somam, e a quantidade é a da compra", () => {
  const p = planejar([linha("a", { quantidade: "2" }), linha("a", { quantidade: "3" })], [item("a")]);
  assert.equal(p.entrar.length, 1);
  assert.equal(p.entrar[0].quantidade, 5);
  assert.deepEqual(p.notas, []);
});

test("o que não pode mais ser vendido vira nota, nunca some", () => {
  const p = planejar(
    [linha("inativo", { fora: "inativo", motivo: "está inativo" }), linha("excluido", { fora: "excluido", motivo: "não é mais vendido" }), linha("sumido"), linha("zerado", { sem_estoque: true }), linha("semsaldo"), linha("cor", { pai_id: "pai", variacao: "Azul" }), linha("virou")],
    [item("semsaldo", { estoque: "0" }), item("pai", { possui_variacoes: true, variacoes: [] }), item("virou", { possui_variacoes: true, variacoes: [{ item_id: "v", variacao: "P", estoque: "1", precos: [] }] })],
  );
  assert.equal(p.entrar.length, 0);
  assert.equal(p.notas.length, 7);
  assert.ok(p.notas.every((n) => n.tipo === "fora"));
  assert.match(textos(p, "fora").join("\n"), /zerado\|sem estoque nesta loja/);
  assert.match(textos(p, "fora").join("\n"), /cor Azul\|esta variação não existe mais/);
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
  assert.ok(textos(p, "atencao").includes("c|a compra anterior usou a tabela «Atacado»: agora foi aplicada a «Varejo»"));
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

const caixa = (preco) => ({ id: "cx", nome: "Caixa com 12", sigla: "CX", fator: "12", codigo_barras: "", preco });
const emCaixa = (extra = {}) => linha("leite", { quantidade: "24", valor_anterior: "8.3333", embalagem: "CX", embalagem_id: "cx", ...extra });

test("a linha vendida em caixa volta pelo preço da caixa, o mesmo do leitor de código", () => {
  const leite = item("leite", { precos: [preco("15.00")], embalagens: [caixa("100.00")] });
  const p = planejar([emCaixa()], [leite]);
  assert.equal(p.entrar[0].valor_unit, "8,3333");
  assert.equal(p.entrar[0].valor_unit, C.valorDaEmbalagem(leite.embalagens[0]));
  assert.deepEqual(p.notas, []);
  // caixa sem preço próprio: unidade × fator, que é o preço da unidade
  const sem = planejar([emCaixa({ valor_anterior: "15.00" })], [item("leite", { precos: [preco("15.00")], embalagens: [caixa("")] })]);
  assert.equal(sem.entrar[0].valor_unit, undefined);
  assert.deepEqual(sem.notas, []);
});

test("caixa que saiu do cadastro, ou quantidade que não fecha, entra por unidade e a tela diz", () => {
  for (const [linhas, itens] of [[[emCaixa({ embalagem_id: null })], [item("leite", { precos: [preco("15.00")] })]], [[emCaixa({ quantidade: "18" })], [item("leite", { precos: [preco("15.00")], embalagens: [caixa("100.00")] })]]]) {
    const p = planejar(linhas, itens);
    assert.equal(p.entrar[0].valor_unit, undefined);
    assert.ok(textos(p, "atencao").includes("leite|era CX: entrou por unidade"));
    assert.match(textos(p, "preco")[0], /subiu de .*8,33 para .*15,00/);
  }
});

test("somando a um item que já está no pedido, o aviso fala do preço que fica, o dele", () => {
  const p = planejar([linha("a", { tabela_nome: "Atacado" })], [item("a", { precos: [preco("12.00")] })], () => 1, { precoNoPedido: () => "11,00" });
  assert.match(textos(p, "preco")[0], /^a\|já estava no pedido: quantidade somada ao preço atual, .*11,00 \(na compra anterior foi .*10,00\)$/);
  assert.deepEqual(textos(p, "atencao"), []);
  assert.deepEqual(planejar([linha("a")], [item("a")], () => 1, { precoNoPedido: () => "10,00" }).notas, []);
});

test("o aviso de preço conta a promoção de hoje, e o kit por componentes não confere saldo", () => {
  const regras = { promocoes: [{ id: "p1", nome: "Semana", tipo: "percentual", escopo: "item", valor: "25", leve_n: 0, pague_m: 0, qtd_minima: "0", valor_minimo: "0", prioridade: 0, criada: "2026-01-01T00:00:00.000000Z", inicio: "", fim: "", alvos: [{ item_id: "a", qtd: "1" }] }], regras_de_preco: false };
  const p = planejar([linha("a")], [item("a", { precos: [preco("12.00")] })], () => 0, { regras });
  assert.match(textos(p, "preco")[0], /subiu de .*10,00 para .*12,00 \(com a promoção de hoje, .*9,00\)$/);
  const kit = planejar([linha("k", { kit: true, kit_por_componentes: true })], [item("k", { estoque: "0" })]);
  assert.equal(kit.entrar.length, 1);
  assert.equal(textos(kit, "fora").length, 0);
});

test("caixa somada a unidades soltas do mesmo produto entra por unidade, como a tela diz, mesmo se a soma fecha caixas", () => {
  const solta = linha("leite", { quantidade: "12", valor_anterior: "15.00" });
  for (const linhas of [[emCaixa({ quantidade: "12" }), solta], [solta, emCaixa({ quantidade: "12" })]]) {
    const p = planejar(linhas, [item("leite", { precos: [preco("15.00")], embalagens: [caixa("100.00")] })]);
    assert.equal(p.entrar[0].quantidade, 24);
    assert.equal(p.entrar[0].valor_unit, undefined);
    assert.ok(textos(p, "atencao").includes("leite|era CX: entrou por unidade"));
  }
});

// REGRAS-78: preço que veio de regra (faixa, cliente, promoção) não é preço digitado
const noCarrinho = (extra = {}) => ({ item_id: "a", nome: "Óleo", variacao: "", quantidade: "1", tabela_id: "t1", precos: [preco("20.00")], valor_unit: "20,00", desconto: "", ...extra });

test("preço de regra: mudou no sistema é mudança, digitado pelo vendedor não", () => {
  const deRegra = C.comPrecoResolvido(noCarrinho(), "11.00", "c1");
  assert.deepEqual(C.mudancaDePreco(deRegra, "12.00"), { item_id: "a", variacao: "", nome: "Óleo", de: "11.00", para: "12.00", tabela_id: "t1" });
  assert.equal(C.mudancaDePreco(deRegra, "11.0000"), undefined);
  assert.equal(C.mudancaDePreco({ ...deRegra, valor_unit: "9,00" }, "12.00"), undefined, "digitado por cima");
  assert.equal(C.mudancaDePreco(noCarrinho({ manual: true }), "12.00"), undefined);
});

test("promoção encerrada: o preço de hoje vale mesmo sem regra, e usar os preços novos não guarda a regra de antes", () => {
  // o rascunho guardou o catálogo com a promoção (18,00); hoje o sistema cobra 20,00
  const antigo = noCarrinho({ precos: [preco("18.00")], valor_unit: "18,00" });
  assert.equal(C.mudancaDePreco(antigo, "20.00").para, "20.00");
  assert.equal(C.comPrecoResolvido(antigo, "20.00", undefined).valor_unit, "20,00");
  const novo = C.comPrecoNovo(C.comPrecoResolvido(noCarrinho(), "11.00", "c1"), [preco("20.00")], "20.00", "c1");
  assert.deepEqual([novo.valor_unit, novo.preco_regra, novo.preco_regra_de], ["20,00", undefined, undefined]);
  const faixa = C.comPrecoNovo(noCarrinho(), [preco("20.00")], "12.00", "c1");
  assert.deepEqual([faixa.valor_unit, faixa.preco_regra, faixa.preco_regra_de], ["12,00", "12.00", "1|c1"]);
});
