import assert from "node:assert/strict";
import test from "node:test";
import { brl } from "../src/lib/format.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto, sem o resolvedor do Vite.
import { brlCusto, brlSemCentavos, compacto, inteiro, numeroAte, numeroCasas, numeroEntre, porcentagem, porcentoDecimal } from "../src/lib/numeros.ts";
import { brlCentavos } from "../src/pages/precos/util.ts";
import { curto, fmtPct, formatar } from "../src/painel/graficos/util.ts";

// DUP-03: as cópias antigas (espalhadas pelas telas, antes de lib/format.ts) estão abaixo, copiadas como eram.
// Servem só de referência: a saída do helper novo tem de ser idêntica, caractere por caractere.
const legado = {
  precos: new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL" }),
  custo: new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL", minimumFractionDigits: 2, maximumFractionDigits: 4 }),
  painelBrl0: new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL", maximumFractionDigits: 0 }),
  percentCampanhas: new Intl.NumberFormat("pt-BR", { style: "percent", maximumFractionDigits: 1 }),
  fmt2: new Intl.NumberFormat("pt-BR", { minimumFractionDigits: 2, maximumFractionDigits: 2 }),
  formatoPercentual: new Intl.NumberFormat("pt-BR", { minimumFractionDigits: 4, maximumFractionDigits: 4 }),
  fmtQ: new Intl.NumberFormat("pt-BR", { maximumFractionDigits: 3 }),
  painelInt: new Intl.NumberFormat("pt-BR", { maximumFractionDigits: 0 }),
  compacto: new Intl.NumberFormat("pt-BR", { notation: "compact", maximumFractionDigits: 1 }),
};
const legadoBrl = (n) => (n === null || n === undefined || n === "" ? "—" : legado.precos.format(Number(n)));
const legadoBrlCentavos = (c) => (c === null || c === undefined ? "—" : legado.precos.format(c / 100));
const legadoCusto = (v) => (v === null || v === undefined || v === "" ? "—" : legado.custo.format(Number(v)));
const legadoPercentual = (n, total) => (total ? legado.percentCampanhas.format(n / total) : "—");
const legadoRoiPct = (valor) => Number(valor).toLocaleString("pt-BR", { minimumFractionDigits: 2 }) + "%";
const legadoFmtPct = (v, d = 1) => v.toLocaleString("pt-BR", { maximumFractionDigits: d, minimumFractionDigits: d }) + "%";
const legadoCurto = (v) => {
  const a = Math.abs(v);
  if (a >= 1e6) return (v / 1e6).toLocaleString("pt-BR", { maximumFractionDigits: 1 }) + " mi";
  if (a >= 1e3) return (v / 1e3).toLocaleString("pt-BR", { maximumFractionDigits: 1 }) + " mil";
  return String(Math.round(v));
};
const legadoValor = (n) => (Number.isFinite(n) ? legado.formatoPercentual.format(n) : "");

const NUMEROS = [0, -0, 1, -1, 0.5, -0.5, 0.125, 2.5, 12.3456, 99.995, 1234.5, -1234.5, 1234567.891, -9876543.21, 1e9, NaN, Infinity, -Infinity];
const NULOS = [null, undefined, ""];

test("moeda com centavos (brl): igual à cópia de precos/util e de ROI/Contagens", () => {
  for (const n of [...NUMEROS.filter(Number.isFinite), "1234.5", "0"]) assert.equal(brl(n), legadoBrl(n), `brl(${n})`);
  for (const n of NULOS) assert.equal(brl(n), "—", `brl(${String(n)})`);
  assert.equal(brl(1234.5), "R$ 1.234,50");
  assert.equal(brl(-1234.5), "-R$ 1.234,50");
  assert.equal(brl(0), "R$ 0,00");
});

test("brlCentavos (precos): centavos inteiros viram reais; null vira «—»", () => {
  for (const c of [0, 1, 199, 123456, -250, 99999999]) assert.equal(brlCentavos(c), legadoBrlCentavos(c), `brlCentavos(${c})`);
  assert.equal(brlCentavos(null), "—");
  assert.equal(brlCentavos(undefined), "—");
  assert.equal(brlCentavos(199), "R$ 1,99");
});

