import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// AG-11: as contas do «Hoje» do Modo vendedor (`pages/campo/hoje-regras.ts`): o que entra em retornos e tarefas, o que sai porque o vendedor
// já concluiu sem sinal, a ordem (mais atrasado primeiro) e os números do alto da tela. É o código de produção, sem mudança.

const { abertosDaAgenda, oportunidadesDevidas, retornosDoDia, resumirDia, conclusoesDaFila, caminhoConclusao, textoPrazo, diasEntre, paradaFeita } = await carregar("pages/campo/hoje-regras.ts");

const HOJE = "2026-12-10";
const ag = (id, tipo, dia, extra = {}) => ({ id, camada: "meus", tipo, titulo: `T ${id}`, dia, inicio: `${dia}T12:00:00Z`, concluido: false, ocorrencia: "", ...extra });
const op = (id, proxima, extra = {}) => ({ id, titulo: `Op ${id}`, etapa_tipo: "aberta", proxima_acao_em: proxima, ...extra });

test("diasEntre e textoPrazo: hoje, ontem e há N dias (nunca negativo)", () => {
  assert.equal(diasEntre("2026-12-10", "2026-12-07"), 3);
  assert.equal(diasEntre("2026-12-01", "2026-11-30"), 1);
  assert.equal(textoPrazo("2026-12-10", HOJE), "hoje");
  assert.equal(textoPrazo("2026-12-09", HOJE), "venceu ontem");
  assert.equal(textoPrazo("2026-12-07", HOJE), "venceu há 3 dias");
  assert.equal(textoPrazo("2026-12-11", HOJE), "hoje");
});

test("abertosDaAgenda: só do tipo pedido, próprios, em aberto e até hoje; mais atrasado primeiro", () => {
  const itens = [
    ag("a", "tarefa", "2026-12-10"),
    ag("b", "tarefa", "2026-12-08"),
    ag("c", "retorno", "2026-12-09"),
    ag("d", "tarefa", "2026-12-11"), // amanhã: não é de hoje
    ag("e", "tarefa", "2026-12-10", { concluido: true }),
    ag("f", "tarefa", "2026-12-10", { camada: "vendas" }),
    ag("g", "compromisso", "2026-12-10"),
  ];
  assert.deepEqual(abertosDaAgenda(itens, "tarefa", HOJE, []).map((i) => i.item.id), ["b", "a"]);
  assert.deepEqual(abertosDaAgenda(itens, "retorno", HOJE, []).map((i) => i.item.id), ["c"]);
  assert.deepEqual(abertosDaAgenda(itens, "tarefa", HOJE, []).map((i) => i.atraso), [2, 0]);
});

test("abertosDaAgenda: o que o vendedor concluiu sem sinal some, por id e, na série, por ocorrência", () => {
  const itens = [ag("a", "tarefa", HOJE), ag("s", "tarefa", HOJE, { ocorrencia: HOJE }), ag("s", "tarefa", "2026-12-09", { ocorrencia: "2026-12-09" })];
  const r = abertosDaAgenda(itens, "tarefa", HOJE, [{ id: "a" }, { id: "s", ocorrencia: HOJE }]);
  assert.deepEqual(r.map((i) => i.chave), ["s|2026-12-09"]);
});

test("oportunidadesDevidas: só aberta com a próxima ação hoje ou vencida", () => {
  const ops = [op("1", "2026-12-10"), op("2", "2026-12-01"), op("3", "2026-12-11"), op("4", null), op("5", "2026-12-05", { etapa_tipo: "ganha" })];
  const r = oportunidadesDevidas(ops, HOJE);
  assert.deepEqual(r.map((i) => i.oport.id), ["2", "1"]);
  assert.deepEqual(r.map((i) => i.atraso), [9, 0]);
});

test("retornosDoDia junta Agenda e oportunidades do mais atrasado ao mais recente (Agenda primeiro no mesmo dia)", () => {
  const a = abertosDaAgenda([ag("r", "retorno", "2026-12-10")], "retorno", HOJE, []);
  const o = oportunidadesDevidas([op("1", "2026-12-10"), op("2", "2026-12-04")], HOJE);
  assert.deepEqual(retornosDoDia(a, o).map((i) => i.chave), ["op:2", "r|", "op:1"]);
});

test("conclusoesDaFila: lê o id do caminho, a ocorrência do corpo e ignora o que o servidor recusou", () => {
  const fila = [
    { tipo: "agenda", estado: "pendente", caminho: caminhoConclusao("x1"), corpo: {} },
    { tipo: "agenda", estado: "pendente", caminho: caminhoConclusao("x2"), corpo: { ocorrencia: "2026-12-10" } },
    { tipo: "agenda", estado: "revisao", caminho: caminhoConclusao("x3"), corpo: {} },
    { tipo: "visita", estado: "pendente", caminho: "/campo/visitas", corpo: {} },
  ];
  assert.deepEqual(conclusoesDaFila(fila), [{ id: "x1", ocorrencia: undefined }, { id: "x2", ocorrencia: "2026-12-10" }]);
});

test("resumirDia: visitas feitas, próxima parada, retornos, tarefas e atrasados", () => {
  const paradas = [
    { nome: "A", visita_id: "v1", em_andamento: false },
    { nome: "B", visita_id: "v2", em_andamento: true },
    { nome: "C", visita_id: "", em_andamento: false },
  ];
  assert.equal(paradaFeita(paradas[0]), true);
  assert.equal(paradaFeita(paradas[1]), false);
  const retornos = oportunidadesDevidas([op("1", "2026-12-09")], HOJE);
  const tarefas = abertosDaAgenda([ag("a", "tarefa", HOJE)], "tarefa", HOJE, []);
  assert.deepEqual(resumirDia(paradas, retornos, tarefas), { visitasFeitas: 1, visitasTotal: 3, proxima: "B", retornos: 1, tarefas: 1, atrasados: 1 });
  assert.deepEqual(resumirDia([], [], []), { visitasFeitas: 0, visitasTotal: 0, proxima: null, retornos: 0, tarefas: 0, atrasados: 0 });
});
