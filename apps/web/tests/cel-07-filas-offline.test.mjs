import assert from "node:assert/strict";
import test, { after } from "node:test";
import { carregar, instalarIndexedDB } from "./offline-ambiente.mjs";

// CEL-07: compatibilidade offline com aparelhos já instalados.
// Prova que pendências gravadas antes da atualização sobrevivem em cada uma das três filas tocadas:
//  1. entregas (`meta("entregas-cargas")` + `filaCampo` com `tipo: "entrega"`);
//  2. visitas (`comCache("rota-campo")` + `filaCampo` com `tipo: "visita"` e `"checkout"`);
//  3. tarefas de execução no PDV (`meta("exec:<cliente>:<campanha>")` + `filaCampo` com `tipo: "execucao"` e `"execucao-foto"`).

const idb = instalarIndexedDB();
after(() => idb.desinstalar());

const { meta } = await carregar("lib/offline/armazem.ts");
const { filaCampo } = await carregar("lib/offline/fila.ts");
const { cargasLocais, entregasEmRevisao, registrar, TIPO_ENTREGA } = await carregar("lib/offline/entregas.ts");
const { sobrepor } = await carregar("pages/campo/rota-calculo.ts");
const { lerRascunho, enfileirarExecucao, novoRascunho, novaFoto } = await carregar("pages/campo/exec-local.ts");

const escopo = { user_id: "u-cel07", loja_id: "l-cel07" };

test("fila de entregas: carga local e pendência pré-existentes sobrevivem na mesma chave e fila", async () => {
  const cargaId = "11111111-1111-4111-8111-111111111111";
  const paradaId = "22222222-2222-4222-8222-222222222222";
  const cargaAntiga = {
    id: cargaId,
    numero: 7,
    status: "em_rota",
    entregues: 0,
    nao_entregues: 0,
    a_receber: "120.00",
    recebido: "0.00",
    paradas: [
      {
        id: paradaId,
        ordem: 1,
        pedido_id: "p1",
        numero_venda: 101,
        cliente_nome: "Mercadinho São Jorge",
        endereco: "Rua Nova, 120",
        status: "pendente",
        a_receber: "120.00",
        valor_recebido: "0.00",
        total_venda: "120.00",
        recebeu_nome: "",
        motivo: "",
        itens: [{ id: "it1", nome: "Arroz 5 kg", quantidade: "2", separado: "2", unidade: "un" }],
      },
    ],
  };

  // Grava direto nas chaves usadas pelo app instalado antes do CEL-07
  await meta("entregas-cargas", escopo).gravar([cargaAntiga]);
  await filaCampo(escopo).enfileirar({
    tipo: TIPO_ENTREGA,
    metodo: "POST",
    caminho: `/entregas/${cargaId}/paradas/${paradaId}/chegou`,
    corpo: { em: "2026-12-28T09:00:00Z" },
    idempotency_key: "chave-antiga-chegou",
  });

  // Leitura após a atualização encontra a carga e a pendência
  const lidas = await cargasLocais(escopo);
  assert.equal(lidas.length, 1);
  assert.equal(lidas[0].id, cargaId);

  // Nova ação de entrega da visão celular acrescenta na mesma fila sem perder a anterior
  const atualizada = await registrar(escopo, cargaId, {
    tipo: "entregar",
    parada: paradaId,
    recebeu_nome: "Marta",
    forma: "pix",
    valor: "120,00",
    ponto: { em: "2026-12-28T09:10:00Z" },
  });
  assert.equal(atualizada?.status, "concluida");

  const itensFila = (await filaCampo(escopo).listar()).filter((i) => i.tipo === TIPO_ENTREGA);
  assert.equal(itensFila.length, 2);
  assert.equal(itensFila[0].idempotency_key, "chave-antiga-chegou");
  assert.equal(itensFila[1].caminho, `/entregas/${cargaId}/paradas/${paradaId}/entregar`);
  assert.equal((await entregasEmRevisao(escopo)).length, 0);
});

