import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// TEST-126: o intervalo e o título de cada visão da Agenda e a regra de repetição como a tela a lê, monta e descreve
// (`pages/agenda/comum.ts`). O código é o de produção. As datas são dias «AAAA-MM-DD» de Brasília; os valores esperados foram
// contados no calendário à mão (15/12/2026 é terça; 01/01/2027 é sexta; 29/02/2028 é terça). O texto da regra é o do servidor
// (`api/internal/agenda/recorrencia.go`, `ParseRegra` e `Regra.String`).

process.env.TZ = "America/Sao_Paulo";

const { intervaloDaVisao, tituloDaVisao, passo, diasDaLista, diaDaMensal, lerRegra, montaRegra, descreveRegra, SEM_REPETICAO } = await carregar("pages/agenda/comum.ts");

const de = (parte) => ({ ...SEM_REPETICAO, dias: [], ...parte });

test("intervalo: dia, semana de domingo a sábado e lista de 31 dias, virando mês e ano", () => {
  assert.deepEqual(intervaloDaVisao("dia", "2026-12-31"), { de: "2026-12-31", ate: "2026-12-31" });
  // quinta 31/12 → domingo 27/12 a sábado 02/01
  assert.deepEqual(intervaloDaVisao("semana", "2026-12-31"), { de: "2026-12-27", ate: "2027-01-02" });
  // o próprio domingo abre a semana e o sábado a fecha
  assert.deepEqual(intervaloDaVisao("semana", "2026-03-01"), { de: "2026-03-01", ate: "2026-03-07" });
  assert.deepEqual(intervaloDaVisao("semana", "2026-03-07"), { de: "2026-03-01", ate: "2026-03-07" });
  // semana com 29 de fevereiro
  assert.deepEqual(intervaloDaVisao("semana", "2028-03-01"), { de: "2028-02-27", ate: "2028-03-04" });
  assert.deepEqual(intervaloDaVisao("lista", "2026-12-15"), { de: "2026-12-15", ate: "2027-01-14" });
  assert.deepEqual(intervaloDaVisao("lista", "2028-02-01"), { de: "2028-02-01", ate: "2028-03-02" });
});

test("intervalo do mês: a grade de 42 dias começa no domingo anterior ao dia 1", () => {
  // 01/02/2026 cai no domingo: a grade começa no próprio dia 1
  assert.deepEqual(intervaloDaVisao("mes", "2026-02-15"), { de: "2026-02-01", ate: "2026-03-14" });
  // 01/01/2027 cai na sexta: a grade começa em dezembro do ano anterior
  assert.deepEqual(intervaloDaVisao("mes", "2027-01-10"), { de: "2026-12-27", ate: "2027-02-06" });
  // fevereiro bissexto: 01/02/2028 é terça
  assert.deepEqual(intervaloDaVisao("mes", "2028-02-29"), { de: "2028-01-30", ate: "2028-03-11" });
  // o último dia do mês não pula para o mês seguinte
  assert.deepEqual(intervaloDaVisao("mes", "2026-01-31"), { de: "2025-12-28", ate: "2026-02-07" });
});

test("título: dia, mês, semana no mesmo mês, cruzando mês e ano, e lista", () => {
  assert.equal(tituloDaVisao("dia", "2026-12-15"), "terça-feira, 15 de dezembro");
  assert.equal(tituloDaVisao("dia", "2027-01-02"), "sábado, 2 de janeiro");
  assert.equal(tituloDaVisao("mes", "2026-12-31"), "Dezembro de 2026");
  assert.equal(tituloDaVisao("semana", "2026-12-15"), "13 a 19 de dezembro");
  assert.equal(tituloDaVisao("semana", "2026-12-01"), "29 de nov a 5 de dez");
  assert.equal(tituloDaVisao("semana", "2026-12-31"), "27 de dez a 2 de jan");
  assert.equal(tituloDaVisao("semana", "2028-02-29"), "27 de fev a 4 de mar");
  assert.equal(tituloDaVisao("lista", "2026-12-15"), "15/12 a 14/01");
});

