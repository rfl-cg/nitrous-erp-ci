import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// TEST-126 e ROB-143: a linha do pedido como vai ao `POST /promocoes/simular` (`itemDe`, `pages/vendas/promocoes.ts`): a embalagem
// vira unidade base (quantidade × fator, total da linha ÷ essa quantidade) e o desconto em % vira reais, partindo do mesmo valor
// que a gravação cobra. O código é o de produção; contas feitas à mão.

const { itemDe } = await carregar("pages/vendas/promocoes.ts");
const { adicionarLinha } = await carregar("pages/vendas/blocos-calculo.ts");

const linha = (parte) => ({ item_id: "item-1", quantidade: "", valor_unit: "", desconto: "", desconto_tipo: "valor", ...parte });
const fardo = (fator) => ({ id: "emb-1", sigla: "FD", fator });
// o que o servidor lê como número (`api/internal/platform/num/precisao.go`, `rePrecisao`): até 10 casas
const NUMERO_DO_SERVIDOR = /^-?\d{1,12}(\.\d{1,10})?$/;

test("linha simples: vírgula e ponto de milhar viram o formato da API", () => {
  assert.deepEqual(itemDe(linha({ quantidade: "3", valor_unit: "10,50" })), { item_id: "item-1", quantidade: "3", valor_unit: "10.5", desconto: "0", manual: false });
  assert.deepEqual(itemDe(linha({ quantidade: "2,5", valor_unit: "1.234,56", desconto: "5,25" })), { item_id: "item-1", quantidade: "2.5", valor_unit: "1234.56", desconto: "5.25", manual: false });
});

test("preço digitado à mão vai marcado", () => {
  assert.equal(itemDe(linha({ quantidade: "1", valor_unit: "1", manual: true })).manual, true);
});

test("embalagem: quantidade × fator e valor ÷ fator com 10 casas; o desconto em reais é o da linha, sem dividir", () => {
  // 2 fardos de 12 a 20,50: 24 un a 20,50 ÷ 12 = 1,708333…
  assert.deepEqual(itemDe(linha({ quantidade: "2", valor_unit: "20,50", desconto: "5,25", embalagem: fardo(12) })), {
    item_id: "item-1",
    quantidade: "24",
    valor_unit: "1.7083333334",
    desconto: "5.25",
    manual: false,
  });
  assert.equal(itemDe(linha({ quantidade: "1,5", valor_unit: "9", embalagem: fardo(6) })).quantidade, "9");
});

test("desconto percentual: sobre quantidade × valor, com até 4 casas", () => {
  // 3 × 19,90 = 59,70; 10% = 5,97; 12,5% = 7,4625
  const l = { quantidade: "3", valor_unit: "19,90", desconto_tipo: "percentual" };
  assert.equal(itemDe(linha({ ...l, desconto: "10" })).desconto, "5.97");
  assert.equal(itemDe(linha({ ...l, desconto: "12,5" })).desconto, "7.4625");
  // na embalagem o percentual é sobre o valor cheio (2 × 20,50 = 41,00)
  assert.equal(itemDe(linha({ quantidade: "2", valor_unit: "20,50", desconto: "10", desconto_tipo: "percentual", embalagem: fardo(12) })).desconto, "4.1");
});

test("campos vazios ou inválidos: quantidade e preço vão vazios, como na gravação, e o desconto zerado", () => {
  const vazia = { item_id: "item-1", quantidade: "", valor_unit: "", desconto: "0", manual: false };
  assert.deepEqual(itemDe(linha({})), vazia);
  assert.deepEqual(itemDe(linha({ desconto_tipo: "percentual" })), vazia);
  // na embalagem a quantidade base de um campo inválido é zero: a tela não simula
  assert.deepEqual(itemDe(linha({ quantidade: "abc", valor_unit: "x", desconto: "-", embalagem: fardo(12) })), { ...vazia, quantidade: "0" });
});

// ROB-143: quantidade × unitário, que é o que o `Simular` multiplica, fecha no centavo com quantidade da embalagem × preço
const cheio = (s) => (Number(s.quantidade) * Number(s.valor_unit)).toFixed(2);

test("o total da embalagem na simulação é o da gravação", () => {
  const s = itemDe(linha({ quantidade: "100", valor_unit: "20,50", embalagem: fardo(12) }));
  assert.equal(s.quantidade, "1200");
  assert.equal(cheio(s), "2050.00");
  // meio centavo: 1,5 × 10,01 = 15,015, que o servidor arredonda para cima
  assert.equal(cheio(itemDe(linha({ quantidade: "1,5", valor_unit: "10,01", embalagem: fardo(6) }))), "15.02");
});

test("quantidade base sem resto binário, nas casas que o servidor usa", () => {
  const a = itemDe(linha({ quantidade: "1,1", valor_unit: "30", embalagem: fardo(3) }));
  assert.deepEqual([a.quantidade, a.valor_unit], ["3.3", "10"]);
  assert.equal(itemDe(linha({ quantidade: "3", valor_unit: "7", embalagem: fardo(0.35) })).quantidade, "1.05");
  for (const v of [a.quantidade, a.valor_unit]) assert.match(v, NUMERO_DO_SERVIDOR);
  // 1 × 0,123456: 4 casas por padrão; a empresa com 6 casas fica com as 6
  const l = linha({ quantidade: "1", valor_unit: "1", embalagem: fardo(0.123456) });
  assert.equal(itemDe(l).quantidade, "0.1235");
  assert.equal(itemDe(l, 6).quantidade, "0.123456");
});

