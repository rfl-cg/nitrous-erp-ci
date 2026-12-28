import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// CEL-05: a condição de pagamento do pedido no celular. A soma das parcelas é sempre o total, ao centavo; prazo só no boleto
// e no cartão de crédito; o ajuste de uma parcela que passa do total é recusado.

const r = await carregar("pages/campo/pagamento-regras.ts");

const soma = (valores) => valores.reduce((t, v) => t + Math.round(v * 100), 0);
const HOJE = "2026-12-10";

test("prazo só no boleto e no cartão de crédito", () => {
  assert.deepEqual(["pix", "boleto", "dinheiro", "cartao_credito", "cartao_debito", undefined].map(r.formaAceitaPrazo), [false, true, false, true, false, false]);
});

test("partes iguais: os centavos que sobram ficam na última", () => {
  assert.deepEqual(r.valoresDoPlano(r.planoIgual(3, 30, 30), 100), [33.33, 33.33, 33.34]);
  assert.equal(soma(r.valoresDoPlano(r.planoIgual(7, 30, 30), 1234567.89)), 123456789);
});

test("condição com percentuais: a última leva o resto", () => {
  const plano = { parcelas: [{ dias: 30, pct: 33.33 }, { dias: 60, pct: 33.33 }, { dias: 90, pct: 33.34 }] };
  const v = r.valoresDoPlano(plano, 100.01);
  assert.equal(soma(v), 10001);
  assert.equal(v[0], 33.33);
});

test("digitar uma parcela divide o resto entre as não alteradas", () => {
  let plano = r.ajustarValor(r.planoIgual(3, 30, 30), 300, 0, 150);
  assert.deepEqual(r.valoresDoPlano(plano, 300), [150, 75, 75]);
  plano = r.ajustarValor(plano, 300, 1, 100);
  assert.deepEqual(r.valoresDoPlano(plano, 300), [150, 100, 50]);
  // com todas as outras digitadas, a última volta a fechar a conta
  plano = r.ajustarValor(r.ajustarValor(r.planoIgual(2, 30, 30), 300, 0, 200), 300, 1, 120);
  assert.deepEqual(r.valoresDoPlano(plano, 300), [180, 120]);
  assert.deepEqual(r.valoresDoPlano(r.dividirIgualmente(plano), 300), [150, 150]);
});

test("valor que passa do total é recusado; uma parcela só não se edita", () => {
  const plano = r.planoIgual(3, 30, 30);
  assert.equal(r.ajustarValor(plano, 300, 0, 299.99), null);
  assert.equal(r.ajustarValor(plano, 300, 0, 0), null);
  assert.equal(r.ajustarValor(r.planoIgual(1, 30, 30), 300, 0, 100), null);
  // não cabe junto com o que já foi digitado, mas cabe sozinho: os outros ajustes saem
  const ajustado = r.ajustarValor(r.ajustarValor(plano, 300, 0, 200), 300, 1, 250);
  assert.deepEqual(r.valoresDoPlano(ajustado, 300), [25, 250, 25]);
});

test("item excluído: ajuste que deixou de caber é desfeito e a soma continua certa", () => {
  const plano = r.ajustarValor(r.planoIgual(3, 30, 30), 300, 0, 200);
  assert.deepEqual(r.valoresDoPlano(plano, 150), [50, 50, 50]);
  assert.equal(soma(r.valoresDoPlano(plano, 201)), 20100);
});

test("entrada: vence na data, com a própria forma, e a soma é o total", () => {
  const entrada = { valor: 90, forma_id: "pix", forma_nome: "Pix" };
  const plano = r.planoIgual(2, 30, 30, entrada);
  const ps = r.parcelasDoPlano(plano, 300, HOJE, HOJE, "bol");
  assert.deepEqual(ps, [
    { vencimento: HOJE, valor: 90, forma_id: "pix", entrada: true },
    { vencimento: "2027-01-09", valor: 105, forma_id: "bol" },
    { vencimento: "2027-02-08", valor: 105, forma_id: "bol" },
  ]);
  assert.equal(r.faltaNoPlano(plano, 300), null);
  assert.equal(r.faltaNoPlano(plano, 90), "entrada");
  assert.equal(r.faltaNoPlano(plano, 90.01), "parcelas");
  assert.equal(r.entradaSugerida(300), 90);
});

test("rascunho antigo: nenhuma parcela vence antes de hoje", () => {
  const ps = r.parcelasDoPlano(r.planoIgual(2, 30, 30), 100, "2026-10-01", HOJE, "bol");
  assert.deepEqual(ps.map((p) => p.vencimento), [HOJE, HOJE]);
});