test("setas: dia, semana, mês (sempre no dia 1) e lista", () => {
  assert.equal(passo("dia", "2026-12-31", 1), "2027-01-01");
  assert.equal(passo("dia", "2028-03-01", -1), "2028-02-29");
  assert.equal(passo("semana", "2026-12-31", 1), "2027-01-07");
  assert.equal(passo("mes", "2026-01-31", 1), "2026-02-01");
  assert.equal(passo("mes", "2027-01-31", -1), "2026-12-01");
  assert.equal(passo("lista", "2026-12-15", -1), "2026-11-14");
});

test("lista: a seta anda o mesmo tanto que a tela mostra, também depois de «Ver mais»", () => {
  // a página seguinte começa no dia depois do fim da atual, e a anterior acaba na véspera
  assert.equal(passo("lista", "2026-12-15", 1), "2027-01-15");
  assert.equal(intervaloDaVisao("lista", passo("lista", "2026-12-15", -1)).ate, "2026-12-14");
  assert.equal(diasDaLista(), 31);
  assert.equal(diasDaLista(2), 91);
  // um «Ver mais» mostra 61 dias (15/12 a 13/02)
  assert.equal(passo("lista", "2026-12-15", 1, 1), "2027-02-14");
});

test("diária: montar e ler de volta, com intervalo e número de vezes", () => {
  assert.equal(montaRegra(de({ freq: "DAILY" }), "2026-12-15"), "FREQ=DAILY");
  assert.deepEqual(lerRegra("FREQ=DAILY"), de({ freq: "DAILY" }));
  const r = de({ freq: "DAILY", intervalo: 3, fim: "vezes", vezes: 5 });
  assert.equal(montaRegra(r, "2026-12-15"), "FREQ=DAILY;INTERVAL=3;COUNT=5");
  assert.deepEqual(lerRegra("FREQ=DAILY;INTERVAL=3;COUNT=5"), r);
});

test("semanal: os dias saem na ordem da tela e voltam iguais, em qualquer ordem que venham", () => {
  assert.equal(montaRegra(de({ freq: "WEEKLY", dias: ["WE", "MO"] }), "2026-12-15"), "FREQ=WEEKLY;BYDAY=MO,WE");
  assert.deepEqual(lerRegra("FREQ=WEEKLY;BYDAY=MO,WE"), de({ freq: "WEEKLY", dias: ["MO", "WE"] }));
  // domingo primeiro na tela; o servidor regrava como «MO,SA,SU», que a tela lê com os mesmos três dias
  assert.equal(montaRegra(de({ freq: "WEEKLY", dias: ["SA", "SU", "MO"] }), "2026-12-15"), "FREQ=WEEKLY;BYDAY=SU,MO,SA");
  assert.deepEqual(lerRegra("FREQ=WEEKLY;BYDAY=MO,SA,SU").dias, ["MO", "SA", "SU"]);
  // sem dia marcado, o servidor usa o do início
  assert.equal(montaRegra(de({ freq: "WEEKLY" }), "2026-12-15"), "FREQ=WEEKLY");
  assert.deepEqual(lerRegra("FREQ=WEEKLY"), de({ freq: "WEEKLY" }));
});

test("mensal: no dia do início, no último dia e no último dia útil", () => {
  assert.equal(montaRegra(de({ freq: "MONTHLY" }), "2026-12-05"), "FREQ=MONTHLY;BYMONTHDAY=5");
  assert.equal(montaRegra(de({ freq: "MONTHLY" }), "2027-01-31"), "FREQ=MONTHLY;BYMONTHDAY=31");
  assert.deepEqual(lerRegra("FREQ=MONTHLY;BYMONTHDAY=5"), de({ freq: "MONTHLY" }));

  assert.equal(montaRegra(de({ freq: "MONTHLY", mensal: "ultimo" }), "2026-12-15"), "FREQ=MONTHLY;BYMONTHDAY=-1");
  assert.deepEqual(lerRegra("FREQ=MONTHLY;BYMONTHDAY=-1"), de({ freq: "MONTHLY", mensal: "ultimo" }));

  const util = "FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1";
  assert.equal(montaRegra(de({ freq: "MONTHLY", mensal: "util" }), "2026-12-15"), util);
  // os cinco dias fazem parte da forma «último dia útil», não são dias marcados
  assert.deepEqual(lerRegra(util), de({ freq: "MONTHLY", mensal: "util" }));
});