test("moeda sem centavos (painel brl0): arredonda para o inteiro", () => {
  for (const n of NUMEROS) assert.equal(brlSemCentavos(n), legado.painelBrl0.format(n), `brlSemCentavos(${n})`);
  assert.equal(brlSemCentavos(1234.5), "R$ 1.235");
  assert.equal(brlSemCentavos(-0.4), "-R$ 0");
});

test("moeda de custo (2 a 4 casas): igual ao custoBRL de CustoLoja", () => {
  for (const v of [...NUMEROS.filter(Number.isFinite), "12.3456", "0.5", "1234.56789"]) assert.equal(brlCusto(v), legadoCusto(v), `brlCusto(${v})`);
  for (const v of NULOS) assert.equal(brlCusto(v), "—", `brlCusto(${String(v)})`);
  assert.equal(brlCusto(12.3456), "R$ 12,3456");
});

test("percentual de campanha (ratio em porcentagem, 1 casa): igual ao percentual de Campanhas", () => {
  const casos = [[0, 10], [1, 3], [5, 0], [7, 7], [123, 1000], [2, 3]];
  for (const [n, total] of casos) {
    const novo = total ? porcentagem(n / total) : "—";
    assert.equal(novo, legadoPercentual(n, total), `${n}/${total}`);
  }
  assert.equal(porcentagem(0.1234), legado.percentCampanhas.format(0.1234));
  assert.equal(porcentagem(0.1234), "12,3%");
});

test("porcentagem do ROI (2 a 3 casas com «%», sem separador de espaço): igual ao pct de ROI", () => {
  for (const v of [0, 1, -2.5, 12.3456, 99.9999, 1234.5, NaN]) assert.equal(porcentoDecimal(v), legadoRoiPct(v), `porcentoDecimal(${v})`);
  for (const v of ["12.3456", "0", "-7.1"]) assert.equal(porcentoDecimal(Number(v)), legadoRoiPct(v), `ROI ${v}`);
});

test("número com N casas fixas: 2 (fmt2, formatoValor) e 4 (formatoPercentual)", () => {
  for (const n of NUMEROS) {
    assert.equal(numeroCasas(n, 2), legado.fmt2.format(n), `numeroCasas(${n}, 2)`);
    assert.equal(numeroCasas(n, 4), legado.formatoPercentual.format(n), `numeroCasas(${n}, 4)`);
  }
  assert.equal(numeroCasas(12.5, 2), "12,50");
  assert.equal(numeroCasas(0.125, 4), "0,1250");
});

test("número com até N casas (fmtQ, 3 casas) e inteiro (painel int, FluxoCaixa)", () => {
  for (const n of NUMEROS) {
    assert.equal(numeroAte(n, 3), legado.fmtQ.format(n), `numeroAte(${n}, 3)`);
    assert.equal(inteiro(n), legado.painelInt.format(n), `inteiro(${n})`);
  }
  assert.equal(numeroAte(2.5, 3), "2,5");
  // Qualquer inteiro de casas, não só 0 a 4 (antes: TypeError ao ler a tabela).
  assert.equal(numeroCasas(1.5, 5), new Intl.NumberFormat("pt-BR", { minimumFractionDigits: 5, maximumFractionDigits: 5 }).format(1.5));
  assert.equal(numeroCasas(1.5, 5), "1,50000");
  assert.equal(numeroCasas(2.5, 0), "3");
  assert.equal(numeroAte(0.123456, 5), "0,12346");
  assert.equal(numeroAte(1.5, 0), "2");
  assert.equal(numeroAte(0.5, 6), "0,5");
  assert.equal(numeroAte(3, 3), "3");
  assert.equal(inteiro(2.5), "3");
});

test("compacto (Pareto): 1 casa, notação compacta", () => {
  for (const n of NUMEROS) assert.equal(compacto(n), legado.compacto.format(n), `compacto(${n})`);
  assert.equal(compacto(12345), "12,3\u00a0mil");
});

test("percentual de painel (fmtPct, 0 e 1 casa) e curto (eixos)", () => {
  for (const v of [...NUMEROS]) {
    assert.equal(fmtPct(v), legadoFmtPct(v), `fmtPct(${v})`);
    assert.equal(fmtPct(v, 0), legadoFmtPct(v, 0), `fmtPct(${v}, 0)`);
  }
  for (const v of [0, 999, 1000, 1550, -2500, 1e6, 2.5e6, -3.2e6, 12.7, NaN]) assert.equal(curto(v), legadoCurto(v), `curto(${v})`);
});

