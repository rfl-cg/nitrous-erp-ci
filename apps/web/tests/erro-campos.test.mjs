import assert from "node:assert/strict";
import test from "node:test";
import { ApiError } from "@nitrous/api-client";
import { MSG_CONFIRA_CAMPOS, errosDeCampos, msgCampos, temErrosDeCampo } from "../src/lib/erro.ts";
import { acaoConflitoDeEdicao, acaoDoConflito, registroAtualizado } from "../src/lib/versao-edicao.ts";

// DUP-214: o aviso de gravação das telas de edição e a ação «Recarregar» do conflito de versão saem de um lugar só.
const comCampo = new ApiError(422, { type: "x", title: "t", status: 422, detail: "Dados inválidos", errors: [{ location: "body.nome", message: "Nome obrigatório" }] });
const semCampo = new ApiError(500, { type: "x", title: "t", status: 500, detail: "Falha do servidor" });
const conflito = new ApiError(409, { type: "/problemas/versao_desatualizada", title: "t", status: 409, detail: "Versão desatualizada" });
const outro409 = new ApiError(409, { type: "/problemas/outro", title: "t", status: 409, detail: "Outro conflito" });

test("msgCampos: com erro de campo, o aviso fixo; sem campo, a mensagem do servidor", () => {
  assert.equal(MSG_CONFIRA_CAMPOS, "Confira os campos destacados.");
  assert.equal(msgCampos(comCampo), "Confira os campos destacados.");
  assert.equal(msgCampos(semCampo), semCampo.message);
});

// DUP-224: a pergunta «veio erro de campo?» e o mapa «campos da API ou a mensagem sob o campo de reserva» saem de um lugar só.
test("temErrosDeCampo: verdadeiro só quando o servidor devolveu campo", () => {
  assert.equal(temErrosDeCampo(comCampo), true);
  assert.equal(temErrosDeCampo(semCampo), false);
});

test("errosDeCampos: com campo, os campos da API; sem campo, a mensagem sob o campo de reserva (`_` por padrão)", () => {
  assert.deepEqual(errosDeCampos(comCampo), { nome: "Nome obrigatório" });
  assert.deepEqual(errosDeCampos(comCampo, "valor"), { nome: "Nome obrigatório" });
  assert.deepEqual(errosDeCampos(semCampo), { _: semCampo.message });
  assert.deepEqual(errosDeCampos(semCampo, "nome"), { nome: semCampo.message });
  assert.deepEqual(errosDeCampos(semCampo, "assunto"), { assunto: semCampo.message });
});

test("acaoDoConflito: devolve a ação «Recarregar» no 409 de versão e chama o recarregar dado", () => {
  let chamou = 0;
  const acao = acaoDoConflito(conflito, () => { chamou++; });
  assert.equal(acao?.rotulo, "Recarregar");
  assert.equal(acao?.duracaoMs, 30_000);
  acao?.aoTocar();
  assert.equal(chamou, 1);
});

test("acaoDoConflito: igual ao acaoConflitoDeEdicao para ApiError e undefined para o resto", () => {
  const recarregar = () => {};
  assert.deepEqual(acaoDoConflito(conflito, recarregar), acaoConflitoDeEdicao(conflito, recarregar));
  assert.equal(acaoDoConflito(outro409, recarregar), undefined);
  assert.equal(acaoDoConflito(comCampo), undefined);
  assert.equal(acaoDoConflito(new Error("x")), undefined);
  assert.equal(acaoDoConflito("texto"), undefined);
  assert.equal(acaoDoConflito(undefined), undefined);
});

// DUP-216: o «Recarregar» do conflito refaz a consulta da lista e acha o registro; o `undefined` deixa a tela quieta.
const lista = (resultado) => ({ refetch: async () => resultado });
const itens = [{ id: "a", entidade: "x" }, { id: "b", entidade: "y" }];

test("registroAtualizado: consulta que falhou devolve undefined (a tela não mexe em nada)", async () => {
  assert.equal(await registroAtualizado(lista({ isSuccess: false, data: undefined }), "a"), undefined);
  assert.equal(await registroAtualizado(lista({ isSuccess: false, data: itens }), "a"), undefined);
});

test("registroAtualizado: registro que sumiu (ou id ausente) devolve null", async () => {
  assert.equal(await registroAtualizado(lista({ isSuccess: true, data: itens }), "z"), null);
  assert.equal(await registroAtualizado(lista({ isSuccess: true, data: itens }), undefined), null);
  assert.equal(await registroAtualizado(lista({ isSuccess: true, data: undefined }), "a"), null);
});

test("registroAtualizado: acha o registro pelo id, depois de refazer a consulta", async () => {
  let chamadas = 0;
  const consulta = { refetch: async () => { chamadas++; return { isSuccess: true, data: itens }; } };
  assert.equal(await registroAtualizado(consulta, "b"), itens[1]);
  assert.equal(chamadas, 1);
});

test("registroAtualizado: o achar acrescenta uma condição à busca", async () => {
  const consulta = lista({ isSuccess: true, data: itens });
  assert.equal(await registroAtualizado(consulta, "a", (r) => r.entidade === "x"), itens[0]);
  assert.equal(await registroAtualizado(consulta, "a", (r) => r.entidade === "y"), null);
});