test("anual: com intervalo e data final", () => {
  const r = de({ freq: "YEARLY", intervalo: 2, fim: "ate", ate: "2030-12-31" });
  assert.equal(montaRegra(r, "2026-12-15"), "FREQ=YEARLY;INTERVAL=2;UNTIL=20301231");
  assert.deepEqual(lerRegra("FREQ=YEARLY;INTERVAL=2;UNTIL=20301231"), r);
});

test("bordas: sem frequência, número de vezes fora de 1 a 999, data final vazia e texto vazio", () => {
  assert.equal(montaRegra(de({ intervalo: 3 }), "2026-12-15"), "");
  assert.equal(montaRegra(de({ freq: "DAILY", fim: "vezes", vezes: 0 }), "2026-12-15"), "FREQ=DAILY;COUNT=1");
  assert.equal(montaRegra(de({ freq: "DAILY", fim: "vezes", vezes: 1500 }), "2026-12-15"), "FREQ=DAILY;COUNT=999");
  assert.equal(montaRegra(de({ freq: "DAILY", fim: "ate" }), "2026-12-15"), "FREQ=DAILY");
  assert.deepEqual(lerRegra(""), SEM_REPETICAO);
});

test("descrição de cada forma da regra", () => {
  const casos = [
    ["", ""],
    ["FREQ=DAILY", "Todo dia"],
    ["FREQ=DAILY;INTERVAL=3", "A cada 3 dias"],
    ["FREQ=WEEKLY;BYDAY=MO,WE", "Toda semana: seg, qua"],
    ["FREQ=WEEKLY;BYDAY=MO,SU", "Toda semana: dom, seg"],
    ["FREQ=WEEKLY;INTERVAL=2;BYDAY=TU;COUNT=5", "A cada 2 semanas: ter, 5 vezes"],
    ["FREQ=MONTHLY;BYMONTHDAY=15", "Todo mês"],
    ["FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=-1", "A cada 2 meses, no último dia"],
    ["FREQ=MONTHLY;BYDAY=MO,TU,WE,TH,FR;BYSETPOS=-1", "Todo mês, no último dia útil"],
    ["FREQ=YEARLY;UNTIL=20281231", "Todo ano, até 31/12/2028"],
  ];
  for (const [regra, texto] of casos) assert.equal(descreveRegra(regra), texto, regra);
});

test("repetição de uma vez só sai no singular", () => {
  // o servidor grava COUNT=1 (inclusive na série dividida, `Regra.Dividir`)
  assert.equal(descreveRegra("FREQ=DAILY;COUNT=1"), "Todo dia, 1 vez");
});

// O servidor aceita e grava regras que a tela não sabe montar. A tela só manda `repetir` quando a pessoa mexe na repetição
// (`repMudou`, `Formulario.tsx`); aí a regra é remontada com o dia da ocorrência aberta.

