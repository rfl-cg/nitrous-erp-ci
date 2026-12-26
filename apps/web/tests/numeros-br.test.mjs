import { test } from "node:test";
import assert from "node:assert/strict";
import { apiNum, decimalEditavel, n2, qtd, numeroAte, numeroCasas } from "../src/lib/numeros.ts";
import { arred, decimalApi, paraCentavos, parseNum, parseNumOuZero } from "../../../packages/numeros/src/index.ts";

// DUP-51: as implementações antigas (que moravam em pages/itens/comum.tsx e lib/format.ts) são o oráculo;
// a saída dos helpers em lib/numeros.ts tem de ser idêntica.
const decimalApiAntigo = (s) => {
  const texto = s.trim().replace(/^R\$\s*/, "");
  return texto.includes(",") ? texto.replace(/\./g, "").replace(",", ".") : texto;
};
function parseNumAntigo(s) {
  if (s === null || s === undefined) return NaN;
  if (typeof s === "number") return s;
  let t = s.trim().replace(/^R\$\s*/, "");
  if (!t) return NaN;
  if (t.includes(",")) t = t.replace(/\./g, "").replace(",", ".");
  return Number(t);
}
const n2Antigo = (v) => { const n = parseNumAntigo(v); return Number.isFinite(n) ? numeroCasas(n, 2) : ""; };
const qtdAntigo = (v) => { const n = parseNumAntigo(v); return Number.isFinite(n) ? numeroAte(n, 3) : "—"; };
const apiNumAntigo = (s) => {
  const texto = decimalApiAntigo(s ?? "");
  if (/^-?\d+(?:\.\d*)?$/.test(texto)) return texto.includes(".") ? texto.replace(/0+$/, "").replace(/\.$/, "") : texto;
  const n = parseNumAntigo(texto);
  return Number.isFinite(n) ? String(n) : "";
};

const ENTRADAS = ["1.234,5", "1234.5", "R$ 12,50", "R$12,50", "", "  ", "abc", "-3,5", "-1.000,25", "0", "2,500", "12.50", "1,5e3", null, undefined, 7, -2.5, 0.1234];

test("parseNum, n2, qtd, apiNum e decimalApi seguem iguais à saída antiga", () => {
  for (const e of ENTRADAS) {
    assert.deepEqual(parseNum(e), parseNumAntigo(e), `parseNum(${JSON.stringify(e)})`);
    assert.equal(n2(e), n2Antigo(e), `n2(${JSON.stringify(e)})`);
    assert.equal(qtd(e), qtdAntigo(e), `qtd(${JSON.stringify(e)})`);
    if (typeof e !== "number") assert.equal(apiNum(e), apiNumAntigo(e), `apiNum(${JSON.stringify(e)})`);
    if (typeof e === "string") assert.equal(decimalApi(e), decimalApiAntigo(e), `decimalApi(${JSON.stringify(e)})`);
  }
});

test("casos conhecidos", () => {
  assert.equal(parseNum("1.234,5"), 1234.5);
  assert.equal(parseNum("1234.5"), 1234.5);
  assert.equal(parseNum("R$ 12,50"), 12.5);
  assert.ok(Number.isNaN(parseNum("")));
  assert.ok(Number.isNaN(parseNum("abc")));
  assert.equal(parseNum("-3,5"), -3.5);
  assert.equal(apiNum("12,50"), "12.5");
  assert.equal(apiNum(""), "");
  assert.equal(n2("1234,5"), "1.234,50");
  assert.equal(qtd("2,500"), "2,5");
  assert.equal(qtd("abc"), "—");
});

// UX-60: a devolução e o detalhe da nota imprimem a quantidade da API («2.5000», «3.000») por qtd().
test("UX-60: qtd() da quantidade que a API devolve com casas fixas", () => {
  assert.equal(qtd("2.5000"), "2,5");
  assert.equal(qtd("3.000"), "3");
  assert.equal(qtd("1500.000"), "1.500");
  assert.equal(qtd("0.250"), "0,25");
  assert.equal(qtd(""), "—");
  assert.equal(qtd(undefined), "—");
});

