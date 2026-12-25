import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// VU-15 (quanto falta para a meta, por dia útil) e VU-30 (a visita que espera o pedido aparece como «Pedido» quando o aparelho o tem).
const { faltaDaMeta } = await carregar("pages/campo/meta-regras.ts");
const { pedidosDoAparelho, sobrepor } = await carregar("pages/campo/rota-calculo.ts");
const { confirmado, paraCorrigir } = await carregar("pages/campo/guardados-regras.ts");

const ranking = (realizado, meta, dias_uteis, mes = "2026-12") => ({
  mes,
  dias_mes: 31,
  esperado_pct: 77,
  dias_uteis,
  ranking: [{ voce: true, detalhe: { metas: [{ tipo: "valor", meta, realizado, pct: 57, situacao: "abaixo" }] } }],
});

test("faltam e por dia útil: só os dias de hoje em diante, nunca negativo nem infinito", () => {
  const dias = ["2026-12-23", "2026-12-24", "2026-12-28", "2026-12-29", "2026-12-30", "2026-12-31"];
  const f = faltaDaMeta(ranking("10195.44", "18000.00", dias), "2026-12-24");
  assert.equal(f.falta, 7804.56);
  assert.equal(f.porDia, 1560.91);
  assert.equal(f.ate, "2026-12-31");
  assert.equal(faltaDaMeta(ranking("10195.44", "18000.00", []), "2026-12-24").porDia, null); // sem dia útil pela frente
  const batida = faltaDaMeta(ranking("19000.00", "18000.00", dias), "2026-12-24");
  assert.equal(batida.falta, 0);
  assert.equal(batida.porDia, null);
});

test("sem meta de vendas, sem você no ranking ou com o mês guardado passado: nada", () => {
  assert.equal(faltaDaMeta(undefined, "2026-12-24"), null);
  assert.equal(faltaDaMeta(ranking("10", null, []), "2026-12-24"), null);
  assert.equal(faltaDaMeta({ ...ranking("10", "100", []), ranking: [] }, "2026-12-24"), null);
  assert.equal(faltaDaMeta(ranking("10", "100", []), "2027-01-02"), null);
});

const parada = (extra) => ({ id: "p1", cliente_id: "c1", nome: "Mercearia", visita_id: "v1", em_andamento: true, aguarda_pedido: true, resultado: "em_andamento", checkin_em: "2026-12-24T13:00:00Z", ...extra });
const dia = (p) => [{ data: "2026-12-24", paradas: [p], visitas: [] }];
const pedido = { cliente_id: "c1", dia: "2026-12-24", em: "2026-12-24T13:10:00Z", naFila: true };

test("a visita que espera o pedido só vira «pedido» quando ele existe", () => {
  assert.equal(sobrepor(dia(parada()), [], [], [])[0].paradas[0].em_andamento, true);
  const com = sobrepor(dia(parada()), [], [], [pedido])[0].paradas[0];
  assert.equal(com.resultado, "pedido");
  assert.equal(com.em_andamento, false);
  assert.equal(com.naFila, true);
  // pedido de outro cliente, de outro dia ou de antes do check-in não conta; «Só iniciar» (sem a marca) espera o check-out
  for (const outro of [{ cliente_id: "c2" }, { dia: "2026-12-23" }, { em: "2026-12-24T08:00:00Z" }]) assert.equal(sobrepor(dia(parada()), [], [], [{ ...pedido, ...outro }])[0].paradas[0].em_andamento, true);
  assert.equal(sobrepor(dia(parada({ aguarda_pedido: false })), [], [], [pedido])[0].paradas[0].em_andamento, true);
});

test("sem sinal: vale o pedido na fila, subindo ou enviado, no dia em que o vendedor confirmou", () => {
  const r = (extra) => ({ estado: "na_fila", cliente: { id: "c1" }, mexido_em: "2026-12-24T13:05:00Z", confirmado_em: "2026-12-24T13:10:00Z", ...extra });
  assert.deepEqual(pedidosDoAparelho([r()]), [{ cliente_id: "c1", dia: "2026-12-24", em: "2026-12-24T13:10:00Z", naFila: true }]);
  // subiu só no dia seguinte (a data do pedido é a do envio): o dia continua o da confirmação, em Brasília
  const [subiu] = pedidosDoAparelho([r({ estado: "enviado", data_envio: "2026-12-25", enviado_em: "2026-12-25T11:00:00Z", confirmado_em: "2026-12-25T01:00:00Z" })]);
  assert.deepEqual([subiu.dia, subiu.naFila], ["2026-12-24", false]);
  // recusado, tirado da fila, em andamento ou sem cliente: a visita volta a esperar
  for (const estado of ["precisa_revisao", "pronto", "rascunho"]) assert.deepEqual(pedidosDoAparelho([r({ estado })]), []);
  assert.deepEqual(pedidosDoAparelho([r({ cliente: undefined }), r({ confirmado_em: undefined })]), []);
  assert.equal(sobrepor(dia(parada()), [], [], pedidosDoAparelho([r()]))[0].paradas[0].resultado, "pedido");
});

test("a primeira confirmação fica: corrigir e reenviar não muda o dia", () => {
  const um = confirmado({ id: "r" }, "2026-12-24T13:10:00Z");
  assert.equal(um.confirmado_em, "2026-12-24T13:10:00Z");
  assert.equal(confirmado(um, "2026-12-26T10:00:00Z"), um);
});

test("tirar da fila e corrigir esquece a confirmação; o que o sistema recusou a mantém", () => {
  const r = (estado) => ({ id: "r", estado, confirmado_em: "2026-12-24T13:10:00Z" });
  assert.equal(paraCorrigir(r("na_fila")).confirmado_em, undefined);
  // reenviado dias depois, conta na visita do novo envio
  assert.equal(confirmado(paraCorrigir(r("na_fila")), "2026-12-28T10:00:00Z").confirmado_em, "2026-12-28T10:00:00Z");
  assert.equal(paraCorrigir(r("precisa_revisao")).confirmado_em, "2026-12-24T13:10:00Z");
});