test("anual: BYMONTH e BYMONTHDAY gravados continuam ao remontar", () => {
  // forma que o próprio servidor grava ao dividir uma série de 29/02 (`recorrencia.go`, `Dividir`; `recorrencia_test.go`)
  const gravada = "FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29";
  assert.equal(montaRegra(lerRegra(gravada), "2029-02-28"), gravada);
  assert.equal(montaRegra(lerRegra(gravada), "2028-02-29"), gravada);
  assert.equal(montaRegra(lerRegra("FREQ=YEARLY;BYMONTH=3;BYMONTHDAY=5"), "2027-03-05"), "FREQ=YEARLY;BYMONTH=3;BYMONTHDAY=5");
  // cada um sozinho também (o servidor aceita)
  assert.equal(montaRegra(lerRegra("FREQ=YEARLY;BYMONTH=3"), "2027-03-05"), "FREQ=YEARLY;BYMONTH=3");
  assert.equal(montaRegra(lerRegra("FREQ=YEARLY;BYMONTHDAY=31"), "2027-02-28"), "FREQ=YEARLY;BYMONTHDAY=31");
  // mudada a data, a regra passa a seguir a data nova
  assert.equal(montaRegra(lerRegra(gravada), "2029-02-20"), "FREQ=YEARLY");
  assert.equal(montaRegra(lerRegra(gravada), "2029-03-29"), "FREQ=YEARLY");
});

test("mensal no dia 29 a 31: remontar num mês curto mantém o dia gravado", () => {
  // a ocorrência de fevereiro de «todo dia 31» é 28/02 (decisão de `recorrencia.go`: cai no último dia)
  const gravada = "FREQ=MONTHLY;BYMONTHDAY=31";
  assert.equal(montaRegra(lerRegra(gravada), "2027-02-28"), gravada);
  assert.equal(montaRegra(lerRegra(gravada), "2027-04-30"), gravada);
  assert.equal(montaRegra(lerRegra("FREQ=MONTHLY;BYMONTHDAY=29"), "2027-02-28"), "FREQ=MONTHLY;BYMONTHDAY=29");
  // o rótulo «No dia N» do formulário usa o mesmo dia
  assert.equal(diaDaMensal(lerRegra(gravada), "2027-02-28"), 31);
  assert.equal(diaDaMensal(lerRegra(gravada), "2027-02-27"), 27);
  // mudada a data, vale o dia novo
  assert.equal(montaRegra(lerRegra(gravada), "2027-02-27"), "FREQ=MONTHLY;BYMONTHDAY=27");
  assert.equal(montaRegra(lerRegra(gravada), "2027-03-30"), "FREQ=MONTHLY;BYMONTHDAY=30");
});

// UX-74

test("título da lista: o período é o que a lista mostra, também depois de «Ver mais»", () => {
  assert.equal(tituloDaVisao("lista", "2026-12-15", 1), "15/12 a 13/02");
  assert.equal(tituloDaVisao("lista", "2026-12-15", 2), "15/12 a 15/03");
  assert.deepEqual(intervaloDaVisao("lista", "2026-12-15", 2), { de: "2026-12-15", ate: "2027-03-15" });
  // «Ver mais» só existe na lista
  assert.equal(tituloDaVisao("semana", "2026-12-15", 1), "13 a 19 de dezembro");
});

test("mensal que a API devolve com o dia: mexida num mês curto, a tela mantém o 31", () => {
  // o servidor devolve o dia mesmo para a série criada como «FREQ=MONTHLY» (`recorrencia.go`, `semEncolher`)
  const r = { ...lerRegra("FREQ=MONTHLY;BYMONTHDAY=31"), intervalo: 2 };
  assert.equal(montaRegra(r, "2027-02-28"), "FREQ=MONTHLY;INTERVAL=2;BYMONTHDAY=31");
});

test("número de vezes: a tela manda o total lido, e o servidor o troca pelo que sobra em «Este e os próximos»", () => {
  const r = { ...lerRegra("FREQ=DAILY;COUNT=10"), intervalo: 2 };
  assert.equal(montaRegra(r, "2027-03-04"), "FREQ=DAILY;INTERVAL=2;COUNT=10");
});

test("anual de 29/02 que a API devolve com o mês e o dia: mexida numa ocorrência de 28/02, segue no dia 29", () => {
  const r = { ...lerRegra("FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29"), intervalo: 4 };
  assert.equal(montaRegra(r, "2029-02-28"), "FREQ=YEARLY;INTERVAL=4;BYMONTH=2;BYMONTHDAY=29");
});