// ROB-16: os sites que mandavam `replace(",", ".")` agora usam `decimalApi` (string para a API, vazio continua vazio).
test("ROB-16: decimalApi nas notas, impostos da loja, pagamentos, atividades e entregas", () => {
  const casos = [["1.234,5", "1234.5"], ["1234,5", "1234.5"], ["1234.5", "1234.5"], ["12,50", "12.50"], ["", ""], ["1.000,5", "1000.5"], ["1.234,56", "1234.56"]];
  for (const [entrada, esperado] of casos) assert.equal(decimalApi(entrada), esperado, `decimalApi(${JSON.stringify(entrada)})`);
  // offline/entregas.ts: Number(decimalApi(valor)).toFixed(2)
  assert.equal(Number(decimalApi("1.234,5")).toFixed(2), "1234.50");
  assert.equal(Number(decimalApi("12,50")).toFixed(2), "12.50");
});

test("ROB-16: apiNum e parseNum com milhar, ponto, vírgula e vazio", () => {
  const casos = [["1.234,5", "1234.5", 1234.5], ["1234,5", "1234.5", 1234.5], ["1234.5", "1234.5", 1234.5], ["12,50", "12.5", 12.5], ["", "", NaN]];
  for (const [entrada, api, num] of casos) {
    assert.equal(apiNum(entrada), api, `apiNum(${JSON.stringify(entrada)})`);
    assert.deepEqual(parseNum(entrada), num, `parseNum(${JSON.stringify(entrada)})`);
  }
});

// ROB-18: o campo de custo do console usa Math.max(0, parseNumOuZero(v)).
test("parseNumOuZero lê o número digitado e devolve 0 para vazio ou inválido", () => {
  const custo = (v) => Math.max(0, parseNumOuZero(v));
  assert.equal(custo("1.234,50"), 1234.5);
  assert.equal(custo("1234,5"), 1234.5);
  assert.equal(custo("1234.5"), 1234.5);
  assert.equal(custo(""), 0);
  assert.equal(custo("abc"), 0);
  assert.equal(custo("-3,5"), 0);
});

// DUP-87: as contas copiadas nas telas (centavos/r2, q3, `/ 10000`, cent/centavosDe) são o oráculo; a saída tem de ser
// idêntica, inclusive o -0 e os casos em que o binário decide o meio (1.005 → 1, mas 2.675 → 2.68).
const r2Antigo = (n) => Math.round(n * 100) / 100;
const q3Antigo = (n) => Math.round(n * 1000) / 1000;
const r4Antigo = (n) => Math.round(n * 10000) / 10000;
const centAntigo = (n) => Math.round(n * 100);
const AMOSTRA = [0, -0, 0.005, 0.015, 1.005, 2.675, 1.255, 10.235, 1234.565, 0.1 + 0.2, 1 / 3, 2 / 3, 99.995, 0.0005, 0.00005, 1.23456, -0.005, -0.5, -1.005, -2.675, -1234.565, -1 / 3, 1e9 + 0.125, NaN, Infinity, -Infinity];

test("DUP-87: arred e paraCentavos dão o mesmo número que as contas antigas (Object.is)", () => {
  for (const n of AMOSTRA) {
    assert.ok(Object.is(arred(n), r2Antigo(n)), `arred(${n})`);
    assert.ok(Object.is(arred(n, 2), r2Antigo(n)), `arred(${n}, 2)`);
    assert.ok(Object.is(arred(n, 3), q3Antigo(n)), `arred(${n}, 3)`);
    assert.ok(Object.is(arred(n, 4), r4Antigo(n)), `arred(${n}, 4)`);
    assert.ok(Object.is(paraCentavos(n), centAntigo(n)), `paraCentavos(${n})`);
  }
  // varredura densa: todo milésimo de -50 a 50 e frações de quantidade e preço unitário
  for (let i = -50000; i <= 50000; i++) {
    const n = i / 1000;
    const m = i * 0.0007;
    assert.ok(Object.is(arred(n), r2Antigo(n)), `arred(${n})`);
    assert.ok(Object.is(arred(m, 3), q3Antigo(m)), `arred(${m}, 3)`);
    assert.ok(Object.is(arred(m, 4), r4Antigo(m)), `arred(${m}, 4)`);
    assert.ok(Object.is(paraCentavos(n), centAntigo(n)), `paraCentavos(${n})`);
  }
});