test("formatar (painel): cada formato continua com a saída antiga", () => {
  for (const v of NUMEROS.filter(Number.isFinite)) {
    assert.equal(formatar(v, "brl"), legado.painelBrl0.format(v), `brl ${v}`);
    assert.equal(formatar(v, "brl2"), legadoBrl(v), `brl2 ${v}`);
    assert.equal(formatar(v, "pct"), legadoFmtPct(v), `pct ${v}`);
    assert.equal(formatar(v, "int"), legado.painelInt.format(Math.round(v)), `int ${v}`);
  }
});

test("valor de relatório sem R$ (formatoPercentual com guarda de finito): NaN vira vazio", () => {
  assert.equal(legadoValor(NaN), "");
  assert.equal(legadoValor(0.25), "0,2500");
});

// DUP-03b: as telas usavam toLocaleString direto. Cada cópia abaixo é o trecho antigo, com o mesmo código da tela,
// e o teste compara a saída do helper que o substituiu (incluindo a composição feita no ponto de uso).
const legadoDanfeNum = (s) => Number(s ?? 0) || 0; // pages/fiscal/Danfe.tsx: num
const legadoDanfeFmt = (s, casas = 2) => legadoDanfeNum(s).toLocaleString("pt-BR", { minimumFractionDigits: casas, maximumFractionDigits: casas }); // Danfe.tsx:19
const legadoCustoCompras = (v) => (Math.round(v * 10000) / 10000).toLocaleString("pt-BR", { minimumFractionDigits: 2, maximumFractionDigits: 4 }); // Compras.tsx:506 e :537
const legadoCustoLeitor = (v) => (Math.round(v * 10000) / 10000).toLocaleString("pt-BR", { minimumFractionDigits: 2, maximumFractionDigits: 4 }); // LeitorCodigo.tsx:138
const legadoDecimalInativos = (valor, casas = 1) => Number(valor).toLocaleString("pt-BR", { maximumFractionDigits: casas }); // ClientesInativos.tsx:16
const legadoQTela = (n) => Number(n).toLocaleString("pt-BR", { maximumFractionDigits: 3 }); // Contagem.tsx:71
const legadoMin2 = (v) => Number(v).toLocaleString("pt-BR", { minimumFractionDigits: 2 }); // condicoes.tsx:46, CondicoesPagamento.tsx:334
const legadoMax2 = (v) => Number(v).toLocaleString("pt-BR", { maximumFractionDigits: 2 }); // condicoes.tsx:23, Lancamentos.tsx:708, CondicoesPagamento.tsx:335
const legadoPadrao = (v) => Number(v).toLocaleString("pt-BR"); // CondicoesPagamento.tsx:98 e :400, Funil, Comissoes, Corpos, Relatorio, PacoteContador
const legadoAdaptarN = (s) => (s === undefined || s === null || s === "" ? 0 : Number(s)); // painel/adaptar.ts: n

test("DUP-03b: custo de 2 a 4 casas (Compras, LeitorCodigo) sai igual à cópia antiga", () => {
  for (const v of [...NUMEROS.filter(Number.isFinite), 0.00005, 1.23456, 1234.56789]) {
    assert.equal(numeroEntre(Math.round(v * 10000) / 10000, 2, 4), legadoCustoCompras(v), `custo ${v}`);
    assert.equal(numeroEntre(Math.round(v * 10000) / 10000, 2, 4), legadoCustoLeitor(v), `leitor ${v}`);
  }
  assert.equal(numeroEntre(12.3456, 2, 4), "12,3456");
  assert.equal(numeroEntre(2.5, 2, 4), "2,50");
});

test("DUP-03b: Danfe (num + casas fixas) sai igual, com null, undefined, vazio e texto", () => {
  for (const s of ["0", "-0.5", "1234.5", "-1234567.891", "12.3456", "99.995", "abc", "", null, undefined]) {
    for (const casas of [0, 2, 3, 4]) {
      assert.equal(numeroCasas(legadoDanfeNum(s), casas), legadoDanfeFmt(s, casas), `danfe(${String(s)}, ${casas})`);
    }
  }
  assert.equal(numeroCasas(legadoDanfeNum(null), 2), "0,00");
});