test("preço vazio não vira zero: na linha nova o servidor escolhe, em qualquer tabela (ROB-151)", () => {
  const precos = [
    { tabela_id: "varejo", nome: "Varejo", valor: "10.00", padrao: true },
    { tabela_id: "atacado", nome: "Atacado", valor: "8.00", padrao: false },
  ];
  const l = { quantidade: "2", precos, desconto: "10", desconto_tipo: "percentual" };
  // o percentual vai como digitado, com a tabela: uma regra por quantidade ou cliente pode mudar o preço no servidor (ROB-146)
  const padrao = itemDe(linha({ ...l, tabela_id: "varejo" }));
  assert.deepEqual([padrao.valor_unit, padrao.desconto, padrao.desconto_tipo, padrao.tabela_id], ["", "10", "percentual", "varejo"]);
  // em reais nada depende do preço
  const reais = itemDe(linha({ ...l, desconto: "1,50", desconto_tipo: "valor", tabela_id: "varejo" }));
  assert.deepEqual([reais.valor_unit, reais.desconto, reais.tabela_id, "desconto_tipo" in reais], ["", "1.5", "varejo", false]);
  const outra = itemDe(linha({ ...l, tabela_id: "atacado" }));
  assert.deepEqual([outra.valor_unit, outra.desconto, outra.desconto_tipo, outra.tabela_id], ["", "10", "percentual", "atacado"]);
  // `auto` não diz se a linha é gravada (a carga do pedido e o «adicionar» ligam): só os itens do pedido gravado dizem
  assert.equal(itemDe(linha({ ...l, tabela_id: "atacado", auto: true })).valor_unit, "");
  // na embalagem o preço é o do servidor (o próprio dela ou o da tabela escolhida × fator)
  const emb = itemDe(linha({ ...l, tabela_id: "atacado", embalagem: fardo(12) }));
  assert.deepEqual([emb.quantidade, emb.valor_unit, emb.desconto, emb.tabela_id], ["24", "", "10", "atacado"]);
});

test("preço apagado em item que o pedido já tinha: vai o preço da tabela, ao qual a gravação volta, sem regra (ROB-151)", () => {
  const precos = [
    { tabela_id: "varejo", nome: "Varejo", valor: "10.00", padrao: true },
    { tabela_id: "atacado", nome: "Atacado", valor: "8.00", padrao: false },
  ];
  const jaGravados = new Set(["item-1"]);
  const l = { quantidade: "2", precos, desconto: "10", desconto_tipo: "percentual", auto: true };
  for (const [tabela_id, valor, desconto] of [["varejo", "10", "2"], ["atacado", "8", "1.6"]]) {
    assert.deepEqual(itemDe(linha({ ...l, tabela_id }), 4, jaGravados), { item_id: "item-1", quantidade: "2", valor_unit: valor, desconto, manual: false });
  }
  // item trocado na linha (variação, substituto) é novo para a gravação
  const trocado = itemDe(linha({ ...l, item_id: "item-2", tabela_id: "atacado" }), 4, jaGravados);
  assert.deepEqual([trocado.valor_unit, trocado.tabela_id], ["", "atacado"]);
  // preço digitado continua valendo, e a embalagem continua com o servidor
  assert.equal(itemDe(linha({ ...l, tabela_id: "atacado", valor_unit: "7" }), 4, jaGravados).valor_unit, "7");
  assert.equal(itemDe(linha({ ...l, tabela_id: "atacado", embalagem: fardo(12) }), 4, jaGravados).valor_unit, "");
});

test("preço apagado na embalagem: vão o id dela e a tabela, para o servidor usar o preço que a gravação usa (ROB-146)", () => {
  const precos = [{ tabela_id: "varejo", nome: "Varejo", valor: "10.00", padrao: true }];
  const l = { quantidade: "2", precos, tabela_id: "varejo", embalagem: fardo(12) };
  assert.deepEqual(itemDe(linha(l)), { item_id: "item-1", quantidade: "24", valor_unit: "", desconto: "0", desconto_tipo: "valor", manual: false, embalagem_id: "emb-1", tabela_id: "varejo" });
  // em item que o pedido já tinha vai também o fator da linha: a caixa gravada pode não ser a do cadastro
  assert.equal(itemDe(linha(l), 4, new Set(["item-1"])).fator, "12");
  // o percentual vai como digitado: os reais dependem do preço que só o servidor sabe
  const s = itemDe(linha({ ...l, desconto: "12,5", desconto_tipo: "percentual" }));
  assert.deepEqual([s.desconto, s.desconto_tipo], ["12.5", "percentual"]);
  // com o preço digitado, nada muda: o valor vai por unidade base
  assert.equal("embalagem_id" in itemDe(linha({ ...l, valor_unit: "24" })), false);
});

test("desconto com fração de centavo vai inteiro: o arredondamento é o do servidor", () => {
  // 10,05 × 10% = 1,005 (no binário, 1,0050000000000001)
  assert.equal(itemDe(linha({ quantidade: "1", valor_unit: "10,05", desconto: "10", desconto_tipo: "percentual" })).desconto, "1.005");
});

test("somar o mesmo item na linha não deixa resto binário na quantidade", () => {
  const base = linha({ quantidade: "1,1" });
  const r = adicionarLinha([base], linha({ quantidade: "2,2" }));
  assert.deepEqual([r.somou, r.linhas.length, r.linhas[0].quantidade], [true, 1, "3.3"]);
});
