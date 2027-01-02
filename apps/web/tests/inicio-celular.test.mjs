import assert from "node:assert/strict";
import test from "node:test";
import { doEndereco, periodoDoEndereco } from "../src/lib/filtro-endereco.ts";
import { alturas, comparacaoDoDia, resumoDeNomes, semanaDoInicio, valorEmLinhas, valorLongo, vendasDoDia } from "../src/painel/celular/inicio-regras.ts";

// CEL-03: o Início do celular. 2026-12-26 é um sábado; as datas são fixas.
const SABADO = "2026-12-26";

test("a semana do cartão começa no mesmo dia da semana anterior", () => {
  assert.deepEqual(semanaDoInicio(SABADO), { de: "2026-12-19", ate: SABADO });
});

test("o total é o de hoje, a comparação é com o sábado anterior e as barras são os 7 últimos dias", () => {
  const v = vendasDoDia([1000, 1, 2, 3, 4, 5, 6, 1180], SABADO);
  assert.equal(v.total, 1180);
  assert.equal(v.anterior, 1000);
  assert.deepEqual(v.dias.map((d) => d.rotulo), ["dom", "seg", "ter", "qua", "qui", "sex", "hoje"]);
  assert.deepEqual(v.dias.map((d) => d.hoje), [false, false, false, false, false, false, true]);
  assert.equal(v.dias[0].dia, "2026-12-20");
  assert.equal(v.dias[6].dia, SABADO);
});

test("a frase de comparação concorda com o dia da semana", () => {
  assert.deepEqual(comparacaoDoDia(1180, 1000, SABADO), { texto: "18 % acima do sábado anterior", tom: "sucesso" });
  assert.deepEqual(comparacaoDoDia(500, 1000, "2026-12-28"), { texto: "50 % abaixo da segunda-feira anterior", tom: "perigo" });
  assert.deepEqual(comparacaoDoDia(1000, 1000, "2026-12-27"), { texto: "Mesmo valor do domingo anterior", tom: "neutro" });
  assert.deepEqual(comparacaoDoDia(100, 0, "2026-12-28"), { texto: "Sem vendas na segunda-feira anterior", tom: "neutro" });
});

test("um dia com venda nunca some do gráfico", () => {
  assert.deepEqual(alturas([{ valor: 0 }, { valor: 1 }, { valor: 1000 }]), [0, 4, 100]);
  assert.deepEqual(alturas([{ valor: 0 }, { valor: 0 }]), [0, 0]);
});

test("os nomes dos itens mostram os primeiros e quantos faltam", () => {
  assert.equal(resumoDeNomes(["Arroz 5 kg", "Leite 1 L", "Café"], 7), "Arroz 5 kg, Leite 1 L e mais 5");
  assert.equal(resumoDeNomes(["Arroz 5 kg"], 1), "Arroz 5 kg");
});

test("o período do endereço só vale quando as duas datas fazem sentido", () => {
  assert.deepEqual(periodoDoEndereco(`?de=${SABADO}&ate=${SABADO}`, SABADO), { de: SABADO, ate: SABADO, rotulo: "Hoje" });
  assert.deepEqual(periodoDoEndereco("?de=2026-12-01&ate=2026-12-26", SABADO), { de: "2026-12-01", ate: SABADO, rotulo: "01/12/2026 a 26/12/2026" });
  assert.equal(periodoDoEndereco("", SABADO), null);
  assert.equal(periodoDoEndereco("?de=2026-12-26&ate=2026-12-01", SABADO), null);
  assert.equal(periodoDoEndereco("?de=hoje&ate=hoje", SABADO), null);
});

test("o filtro do endereço perde as aspas que o roteador põe no texto com forma de JSON", () => {
  assert.equal(doEndereco("ativo", "?situacao_estoque=abaixo_minimo&ativo=%22true%22"), "true");
  assert.equal(doEndereco("situacao_estoque", "?situacao_estoque=abaixo_minimo&ativo=%22true%22"), "abaixo_minimo");
  assert.equal(doEndereco("loja", "?loja=todas"), "todas");
  assert.equal(doEndereco("loja", ""), "");
  assert.equal(doEndereco("q", "?q=%22"), '"'); // uma aspa sozinha não é par
});

test("o valor do cartão só muda de linha entre «R$» e o número, e o número longo pede a largura toda", () => {
  assert.equal(valorEmLinhas("R$\u00a01.234.567,89"), "R$ 1.234.567,89");
  assert.equal(valorLongo("R$\u00a099.999,99"), false);
  assert.equal(valorLongo("R$\u00a0100.000,00"), true);
  assert.equal(valorLongo(""), false);
});
