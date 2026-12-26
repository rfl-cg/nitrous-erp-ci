import assert from "node:assert/strict";
import test, { mock } from "node:test";
import { dataBR, dataHoraBR } from "../src/lib/format.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto.
import {
  agoraBrasilia, diaISO, fmtData, hojeISO, ultimos30Dias, fmtDataHora, fmtDataHoraAno2, fmtDataHoraCurta, fmtDataHoraSeg, fmtDiaHora, fmtDiaMes, fmtDiaSemana,
  fmtDiaSemanaMes, fmtHora, fmtMesAno, mesISO, minutosDoDia, nomeDoMes, paraInputDataHora,
  dataLocal, listaMeses, mesAnterior, somaDias, somaMesesISO, dataCurta, diasCorridos, fmtDiaISO, haTempo, deInputDataHora,
  NOMES_DIA_SEMANA, NOMES_DIA_SEMANA_CURTO, NOMES_MES, ORDEM_ISO, capitalizar, comFeira, mesAno,
  intervaloDoMes, intervaloDaSemana, ultimosDias,
} from "../src/lib/datas.ts";
import { faixa } from "../src/painel/periodo.ts";

// DUP-04: as cópias antigas (espalhadas pelas telas) estão abaixo, como eram. A saída dos helpers tem de ser idêntica.
// Rode com TZ=UTC e com TZ=America/Sao_Paulo: sem `tz`, o fuso é o do navegador (aqui, o do processo).
const SP = "America/Sao_Paulo";
const BA = "America/Bahia";
const legado = {
  dataBR: (iso) => (iso ? new Date(iso).toLocaleDateString("pt-BR") : "—"),
  dataHoraBR: (iso) => (iso ? new Date(iso).toLocaleString("pt-BR", { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" }) : "—"),
  diaHora: (iso) => new Date(iso).toLocaleString("pt-BR", { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit" }),
  curta: (iso) => new Date(iso).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short" }),
  ano2: (iso) => new Date(iso).toLocaleString("pt-BR", { day: "2-digit", month: "2-digit", year: "2-digit", hour: "2-digit", minute: "2-digit" }),
  seg: (iso) => new Date(iso).toLocaleString("pt-BR"),
  hora: (iso) => new Date(iso).toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" }),
  diaMes: (d) => d.toLocaleDateString("pt-BR", { day: "2-digit", month: "2-digit" }),
  dataLonga: (iso) => new Date(`${iso}T12:00:00`).toLocaleDateString("pt-BR", { weekday: "long", day: "2-digit", month: "2-digit" }),
  dataCurta: (iso) => new Date(`${iso}T12:00:00`).toLocaleDateString("pt-BR", { weekday: "short", day: "2-digit", month: "2-digit" }),
  semana: (dia) => new Date(`${dia}T12:00:00`).toLocaleDateString("pt-BR", { weekday: "long" }),
  mesAno: (a, n) => new Date(a, n - 1, 1).toLocaleDateString("pt-BR", { month: "long", year: "numeric" }),
  mesAnoSP: (d) => new Intl.DateTimeFormat("pt-BR", { month: "long", year: "numeric", timeZone: SP }).format(d),
  nomeMes: (i) => new Intl.DateTimeFormat("pt-BR", { month: "long", timeZone: "UTC" }).format(new Date(Date.UTC(2024, i, 1))),
  hojeSP: (d) => d.toLocaleDateString("sv-SE", { timeZone: SP }),
  hojeIntl: (d) => new Intl.DateTimeFormat("sv-SE", { timeZone: SP }).format(d),
  mesSP: (d) => new Intl.DateTimeFormat("sv-SE", { timeZone: SP, year: "numeric", month: "2-digit" }).format(d),
  mesAtual: (d) => d.toLocaleDateString("sv-SE", { timeZone: SP }).slice(0, 7),
  mesNumerico: (d) => new Intl.DateTimeFormat("en", { timeZone: SP, month: "numeric" }).format(d),
  inputDataHora: (iso, tz) => new Intl.DateTimeFormat("sv-SE", { timeZone: tz, year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" }).format(new Date(iso)).replace(" ", "T"),
  minutos: (iso, tz) => {
    const p = new Intl.DateTimeFormat("en-GB", { timeZone: tz, hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).formatToParts(new Date(iso));
    return Number(p.find((x) => x.type === "hour").value) * 60 + Number(p.find((x) => x.type === "minute").value);
  },
  agoraBrasilia: () => new Date(new Date().toLocaleString("en-US", { timeZone: SP })),
};

// Instantes perto da meia-noite de Brasília (03h UTC) e do UTC, virada de mês e de ano, horário de verão antigo e dia sem hora.
const instantes = [
  "2026-12-03T01:30:00Z", "2026-12-03T02:59:59Z", "2026-12-03T03:00:00Z", "2026-12-03T14:30:05Z", "2026-12-03T23:59:00Z",
  "2026-12-01T00:10:00Z", "2027-01-01T01:00:00Z", "2026-02-28T23:30:00Z", "2018-12-01T02:30:00Z", "2026-07-15T12:00:00.000-03:00",
  "2026-12-03", "2026-12-03T00:00:00", "2026-12-03T00:00:00-03:00",
];
const dias = ["2026-12-03", "2026-01-01", "2026-12-31", "2026-02-28"];
const mesmo = (novo, antigo) => { assert.equal(novo, antigo); };

test(`sem fuso (navegador, TZ=${process.env.TZ ?? "padrão"}): mesma saída das cópias antigas`, () => {
  for (const i of instantes) {
    mesmo(dataBR(i), legado.dataBR(i));
    mesmo(fmtData(i), legado.dataBR(i));
    mesmo(dataHoraBR(i), legado.dataHoraBR(i));
    mesmo(fmtDataHora(i), legado.dataHoraBR(i));
    mesmo(fmtDiaHora(i), legado.diaHora(i));
    mesmo(fmtDataHoraCurta(i), legado.curta(i));
    mesmo(fmtDataHoraAno2(i), legado.ano2(i));
    mesmo(fmtDataHoraSeg(i), legado.seg(i));
    mesmo(fmtHora(i), legado.hora(i));
    mesmo(fmtDiaMes(new Date(i)), legado.diaMes(new Date(i)));
    // entrada como Date e como número (ms) dão o mesmo texto que como texto
    mesmo(fmtHora(new Date(i)), legado.hora(i));
    mesmo(fmtHora(new Date(i).getTime()), legado.hora(i));
  }
  mesmo(dataBR(null), "—");
  mesmo(dataBR(undefined), "—");
  mesmo(dataBR(""), "—");
  mesmo(dataHoraBR(null), "—");
  for (const d of dias) {
    mesmo(fmtDiaSemanaMes(`${d}T12:00:00`, "long"), legado.dataLonga(d));
    mesmo(fmtDiaSemanaMes(`${d}T12:00:00`, "short"), legado.dataCurta(d));
    mesmo(fmtDiaSemana(`${d}T12:00:00`), legado.semana(d));
    mesmo(fmtData(`${d}T12:00:00`), legado.dataBR(`${d}T12:00:00`));
  }
  for (const [a, n] of [[2026, 1], [2026, 12], [2027, 2]]) mesmo(fmtMesAno(new Date(a, n - 1, 1)), legado.mesAno(a, n));
  for (let i = 0; i < 12; i++) mesmo(nomeDoMes(i), legado.nomeMes(i));
});

test("com fuso (Brasília e Bahia), em qualquer TZ do processo: virada de dia igual às cópias antigas", () => {
  for (const i of instantes) {
    const d = new Date(i);
    mesmo(diaISO(i), legado.hojeSP(d));
    mesmo(diaISO(d), legado.hojeIntl(d));
    mesmo(diaISO(d.getTime()), legado.hojeSP(d));
    mesmo(diaISO(i, BA), d.toLocaleDateString("sv-SE", { timeZone: BA }));
    mesmo(mesISO(i), legado.mesAtual(d));
    mesmo(mesISO(i), legado.mesSP(d));
    mesmo(String(Number(mesISO(i).slice(5))), legado.mesNumerico(d));
    mesmo(fmtMesAno(d, SP), legado.mesAnoSP(d));
    for (const tz of [SP, BA]) {
      mesmo(paraInputDataHora(i, tz), legado.inputDataHora(i, tz));
      mesmo(minutosDoDia(i, tz), legado.minutos(i, tz));
      mesmo(fmtHora(i, tz), d.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit", timeZone: tz }));
      mesmo(fmtDiaMes(i, tz), d.toLocaleDateString("pt-BR", { day: "2-digit", month: "2-digit", timeZone: tz }));
      mesmo(fmtDataHoraSeg(i, tz), d.toLocaleString("pt-BR", { timeZone: tz }));
      mesmo(fmtDataHoraCurta(i, tz), new Intl.DateTimeFormat("pt-BR", { timeZone: tz, dateStyle: "short", timeStyle: "short" }).format(d));
      mesmo(fmtDiaHora(i, tz), new Intl.DateTimeFormat("pt-BR", { day: "2-digit", month: "2-digit", hour: "2-digit", minute: "2-digit", timeZone: tz }).format(d));
    }
  }
  // 01h30 UTC de 3/12 ainda é 2/12 em Brasília, mesmo com o processo em UTC.
  mesmo(diaISO("2026-12-03T01:30:00Z"), "2026-12-02");
  mesmo(fmtDiaHora("2026-12-03T01:30:00Z", SP), "02/12, 22:30");
  mesmo(fmtHora("2026-12-03T01:30:00Z", SP), "22:30");
  mesmo(paraInputDataHora("2026-11-08T14:30:00Z"), "2026-11-08T11:30");
  mesmo(paraInputDataHora("2026-11-08T14:30:00Z", BA), "2026-11-08T11:30");
});

test("hoje e agoraBrasilia seguem as cópias antigas", () => {
  assert.equal(diaISO(), legado.hojeSP(new Date()));
  assert.equal(mesISO(), legado.mesAtual(new Date()));
  assert.equal(diaISO(undefined, BA), new Date().toLocaleDateString("sv-SE", { timeZone: BA }));
  assert.ok(Math.abs(agoraBrasilia().getTime() - legado.agoraBrasilia().getTime()) < 2000);
});

// DUP-05: as contas antigas de «hoje» (hojeISO de agenda, campo, preços; hojeBahia do campo; hoje do estoque, no fuso do
// navegador) continuam iguais ao helper. Testa instantes na virada do dia, em outros fusos. O processo troca process.env.TZ.
const instantesVirada = [
  "2026-12-03T02:59:59Z", "2026-12-03T03:00:00Z", "2026-12-03T02:59:59.999Z", "2026-12-04T02:59:59Z", "2026-12-04T03:00:00Z",
  "2026-12-03T11:59:59Z", "2026-12-03T12:00:00Z", "2026-06-30T23:59:59Z", "2026-07-01T00:00:00Z", "2026-03-01T00:30:00Z",
];
const doisDigitos = (n) => String(n).padStart(2, "0");
// Antigo estoque/comum hoje: campos locais do Date (fuso do processo).
const legadoLocal = (d) => `${d.getFullYear()}-${doisDigitos(d.getMonth() + 1)}-${doisDigitos(d.getDate())}`;
// Conta independente do helper: partes do fuso pedido, sem toLocaleDateString.
const legadoFuso = (d, tz) => {
  const p = Object.fromEntries(new Intl.DateTimeFormat("en-US", { timeZone: tz, year: "numeric", month: "2-digit", day: "2-digit" }).formatToParts(d).map((x) => [x.type, x.value]));
  return `${p.year}-${p.month}-${p.day}`;
};
function comTZ(tz, fn) {
  const antes = process.env.TZ;
  process.env.TZ = tz;
  try { fn(); } finally { if (antes === undefined) delete process.env.TZ; else process.env.TZ = antes; }
}

test("DUP-05: diaISO e hojeISO iguais às contas antigas, em TZ=UTC, Brasília e Tóquio", () => {
  for (const tz of ["UTC", "America/Sao_Paulo", "Asia/Tokyo"]) {
    comTZ(tz, () => {
      for (const iso of instantesVirada) {
        const d = new Date(iso);
        assert.equal(diaISO(d, null), legadoLocal(d), `local em ${tz} para ${iso}`);
        assert.equal(diaISO(d), legadoFuso(d, SP), `Brasília (padrão) em ${tz} para ${iso}`);
        assert.equal(diaISO(d, SP), legadoFuso(d, SP), `Brasília explícito em ${tz} para ${iso}`);
        assert.equal(diaISO(d, BA), legadoFuso(d, BA), `Bahia em ${tz} para ${iso}`);
      }
      // hojeISO usa o relógio: o resultado bate com a conta antes ou depois da chamada (evita falso alarme à meia-noite).
      const antesLocal = legadoLocal(new Date());
      const meioLocal = hojeISO(null);
      const depoisLocal = legadoLocal(new Date());
      assert.ok(meioLocal === antesLocal || meioLocal === depoisLocal, `hojeISO(null) em ${tz}`);
      const antesSP = legadoFuso(new Date(), SP);
      const meioSP = hojeISO();
      const depoisSP = legadoFuso(new Date(), SP);
      assert.ok(meioSP === antesSP || meioSP === depoisSP, `hojeISO() em ${tz}`);
    });
  }
});

test("Últimos 30 dias: termina no dia de Brasília, não no dia UTC (22:00 de Brasília = 01:00 UTC do dia seguinte)", () => {
  // 2026-12-02 22:00 em Brasília = 2026-12-03 01:00 UTC. A conta antiga (toISOString) dava 12-03.
  for (const tz of ["UTC", "America/Sao_Paulo", "Asia/Tokyo"]) {
    comTZ(tz, () => {
      const r = ultimos30Dias(new Date("2026-12-03T01:00:00Z"));
      assert.equal(r.ate, "2026-12-02");
      assert.equal(r.de, "2026-11-02");
      // Meia-noite de Brasília exata: o dia novo começa aqui.
      assert.deepEqual(ultimos30Dias(new Date("2026-12-03T03:00:00Z")), { de: "2026-11-03", ate: "2026-12-03" });
    });
  }
});

// DUP-17: cópias de telas novas, como eram, contra os helpers.
test("DUP-17: helpers de data saem idênticos às cópias antigas", () => {
  const iso = "2026-12-03T23:45:10Z";
  const d = new Date(iso);
  assert.equal(fmtDataHoraCurta(iso), new Date(iso).toLocaleString("pt-BR", { dateStyle: "short", timeStyle: "short" }));
  assert.equal(`${fmtData(d)} ${fmtHora(d)}`, `${d.toLocaleDateString("pt-BR")} ${d.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" })}`);
  assert.equal(
    fmtDataHora(iso, "America/Sao_Paulo"),
    new Date(iso).toLocaleString("pt-BR", { timeZone: "America/Sao_Paulo", day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" }),
  );
  assert.equal(fmtData(`2026-12-03T12:00:00`), new Date(`2026-12-03T12:00:00`).toLocaleDateString("pt-BR"));
});

// DUP-42: conta de dia e de mês (dataLocal, somaDias, somaMesesISO, mesAnterior, listaMeses).
test("DUP-42: virada de mês e de ano, dia 31 para mês de 30 dias", () => {
  assert.equal(somaDias("2026-12-31", 1), "2027-01-01");
  assert.equal(somaDias("2026-01-01", -1), "2025-12-31");
  assert.equal(somaDias("2024-02-28", 1), "2024-02-29");
  assert.equal(somaDias("2026-03-15", 0, 12), "2027-03-15");
  assert.equal(somaDias("2026-01-31", 0, 1), "2026-03-03"); // estoura como o Date (comportamento antigo de somaDias)
  assert.equal(somaMesesISO("2026-01-31", 1), "2026-02-28");
  assert.equal(somaMesesISO("2024-01-31", 1), "2024-02-29");
  assert.equal(somaMesesISO("2026-03-31", 1), "2026-04-30");
  assert.equal(somaMesesISO("2026-12-15", 1), "2027-01-15");
  assert.equal(somaMesesISO("2026-01-15", -2), "2025-11-15");
  assert.equal(mesAnterior("2026-01"), "2025-12");
  assert.equal(mesAnterior("2026-03", 3), "2025-12");
  assert.equal(mesAnterior("2026-11", -2), "2027-01");
  assert.deepEqual(listaMeses(4, "2026-02"), ["2026-02", "2026-01", "2025-12", "2025-11"]);
  assert.equal(listaMeses(13).length, 13);
  assert.equal(listaMeses(13)[0], dataLocal(new Date()).slice(0, 7));
});

test("DUP-42: dataLocal usa o dia do navegador e não vira às 22h de Brasília", () => {
  const antes = process.env.TZ;
  process.env.TZ = SP;
  try {
    const d = new Date("2026-12-04T01:00:00Z"); // 22h de 03/12 em Brasília; em UTC já é 04/12
    assert.equal(d.toISOString().slice(0, 10), "2026-12-04"); // a conta antiga errava
    assert.equal(dataLocal(d), "2026-12-03");
    assert.equal(dataLocal(new Date(2026, 0, 5)), "2026-01-05");
    assert.equal(somaDias(dataLocal(d), 1), "2026-12-04");
  } finally {
    if (antes === undefined) delete process.env.TZ; else process.env.TZ = antes;
  }
});

test("DUP-69: fmtDiaISO reordena a data pura sem passar por Date (vazio, com hora, bissexto, 31/12, mês)", () => {
  const antiga = (iso) => (iso ? iso.split("-").reverse().join("/") : "");
  for (const d of ["2026-12-03", "2024-02-29", "2026-12-31", "2027-01-01", "2026-12"]) assert.equal(fmtDiaISO(d), antiga(d));
  assert.equal(fmtDiaISO("2024-02-29"), "29/02/2024");
  assert.equal(fmtDiaISO("2026-12-31"), "31/12/2026");
  assert.equal(fmtDiaISO("2026-12"), "12/2026");
  assert.equal(fmtDiaISO("2026-12-31T23:30:00-03:00"), "31/12/2026"); // a hora é ignorada; o dia não muda com o fuso
  assert.equal(fmtDiaISO("2026-12-31 23:30"), "31/12/2026");
  assert.equal(fmtDiaISO(""), "");
  assert.equal(fmtDiaISO(null), "");
  assert.equal(fmtDiaISO(undefined, "—"), "—");
  assert.equal(dataCurta("2026-12-14"), "14/12");
  assert.equal(dataCurta(""), "sem data");
});

test("DUP-69: haTempo repete os cinco «há N min» que as telas tinham", () => {
  const meiaNoite = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const base = (vazio, depois) => (iso, agora) => {
    if (!iso) return vazio;
    const min = Math.max(0, Math.round((agora.getTime() - new Date(iso).getTime()) / 60000));
    if (min < 1) return "agora";
    if (min < 60) return `há ${min} min`;
    if (min < 1440) return `há ${Math.round(min / 60)} h`;
    return depois(iso, min);
  };
  const dias = (_, min) => `há ${Math.round(min / 1440)} ${Math.round(min / 1440) === 1 ? "dia" : "dias"}`; // UX-72: sem «(s)»
  const legado = {
    aprovacoes: [base("—", dias), { vazio: "—" }],
    webhooks: [base("nunca", dias), { vazio: "nunca" }],
    canais: [base("nunca", dias), { vazio: "nunca" }],
    integracoes: [base("", (iso) => new Date(iso).toLocaleString("pt-BR", { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" })), { depoisDe: "data" }],
    notificacoes: [(iso, agora) => {
      const d = new Date(iso);
      const min = Math.floor((agora.getTime() - d.getTime()) / 60000);
      if (min < 1) return "agora";
      if (min < 60) return `há ${min} min`;
      const n = Math.round((meiaNoite(agora) - meiaNoite(d)) / 86400000);
      const hora = d.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
      if (n === 0) return `há ${Math.floor(min / 60)} h`;
      if (n === 1) return `ontem ${hora}`;
      return `${d.toLocaleDateString("pt-BR", { day: "2-digit", month: "2-digit" })} ${hora}`;
    }, { depoisDe: "ontem", arredonda: "baixo" }],
  };
  const segundos = [-120, 0, 29, 30, 59, 60, 89, 90, 3599, 3600, 5399, 5400, 3 * 3600, 23 * 3600 + 1800, 86399, 86400, 86400 * 1.5, 86400 * 2, 86400 * 9];
  for (const agora of [new Date(2026, 11, 3, 14, 30), new Date(2026, 11, 3, 0, 20), new Date(2027, 0, 1, 23, 59)]) {
    for (const [nome, [antiga, opcoes]] of Object.entries(legado)) {
      for (const s of segundos) {
        const iso = new Date(agora.getTime() - s * 1000).toISOString();
        assert.equal(haTempo(iso, { ...opcoes, agora }), antiga(iso, agora), `${nome}, ${s} s antes de ${agora.toISOString()}`);
      }
      if (nome !== "notificacoes") {
        assert.equal(haTempo(null, { ...opcoes, agora }), antiga(null, agora), `${nome} sem data`);
        assert.equal(haTempo("", { ...opcoes, agora }), antiga("", agora), `${nome} vazio`);
      }
    }
  }
  const agora = new Date(2026, 11, 3, 14, 30);
  assert.equal(haTempo(new Date(2026, 11, 3, 14, 25).toISOString(), { agora }), "há 5 min");
  assert.equal(haTempo(new Date(2026, 11, 1, 14, 30).toISOString(), { agora }), "há 2 dias");
  assert.equal(haTempo(new Date(2026, 11, 2, 14, 30).toISOString(), { agora }), "há 1 dia");
  assert.equal(haTempo(new Date(2026, 11, 2, 17, 5).toISOString(), { agora, depoisDe: "ontem", arredonda: "baixo" }), "ontem 17:05");
  assert.equal(haTempo(new Date(2026, 10, 16, 10, 40).toISOString(), { agora, depoisDe: "ontem" }), "16/11 10:40");
  assert.equal(haTempo(new Date(2026, 10, 16, 10, 40).toISOString(), { agora, depoisDe: "data" }), fmtDataHora(new Date(2026, 10, 16, 10, 40)));
  assert.equal(diasCorridos(new Date(2026, 11, 2, 23, 59), agora), 1);
  assert.equal(diasCorridos(new Date(2026, 11, 3, 0, 0), agora), 0);
});

// DUP-119: as listas de dias da semana e os «nomeMes» que as telas escreviam à mão, copiados como eram. Cada tela agora
// deriva de NOMES_DIA_SEMANA, NOMES_DIA_SEMANA_CURTO, comFeira, ORDEM_ISO e mesAno; o texto visível tem de ser o mesmo, letra a letra.
test("DUP-119: dias da semana derivados dão as mesmas listas que as telas escreviam", () => {
  // Domingo primeiro (índice do getDay).
  const CondicoesPagamento = ["domingo", "segunda", "terça", "quarta", "quinta", "sexta", "sábado"]; // DIA_SEMANA
  const agendaDOW = ["dom", "seg", "ter", "qua", "qui", "sex", "sáb"];
  const agendaDOW_LONGO = ["domingo", "segunda-feira", "terça-feira", "quarta-feira", "quinta-feira", "sexta-feira", "sábado"];
  const GradeDIAS = ["Dom", "Seg", "Ter", "Qua", "Qui", "Sex", "Sáb"];
  const GradeNOMES = ["Domingo", "Segunda", "Terça", "Quarta", "Quinta", "Sexta", "Sábado"];
  const GradeORDEM = [1, 2, 3, 4, 5, 6, 0];
  const painelDSEM = ["dom", "seg", "ter", "qua", "qui", "sex", "sáb"];
  assert.deepEqual(NOMES_DIA_SEMANA, CondicoesPagamento);
  assert.deepEqual(NOMES_DIA_SEMANA_CURTO, agendaDOW);
  assert.deepEqual(NOMES_DIA_SEMANA_CURTO, painelDSEM);
  assert.deepEqual(NOMES_DIA_SEMANA.map(comFeira), agendaDOW_LONGO);
  assert.deepEqual(NOMES_DIA_SEMANA_CURTO.map(capitalizar), GradeDIAS);
  assert.deepEqual(NOMES_DIA_SEMANA.map(capitalizar), GradeNOMES);
  assert.deepEqual(ORDEM_ISO, GradeORDEM);
  // Segunda primeiro (ISO 1–7): o número enviado à API não muda.
  const ResumoDiario = [
    { n: 1, curto: "Seg", nome: "segunda" }, { n: 2, curto: "Ter", nome: "terça" }, { n: 3, curto: "Qua", nome: "quarta" }, { n: 4, curto: "Qui", nome: "quinta" },
    { n: 5, curto: "Sex", nome: "sexta" }, { n: 6, curto: "Sáb", nome: "sábado" }, { n: 7, curto: "Dom", nome: "domingo" },
  ];
  const ContagemCiclica = ["Segunda-feira", "Terça-feira", "Quarta-feira", "Quinta-feira", "Sexta-feira", "Sábado", "Domingo"];
  const AgendarEnvio = [
    { value: "1", label: "Segunda-feira" }, { value: "2", label: "Terça-feira" }, { value: "3", label: "Quarta-feira" }, { value: "4", label: "Quinta-feira" },
    { value: "5", label: "Sexta-feira" }, { value: "6", label: "Sábado" }, { value: "7", label: "Domingo" },
  ];
  assert.deepEqual(ORDEM_ISO.map((d, i) => ({ n: i + 1, curto: capitalizar(NOMES_DIA_SEMANA_CURTO[d]), nome: NOMES_DIA_SEMANA[d] })), ResumoDiario);
  assert.deepEqual(ORDEM_ISO.map((d) => capitalizar(comFeira(NOMES_DIA_SEMANA[d]))), ContagemCiclica);
  assert.deepEqual(ORDEM_ISO.map((d, i) => ({ value: String(i + 1), label: capitalizar(comFeira(NOMES_DIA_SEMANA[d])) })), AgendarEnvio);
  // O índice bate com o getDay e com o nome do Intl (minúsculo, sem «-feira» no curto).
  for (const dia of ["2026-12-06", "2026-12-07", "2026-12-08", "2026-12-09", "2026-12-10", "2026-12-11", "2026-12-12"]) {
    const d = new Date(`${dia}T12:00:00`);
    assert.equal(NOMES_DIA_SEMANA.map(comFeira)[d.getDay()], fmtDiaSemana(d));
  }
});

test("DUP-119: comFeira põe «-feira» de segunda a sexta, com ou sem maiúscula; sábado e domingo ficam", () => {
  assert.equal(comFeira("segunda"), "segunda-feira");
  assert.equal(comFeira("Sexta"), "Sexta-feira");
  assert.equal(comFeira("sábado"), "sábado");
  assert.equal(comFeira("Sábado"), "Sábado");
  assert.equal(comFeira("domingo"), "domingo");
  assert.equal(comFeira("Domingo"), "Domingo");
});

test("DUP-119: mesAno e nomeDoMes dão o mesmo texto dos nomeMes antigos", () => {
  const agenda = (iso) => `${NOMES_MES[Number(iso.slice(5, 7)) - 1]} de ${iso.slice(0, 4)}`; // agenda/comum.ts nomeMes(iso)
  const estoque = (d) => `${NOMES_MES[d.getMonth()]} de ${d.getFullYear()}`; // estoque/comum.tsx nomeMes(d)
  const pacote = (ym) => { const [a, m] = ym.split("-").map(Number); const s = `${NOMES_MES[m - 1]} de ${a}`; return s[0].toUpperCase() + s.slice(1); }; // PacoteContador nomeMes(ym)
  const pacoteLonga = (iso) => { const [a, m, d] = iso.split("-").map(Number); return `${d} de ${NOMES_MES[m - 1]} de ${a}`; }; // PacoteContador dataLonga
  const agendaTitulo = (iso) => agenda(iso).replace(/^./, (c) => c.toUpperCase()); // agenda tituloDaVisao("mes")
  for (const iso of ["2026-01-15", "2026-03-05", "2026-12-31", "2027-02-01", "2026-09-30"]) {
    const [a, m] = iso.split("-").map(Number);
    assert.equal(mesAno(Number(iso.slice(0, 4)), Number(iso.slice(5, 7)) - 1), agenda(iso));
    assert.equal(capitalizar(mesAno(Number(iso.slice(0, 4)), Number(iso.slice(5, 7)) - 1)), agendaTitulo(iso));
    assert.equal(fmtMesAno(new Date(a, m - 1, 15)), estoque(new Date(a, m - 1, 15)));
    assert.equal(fmtMesAno(new Date(a, m - 1, 1)), estoque(new Date(a, m - 1, 1)));
    assert.equal(capitalizar(mesAno(a, m - 1)), pacote(iso.slice(0, 7)));
    assert.equal(`${Number(iso.slice(8))} de ${mesAno(a, m - 1)}`, pacoteLonga(iso));
  }
  assert.equal(mesAno(2026, 2), "março de 2026");
  assert.equal(capitalizar(mesAno(2026, 2)), "Março de 2026");
  for (let i = 0; i < 12; i++) assert.equal(nomeDoMes(i), legado.nomeMes(i));
});

// DUP-75: `deInputDataHora` é o inverso de `paraInputDataHora` e substitui o `dataBahia` de Campanhas (fuso fixo -03:00).
test("deInputDataHora: ida e volta com paraInputDataHora e igual ao antigo -03:00 em 2026", () => {
  const dataBahia = (quando) => new Date(`${quando}:00-03:00`).toISOString();
  for (const valor of ["2026-01-15T08:00", "2026-03-01T00:00", "2026-07-20T23:30", "2026-12-31T21:15"]) {
    const iso = deInputDataHora(valor);
    assert.equal(iso, dataBahia(valor), valor);
    assert.equal(deInputDataHora(valor, BA), dataBahia(valor), `${valor} (Bahia)`);
    assert.equal(paraInputDataHora(iso), valor);
    assert.equal(deInputDataHora(paraInputDataHora(iso)), iso);
  }
});

test("deInputDataHora: horário de verão de Brasília (2018) usa o deslocamento do Intl, não o -03:00 fixo", () => {
  // 15/01/2018 em Brasília era -02:00 (horário de verão); na Bahia, -03:00.
  assert.equal(deInputDataHora("2018-01-15T14:30"), "2018-01-15T16:30:00.000Z");
  assert.equal(deInputDataHora("2018-01-15T14:30", BA), "2018-01-15T17:30:00.000Z");
  for (const tz of [SP, BA, "Asia/Tokyo", "UTC"]) {
    for (const valor of ["2018-01-15T14:30", "2018-02-17T23:30", "2018-11-04T01:00", "2018-07-10T09:05"]) {
      assert.equal(paraInputDataHora(deInputDataHora(valor, tz), tz), valor, `${valor} em ${tz}`);
    }
  }
  // Fim do horário de verão (18/02/2018 00:00 → 17/02 23:00): 23:30 do dia 17 acontece duas vezes; a volta dá o mesmo texto.
  // Início (04/11/2018 00:00 → 01:00): 00:30 não existe; vira um instante válido perto dele.
  assert.ok(!Number.isNaN(Date.parse(deInputDataHora("2018-11-04T00:30"))));
});

// DUP-228: os atalhos de período. Abaixo, o cálculo de cada tela como era (copiado) e os helpers novos, dia a dia (2023-2029,
// com bissexto, virada de mês e de ano); cada tela mantém a sua regra (semana, inclusivo), só o relógio é o de Brasília.
const diaDe = (d) => dataLocal(d);
const todosDias = [];
for (let d = new Date(2023, 0, 1); d.getFullYear() < 2030; d = new Date(d.getFullYear(), d.getMonth(), d.getDate() + 1)) todosDias.push(new Date(d));
const antigo = {
  // Relatorio.tsx
  relSemana: (h) => { const ini = new Date(h.getFullYear(), h.getMonth(), h.getDate() - ((h.getDay() + 6) % 7)); return { de: diaDe(ini), ate: diaDe(new Date(ini.getFullYear(), ini.getMonth(), ini.getDate() + 6)) }; },
  relMes: (h, n) => ({ de: diaDe(new Date(h.getFullYear(), h.getMonth() + n, 1)), ate: diaDe(new Date(h.getFullYear(), h.getMonth() + n + 1, 0)) }),
  relUltimosMeses: (h, n) => ({ de: diaDe(new Date(h.getFullYear(), h.getMonth() - (n - 1), 1)), ate: diaDe(new Date(h.getFullYear(), h.getMonth() + 1, 0)) }),
  // estoque/comum.tsx
  estSemana: (h) => { const ini = new Date(h); ini.setDate(h.getDate() - h.getDay()); const fim = new Date(ini); fim.setDate(ini.getDate() + 6); return { de: diaDe(ini), ate: diaDe(fim) }; },
  estUlt30: (h) => { const ini = new Date(h); ini.setDate(h.getDate() - 30); return { de: diaDe(ini), ate: diaDe(h) }; },
  // Dre.tsx
  dreMes: (h, n) => diaDe(new Date(h.getFullYear(), h.getMonth() + n, 1)).slice(0, 7),
  // painel/periodo.ts
  painel: (id, h) => {
    if (id === "7d") return { de: diaDe(new Date(h.getFullYear(), h.getMonth(), h.getDate() - 6)), ate: diaDe(h) };
    if (id === "30d") return { de: diaDe(new Date(h.getFullYear(), h.getMonth(), h.getDate() - 29)), ate: diaDe(h) };
    if (id === "mes") return { de: diaDe(new Date(h.getFullYear(), h.getMonth(), 1)), ate: diaDe(h) };
    if (id === "ano") return { de: diaDe(new Date(h.getFullYear(), 0, 1)), ate: diaDe(h) };
    return { de: diaDe(h), ate: diaDe(h) };
  },
};

test("DUP-228: cada tela reproduz o intervalo que calculava (2023-2029, dia a dia), em qualquer fuso do computador", () => {
  for (const tz of ["UTC", "America/Sao_Paulo", "Asia/Tokyo"]) {
    comTZ(tz, () => {
      for (const h of todosDias) {
        const hoje = diaDe(h);
        const q = `${hoje} (${tz})`;
        assert.deepEqual(intervaloDaSemana(1, hoje), antigo.relSemana(h), `Relatórios, esta semana ${q}`);
        assert.deepEqual(intervaloDaSemana(0, hoje), antigo.estSemana(h), `Estoque, esta semana ${q}`);
        for (const n of [-1, 0, 1]) assert.deepEqual(intervaloDoMes(n, hoje), antigo.relMes(h, n), `mês ${n} ${q}`);
        for (const n of [6, 12]) assert.deepEqual({ de: intervaloDoMes(-(n - 1), hoje).de, ate: intervaloDoMes(0, hoje).ate }, antigo.relUltimosMeses(h, n), `Curva ABC ${n} meses ${q}`);
        assert.deepEqual(ultimosDias(30, hoje, false), antigo.estUlt30(h), `Estoque, últimos 30 dias ${q}`);
        for (const n of [-2, 0, 1]) assert.equal(intervaloDoMes(n, hoje).de.slice(0, 7), antigo.dreMes(h, n), `DRE mês ${n} ${q}`);
        for (const id of ["hoje", "7d", "30d", "mes", "ano"]) assert.deepEqual(faixa(id, undefined, hoje), antigo.painel(id, h), `Painel ${id} ${q}`);
      }
    });
  }
});

test("DUP-228: a semana começa onde cada tela manda (segunda nos Relatórios, domingo no Estoque)", () => {
  // 2026-12-06 é domingo, 2026-12-07 é segunda, 2026-12-12 é sábado.
  assert.deepEqual(intervaloDaSemana(1, "2026-12-06"), { de: "2026-11-30", ate: "2026-12-06" }); // domingo ainda é a semana que começou na segunda; cruza o mês
  assert.deepEqual(intervaloDaSemana(0, "2026-12-06"), { de: "2026-12-06", ate: "2026-12-12" }); // domingo abre a semana do Estoque
  assert.deepEqual(intervaloDaSemana(1, "2026-12-07"), { de: "2026-12-07", ate: "2026-12-13" });
  assert.deepEqual(intervaloDaSemana(0, "2026-12-07"), { de: "2026-12-06", ate: "2026-12-12" });
  assert.deepEqual(intervaloDaSemana(0, "2026-12-12"), { de: "2026-12-06", ate: "2026-12-12" });
  assert.deepEqual(intervaloDaSemana(1, "2026-12-12"), { de: "2026-12-07", ate: "2026-12-13" });
  assert.deepEqual(intervaloDaSemana(1, "2026-12-31"), { de: "2026-12-28", ate: "2027-01-03" }); // cruza o ano
});

test("DUP-228: intervalo do mês na virada de mês e de ano e no ano bissexto", () => {
  assert.deepEqual(intervaloDoMes(0, "2026-12-31"), { de: "2026-12-01", ate: "2026-12-31" });
  assert.deepEqual(intervaloDoMes(1, "2026-12-31"), { de: "2027-01-01", ate: "2027-01-31" }); // «Próximo mês» em 31/12
  assert.deepEqual(intervaloDoMes(-1, "2027-01-31"), { de: "2026-12-01", ate: "2026-12-31" });
  assert.deepEqual(intervaloDoMes(-1, "2028-03-31"), { de: "2028-02-01", ate: "2028-02-29" }); // bissexto
  assert.deepEqual(intervaloDoMes(-1, "2027-03-31"), { de: "2027-02-01", ate: "2027-02-28" });
  assert.deepEqual(intervaloDoMes(1, "2026-01-31"), { de: "2026-02-01", ate: "2026-02-28" }); // 31/01 + 1 mês não estoura para março
  assert.deepEqual(intervaloDoMes(-14, "2026-12-15"), { de: "2025-10-01", ate: "2025-10-31" });
});

test("DUP-228: «últimos N dias» conta hoje (Painel: 30 dias = 30 datas) ou não (Estoque: 30 dias = 31 datas)", () => {
  assert.deepEqual(ultimosDias(30, "2026-12-03"), { de: "2026-11-04", ate: "2026-12-03" });
  assert.deepEqual(ultimosDias(30, "2026-12-03", false), { de: "2026-11-03", ate: "2026-12-03" });
  assert.deepEqual(ultimosDias(7, "2026-03-02"), { de: "2026-02-24", ate: "2026-03-02" });
  assert.deepEqual(ultimosDias(1, "2026-12-03"), { de: "2026-12-03", ate: "2026-12-03" });
  assert.deepEqual(ultimosDias(30, "2028-03-01", false), { de: "2028-01-31", ate: "2028-03-01" }); // bissexto
});

test("DUP-228: o relógio padrão é o de Brasília: 23h30 de 30/11 em Brasília, com o computador em UTC (já 01/12)", () => {
  comTZ("UTC", () => {
    mock.timers.enable({ apis: ["Date"], now: new Date("2026-12-01T02:30:00Z") });
    try {
      assert.equal(hojeISO(), "2026-11-30");
      assert.deepEqual(intervaloDoMes(), { de: "2026-11-01", ate: "2026-11-30" });
      assert.deepEqual(intervaloDoMes(1), { de: "2026-12-01", ate: "2026-12-31" });
      assert.deepEqual(intervaloDaSemana(1), { de: "2026-11-30", ate: "2026-12-06" });
      assert.deepEqual(intervaloDaSemana(0), { de: "2026-11-29", ate: "2026-12-05" });
      assert.deepEqual(ultimosDias(7), { de: "2026-11-24", ate: "2026-11-30" });
      assert.deepEqual(faixa("mes"), { de: "2026-11-01", ate: "2026-11-30" });
      assert.deepEqual(faixa("30d"), { de: "2026-11-01", ate: "2026-11-30" });
      assert.deepEqual(ultimos30Dias(), { de: "2026-10-31", ate: "2026-11-30" });
    } finally {
      mock.timers.reset();
    }
  });
});