test("DUP-87: valores conhecidos (o binário manda, como antes; o servidor arredonda em decimal)", () => {
  assert.equal(arred(1.234), 1.23);
  assert.equal(arred(0.005), 0.01);
  assert.equal(arred(1.005), 1); // 1.005 é 1.00499999… em binário
  assert.equal(arred(2.675), 2.68); // 2.675 * 100 dá 267.5 exato no binário
  assert.equal(arred(-0.005), -0); // Math.round(-0.5) = -0
  assert.equal(arred(-1.235), -1.24);
  assert.equal(arred(0), 0);
  assert.equal(arred(1.23456, 3), 1.235);
  assert.equal(arred(1.23456, 4), 1.2346);
  assert.equal(String(arred(2.5, 3)), "2.5");
  assert.equal(paraCentavos(12.5), 1250);
  assert.equal(paraCentavos(1.005), 100);
  assert.equal(paraCentavos(2.675), 268);
  assert.equal(paraCentavos(-2.675), -267);
  assert.equal(paraCentavos(0), 0);
});

// UX-62: a quantidade decimal-texto da API («5.000») aparece com `qtd()` na tela e abre o campo de edição com `decimalEditavel(v, 0)`
// (o `quantidadeEditavel` das telas de Itens). Abrir e salvar sem mexer não muda o valor.
test("UX-62: quantidade da API aparece em pt-BR e volta igual do campo de edição", () => {
  const casos = [["5.000", "5", "5"], ["2.500", "2,5", "2.5"], ["1.000", "1", "1"], ["1234.500", "1.234,5", "1234.5"], ["12345.000", "12.345", "12345"], ["0.250", "0,25", "0.25"]];
  for (const [api, tela, volta] of casos) {
    assert.equal(qtd(api), tela, `qtd(${api})`);
    const campo = decimalEditavel(api, 0);
    assert.equal(apiNum(campo), volta, `ida e volta de ${api} (campo «${campo}»)`);
    assert.equal(Number(apiNum(campo)), Number(api));
  }
  // O texto do campo não pode usar o ponto de milhar sozinho: «12.345» voltaria como 12,345 (por isso o campo não usa `qtd()` em inteiro de milhar).
  assert.equal(decimalEditavel("12345.000", 0), "12345");
});

// UX-63: valor que abre um campo editável tem de voltar igual pelo apiNum (sem o «12.345» do qtd(), que o apiNum lê como 12,345).
test("quantidadeEditavel: abrir e salvar sem mexer devolve o mesmo valor (qtd_minima, fator, quantidade)", async () => {
  const { quantidadeEditavel } = await import("../src/lib/numeros.ts");
  const casos = [["12345.000", "12345"], ["1000.0000", "1000"], ["5.000", "5"], ["2.5000", "2,5"], ["1234.5", "1.234,5"], ["0.250", "0,25"], ["10", "10"], ["0.000", "0"]];
  for (const [api, tela] of casos) {
    assert.equal(quantidadeEditavel(api), tela, `abre ${api}`);
    assert.equal(Number(apiNum(quantidadeEditavel(api))), Number(api), `ida e volta de ${api}`);
  }
  assert.equal(quantidadeEditavel(12345), "12345");
  assert.equal(quantidadeEditavel(null), "");
  assert.equal(quantidadeEditavel(""), "");
  // o formatador de exibição continua agrupando milhar (a tela não muda) e é justamente o que não pode abrir campo
  assert.equal(qtd("12345.000"), "12.345");
  assert.notEqual(Number(apiNum(qtd("12345.000"))), 12345, "o qtd() não faz a ida e a volta: por isso a guarda");
});