test("DUP-03b: quantidades e percentuais de tela (até N casas, padrão e mínimo de 2) saem iguais", () => {
  for (const n of NUMEROS) {
    assert.equal(numeroAte(n, 1), legadoDecimalInativos(n, 1), `inativos ${n}`);
    assert.equal(numeroAte(n, 3), legadoQTela(n), `contagem ${n}`);
    assert.equal(numeroAte(n, 3), legadoPadrao(n), `padrao ${n}`);
    assert.equal(numeroAte(n, 2), legadoMax2(n), `max2 ${n}`);
    assert.equal(numeroEntre(n, 2, 3), legadoMin2(n), `min2 ${n}`);
  }
  for (const v of NULOS) {
    assert.equal(numeroAte(Number(v), 2), legadoMax2(v), `max2 ${String(v)}`);
    assert.equal(numeroEntre(Number(v), 2, 3), legadoMin2(v), `min2 ${String(v)}`);
    assert.equal(numeroAte(legadoAdaptarN(v), 3), legadoPadrao(legadoAdaptarN(v)), `adaptar ${String(v)}`);
  }
  assert.equal(numeroEntre(0.5, 2, 3), "0,50");
  assert.equal(numeroAte(1234.5, 1), "1.234,5");
});

test("DUP-03b: painel (adaptar) troca R$ e número sem regressão", () => {
  for (const n of NUMEROS.filter(Number.isFinite)) {
    assert.equal(brl(n), new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL" }).format(n), `brl ${n}`);
    assert.equal(brlSemCentavos(n), new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL", maximumFractionDigits: 0 }).format(n), `brl0 ${n}`);
  }
});

// DUP-17: as cópias de telas novas, como eram (toLocaleString à mão), contra os helpers que as substituíram.
test("DUP-17: helpers saem idênticos às cópias antigas das telas", () => {
  for (const n of [0, 1, 2.5, 3.14159, 1234.5678, 12345.6, -7.25, 0.05]) {
    assert.equal(numeroCasas(n, 1), n.toLocaleString("pt-BR", { minimumFractionDigits: 1, maximumFractionDigits: 1 }), `nota/pct ${n}`);
    assert.equal(numeroCasas(n, 2), n.toLocaleString("pt-BR", { minimumFractionDigits: 2, maximumFractionDigits: 2 }), `custos ${n}`);
    assert.equal(numeroAte(n, 1), n.toLocaleString("pt-BR", { maximumFractionDigits: 1 }), `dias ${n}`);
    assert.equal(numeroAte(n, 3), n.toLocaleString("pt-BR"), `ciclo ${n}`);
    assert.equal(numeroEntre(n, 2, 4), n.toLocaleString("pt-BR", { minimumFractionDigits: 2, maximumFractionDigits: 4 }), `preço ${n}`);
  }
});

test("digits: só os dígitos, null vira vazio e o corte é opcional (DUP-26)", async () => {
  const { digits } = await import("../src/lib/format.ts");
  assert.equal(digits("(71) 9 9999-0000"), "71999990000");
  assert.equal(digits(null), "");
  assert.equal(digits(undefined), "");
  assert.equal(digits("12.345-678", 5), "12345");
  assert.equal(digits("12", 5), "12");
  assert.equal(digits("12AB.345/0001-99"), "123450001" + "99"); // não é para CNPJ alfanumérico: tira as letras
});

test("NOMES_MES e NOMES_MES_CURTO batem com o Intl pt-BR e capitalizar dá Janeiro/Jan (DUP-26)", async () => {
  const { NOMES_MES, NOMES_MES_CURTO, capitalizar } = await import("../src/lib/datas.ts");
  assert.equal(NOMES_MES.length, 12);
  for (let i = 0; i < 12; i++) {
    const longo = new Intl.DateTimeFormat("pt-BR", { month: "long", timeZone: "UTC" }).format(new Date(Date.UTC(2024, i, 1)));
    assert.equal(NOMES_MES[i], longo);
    assert.equal(NOMES_MES_CURTO[i], NOMES_MES[i].slice(0, 3));
  }
  assert.deepEqual(NOMES_MES.map(capitalizar).slice(0, 3), ["Janeiro", "Fevereiro", "Março"]);
  assert.equal(NOMES_MES_CURTO.map(capitalizar)[11], "Dez");
});