test("fila de visitas: check-in e check-out pendentes pré-existentes sobrevivem e sobrepõem a rota local", async () => {
  const escopoVis = { user_id: "u-cel07-vis", loja_id: "l-cel07" };
  const visitaId = "33333333-3333-4333-8333-333333333333";

  // Simula check-in + check-out enfileirados antes da atualização (mesmas chaves e tipos)
  await filaCampo(escopoVis).enfileirar({
    tipo: "visita",
    metodo: "POST",
    caminho: "/campo/visitas",
    corpo: {
      id: visitaId,
      cliente_id: "cli-1",
      cliente_nome: "Padaria Pão da Vila",
      checkin_em: "2026-12-28T13:00:00Z",
      resultado: "em_andamento",
      avaliacao: { status: "normal", motivo: "", distancia_m: 20, raio_m: 150 },
    },
    idempotency_key: visitaId,
  });
  await filaCampo(escopoVis).enfileirar({
    tipo: "checkout",
    metodo: "POST",
    caminho: `/campo/visitas/${visitaId}/checkout`,
    corpo: {
      visita_id: visitaId,
      cliente_nome: "Padaria Pão da Vila",
      checkout_em: "2026-12-28T13:15:00Z",
      resultado: "sem_pedido",
      motivo_sem_pedido: "Estoque cheio",
    },
    idempotency_key: "chave-antiga-checkout",
  });

  const fila = await filaCampo(escopoVis).listar();
  const visitas = fila.filter((i) => i.tipo === "visita").map((i) => i.corpo);
  const checkouts = fila.filter((i) => i.tipo === "checkout").map((i) => i.corpo);
  assert.equal(visitas.length, 1);
  assert.equal(checkouts.length, 1);

  const diasSobrepostos = sobrepor(
    [
      {
        data: "2026-12-28",
        rota_id: "rota-1",
        nome: "Centro",
        paradas: [{ id: "par-1", cliente_id: "cli-1", nome: "Padaria Pão da Vila", ordem: 1, pedidos: 0, valor: "0", alertas_crm: 0 }],
        visitas: [],
        prospeccoes: [],
      },
    ],
    visitas,
    checkouts,
    [],
  );

  const parada = diasSobrepostos[0].paradas[0];
  assert.equal(parada.visita_id, visitaId);
  assert.equal(parada.resultado, "sem_pedido");
  assert.equal(parada.em_andamento, false);
  assert.equal(parada.checkoutNaFila, true);
});

test("fila de tarefas de execução no PDV: rascunho e envio/foto pré-existentes sobrevivem na mesma chave e fila", async () => {
  const escopoExec = { user_id: "u-cel07-exec", loja_id: "l-cel07" };
  const campanha = { id: "camp-cel07", nome: "Campanha Café", itens: [{ id: "q1", tipo: "presenca", texto: "Ponta de gôndola", obrigatorio: false, opcoes: [] }] };
  const rascunhoAntigo = {
    ...novoRascunho(campanha.id, { id: "cli-exec", nome: "Empório Santa Rita" }),
    respostas: { q1: { presenca: "presente" } },
    fotos: [novaFoto("data:image/jpeg;base64,AAAA")],
    nota: "Gôndola abastecida",
  };

  // Grava direto na chave de meta antiga do rascunho
  await meta(`exec:cli-exec:${campanha.id}`, escopoExec).gravar(rascunhoAntigo);

  // Leitura pós-atualização recupera o rascunho intacto
  const recuperado = await lerRascunho(escopoExec, "cli-exec", campanha.id);
  assert.equal(recuperado?.id, rascunhoAntigo.id);
  assert.equal(recuperado?.nota, "Gôndola abastecida");
  assert.equal(recuperado?.fotos.length, 1);

  // Enfileirar rascunho grava na fila compartilhada com os tipos esperados (`execucao` e `execucao-foto`)
  await enfileirarExecucao(escopoExec, campanha, recuperado, "rascunho");
  const itens = await filaCampo(escopoExec).listar();
  assert.equal(itens.filter((i) => i.tipo === "execucao").length, 1);
  assert.equal(itens.filter((i) => i.tipo === "execucao-foto").length, 1);
  assert.equal(itens.find((i) => i.tipo === "execucao-foto")?.idempotency_key, rascunhoAntigo.fotos[0].id);
});
