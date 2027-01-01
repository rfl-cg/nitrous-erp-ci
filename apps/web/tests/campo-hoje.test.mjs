import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// AG-11: as contas do «Hoje» do Modo vendedor (`pages/campo/hoje-regras.ts`): o que entra em retornos e tarefas, o que sai porque o vendedor
// já concluiu sem sinal, a ordem (mais atrasado primeiro) e os números do alto da tela. É o código de produção, sem mudança.

const { abertosDaAgenda, oportunidadesDevidas, retornosDoDia, resumirDia, conclusoesDaFila, caminhoConclusao, textoPrazo, diasEntre, paradaFeita, rascunhosAbertos, fechoDaFila } = await carregar("pages/campo/hoje-regras.ts");
const { resumoFila } = await carregar("pages/campo/fila-campo-regras.ts");
const { cargaAberta } = await carregar("lib/offline/entregas-regras.ts");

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

test("CEL-03: fechamento do dia conta só rascunhos abertos e preserva filas e chaves do aparelho", () => {
  const abertos = rascunhosAbertos([
    { id: "1", estado: "rascunho" },
    { id: "2", estado: "pronto" },
    { id: "3", estado: "precisa_revisao" },
    { id: "4", estado: "na_fila" },
    { id: "5", estado: "enviando" },
    { id: "6", estado: "enviado" },
  ]);
  assert.deepEqual(abertos.map((r) => r.id), ["1", "2", "3"]);

  // filas tocadas pelo «Hoje» e pelo Início do celular: pedido, visita, agenda e entrega
  const fila = [
    { tipo: "pedido", estado: "pendente", caminho: "/orcamentos", corpo: {} },
    { tipo: "visita", estado: "pendente", caminho: "/campo/visitas", corpo: {} },
    { tipo: "agenda", estado: "pendente", caminho: caminhoConclusao("a1"), corpo: {} },
    { tipo: "entrega", estado: "pendente", caminho: "/entregas/1/entregar", corpo: {} },
  ];
  assert.deepEqual(resumoFila(fila), { pedidos: 1, clientes: 0, visitas: 1, decisoes: 0, contagens: 0, total: 4 });
  assert.deepEqual(conclusoesDaFila(fila), [{ id: "a1", ocorrencia: undefined }]);
  assert.equal(cargaAberta({ status: "em_rota" }), true);
  assert.equal(cargaAberta({ status: "concluida" }), false);

  // chaves de armazenamento local preservadas (itens pendentes de um app já instalado sobrevivem)
  const hojeLocal = readFileSync(new URL("../src/pages/campo/hoje-local.ts", import.meta.url), "utf8");
  const metaFalta = readFileSync(new URL("../src/pages/campo/meta-falta.tsx", import.meta.url), "utf8");
  const entregas = readFileSync(new URL("../src/lib/offline/entregas.ts", import.meta.url), "utf8");
  const guardados = readFileSync(new URL("../src/pages/campo/guardados.ts", import.meta.url), "utf8");
  assert.match(hojeLocal, /"agenda-hoje"/);
  assert.match(hojeLocal, /"oport-hoje"/);
  assert.match(metaFalta, /"metas-campo"/);
  assert.match(entregas, /"entregas-cargas"/);
  assert.match(guardados, /`rasc:\$\{d\.user_id\}:\$\{d\.loja_id\}:`/);
});

test("fechoDaFila: o check-out conta como visita, o recusado não aguarda conexão e o resto aparece", () => {
  const item = (tipo, corpo = {}, estado = "pendente") => ({ tipo, corpo, estado, caminho: tipo === "agenda" ? caminhoConclusao("x") : "/x" });
  const fila = [
    item("pedido"),
    item("visita", { id: "v1" }),
    item("checkout", { visita_id: "v1" }), // a mesma visita: uma só
    item("checkout", { visita_id: "v2" }), // o check-in já subiu; falta o check-out
    item("agenda"),
    item("cliente"),
    item("execucao"),
    item("visita", { id: "v3" }, "revisao"),
    item("pedido", {}, "revisao"),
  ];
  assert.deepEqual(fechoDaFila(fila), { pedidos: 1, visitas: 2, conclusoes: 1, outros: 2, recusados: 2 });
  assert.deepEqual(fechoDaFila([]), { pedidos: 0, visitas: 0, conclusoes: 0, outros: 0, recusados: 0 });
});