test("vencimento da condição: emissão, fim do mês e dia fixo", () => {
  assert.equal(r.vencimentoDaCondicao({ base: "emissao", dias: 30, meses: 0 }, HOJE), "2027-01-09");
  assert.equal(r.vencimentoDaCondicao({ base: "fim_mes", dias: 10, meses: 0 }, HOJE), "2027-01-10");
  assert.equal(r.vencimentoDaCondicao({ base: "dia_fixo", dias: 31, meses: 2 }, HOJE), "2027-02-28");
});

test("prazos prontos: as condições a prazo da empresa; sem nenhuma, os de fábrica", () => {
  const condicao = (id, parcelas, ativa = true) => ({ id, nome: id, ativa, parcelas: parcelas.map(([dias, percentual], i) => ({ numero: i + 1, base: "emissao", dias, meses: 0, percentual })) });
  const daEmpresa = r.prazosProntos([condicao("vista", [[0, "100"]]), condicao("a", [[15, "50"], [45, "50"]]), condicao("off", [[30, "100"]], false)], HOJE);
  assert.deepEqual(daEmpresa.map((p) => p.chave), ["a"]);
  assert.deepEqual(daEmpresa[0].plano.parcelas, [{ dias: 15, pct: 50 }, { dias: 45, pct: 50 }]);
  const fabrica = r.prazosProntos(undefined, HOJE);
  assert.deepEqual(fabrica.map((p) => p.nome), ["30 dias", "30 e 60 dias", "30, 60 e 90 dias", "28, 35 e 42 dias"]);
  assert.ok(r.mesmoPlano(r.planoIgual(2, 30, 30), fabrica[1].plano));
  assert.ok(!r.mesmoPlano(r.ajustarValor(r.planoIgual(2, 30, 30), 100, 0, 70), fabrica[1].plano));
});

test("o prazo em palavras", () => {
  assert.equal(r.prazoDoPlano(r.planoIgual(2, 30, 30), "boleto"), "em 30 e 60 dias");
  assert.equal(r.prazoDoPlano(r.planoIgual(2, 30, 30), "cartao_credito"), "em 2 parcelas");
  assert.equal(r.prazoDoPlano(r.planoIgual(3, 30, 30, { valor: 1, forma_id: "p", forma_nome: "Pix" }), "boleto"), "com entrada e 3 parcelas");
  assert.equal(r.prazoDoPlano(r.planoIgual(6, 30, 30), "boleto"), "em 6 parcelas, a primeira em 30 dias");
});

test("pagamento anterior ao plano: a tela repete as datas e os valores que ele já tinha", () => {
  const lista = [{ vencimento: HOJE, valor: 50 }, { vencimento: "2027-01-09", valor: 30 }, { vencimento: "2027-02-08", valor: 20 }];
  const plano = r.planoDasParcelas(lista, HOJE, 100);
  assert.deepEqual(plano.parcelas, [{ dias: 0, valor: 50 }, { dias: 30, valor: 30 }, { dias: 60, valor: 20 }]);
  // divididas em partes iguais, nenhum valor fica marcado como ajustado
  assert.deepEqual(r.planoDasParcelas([{ vencimento: "2027-01-09", valor: 50 }, { vencimento: "2027-02-08", valor: 50 }], HOJE, 100).parcelas, [{ dias: 30 }, { dias: 60 }]);
});

test("prazo confirmado que o total não fecha mais é o que falta revisar", () => {
  const plano = r.planoIgual(2, 30, 30, { valor: 90, forma_id: "pix", forma_nome: "Pix" });
  assert.equal(r.planoQueFalta({ quando: "plano", plano }, 300), null);
  assert.equal(r.planoQueFalta({ quando: "plano", plano }, 90), "entrada");
  assert.equal(r.planoQueFalta({ quando: "avista", plano }, 90), null);
  assert.equal(r.planoQueFalta(undefined, 90), null);
});

test("próximo passo: entrada ou parcelas que não fecham mandam de volta ao pagamento", async () => {
  const { proximoPasso } = await carregar("pages/campo/celular/proximo.ts");
  const plano = r.planoIgual(2, 30, 30, { valor: 90, forma_id: "pix", forma_nome: "Pix" });
  const c = { itens: 1, cliente: { id: "c1", nome: "Mercadinho" }, pagamento: { confirmado: true, quando: "plano", plano }, totalFinal: 80 };
  assert.deepEqual(proximoPasso(c), { rotulo: "Revisar o pagamento", to: "/campo/pedido" });
  assert.equal(proximoPasso({ ...c, totalFinal: 300 }).to, "/campo/revisar");
});
