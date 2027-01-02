import assert from "node:assert/strict";
import test from "node:test";
import { ApiError } from "@nitrous/api-client";
import { ehErroDeRede, ehQuedaDeRede } from "../src/lib/offline/rede.ts";
import { MSG_LEITURA_SEM_CONEXAO, MSG_SEM_CONEXAO, ehNaoEncontrado, ehSemPermissao, ehStatus, msgErro, msgErroLocal, msgErroCampo, msgErroComPasso, msgErroLeitura, msgErroSimples, statusDe } from "../src/lib/erro.ts";

// ROB-22: a queda de rede tem texto próprio nas três funções; erro da API e erro qualquer seguem como antes.
Object.defineProperty(globalThis, "navigator", { value: { onLine: true }, configurable: true });
const rede = new TypeError("Failed to fetch");
const api = new ApiError(422, { type: "x", title: "t", status: 422, detail: "Dados inválidos", errors: [{ field: "nome", message: "Nome obrigatório" }] });

test("erro de rede devolve o texto de «sem conexão» nas três funções", () => {
  assert.equal(msgErro(rede), MSG_SEM_CONEXAO);
  assert.equal(msgErroSimples(rede), MSG_SEM_CONEXAO);
  assert.equal(msgErroCampo(rede, ["nome"], "padrão"), MSG_SEM_CONEXAO);
  assert.match(MSG_SEM_CONEXAO, /Sem conexão com o servidor/);
});

// UX-61: a tela que só lê não diz «pode não ter sido salvo»; a gravação segue com o texto de sempre.
test("msgErroLeitura: a queda de rede dá o texto de leitura, sem «salvo»; API e erro qualquer seguem como em msgErroSimples", () => {
  assert.equal(msgErroLeitura(rede), MSG_LEITURA_SEM_CONEXAO);
  assert.equal(MSG_LEITURA_SEM_CONEXAO, "Sem conexão. Confira a internet e tente novamente.");
  assert.doesNotMatch(MSG_LEITURA_SEM_CONEXAO, /salvo/);
  assert.equal(msgErroLeitura(api), msgErroSimples(api));
  assert.equal(msgErroLeitura(new Error("x")), "Não foi possível concluir.");
  assert.equal(msgErroLeitura("texto", "meu padrão"), "meu padrão");
  assert.equal(msgErroSimples(rede), MSG_SEM_CONEXAO, "a gravação não muda");
});

test("ApiError não vira «sem conexão»", () => {
  assert.notEqual(msgErro(api), MSG_SEM_CONEXAO);
  assert.notEqual(msgErroSimples(api), MSG_SEM_CONEXAO);
});

test("erro qualquer mantém o padrão", () => {
  assert.equal(msgErro(new Error("x")), "Não foi possível concluir. Tente novamente.");
  assert.equal(msgErro("texto", "meu padrão"), "meu padrão");
  assert.equal(msgErroSimples(new RangeError("x")), "Não foi possível concluir.");
  assert.equal(msgErroCampo(new Error("x"), ["a"], "padrão do campo"), "padrão do campo");
});

test("falso positivo: TypeError do código e cancelamento não são queda de rede; fetch é", () => {
  const codigo = new TypeError("Cannot read properties of undefined (reading 'x')");
  const abortou = new DOMException("This operation was aborted", "AbortError");
  const cancelou = Object.assign(new Error("cancelled"), { name: "CancelledError" });
  for (const e of [codigo, abortou, cancelou]) {
    assert.equal(ehQuedaDeRede(e), false);
    assert.equal(msgErro(e), "Não foi possível concluir. Tente novamente.");
  }
  assert.equal(ehQuedaDeRede(new TypeError("Failed to fetch")), true);
  assert.equal(ehQuedaDeRede(new TypeError("Load failed")), true);
  assert.equal(ehQuedaDeRede(new DOMException("timed out", "TimeoutError")), true);
  // o campo segue com o predicado largo
  assert.equal(ehErroDeRede(codigo), true);
  assert.equal(ehErroDeRede(abortou), true);
});

test("ehNaoEncontrado: só o 404 da API (TD-ERRO-LISTAS-a: o detalhe mantém «… não encontrado» com «Voltar»)", () => {
  assert.equal(ehNaoEncontrado(new ApiError(404, { type: "x", title: "Not Found", status: 404, detail: "Lançamento não encontrado" })), true);
  assert.equal(ehNaoEncontrado(new ApiError(500, { type: "x", title: "Erro", status: 500, detail: "Falha" })), false);
  assert.equal(ehNaoEncontrado(api), false);
  assert.equal(ehNaoEncontrado(rede), false);
  assert.equal(ehNaoEncontrado(new Error("404")), false);
  assert.equal(ehNaoEncontrado(undefined), false);
});

test("ehStatus: erro da API com um dos códigos; Error comum, objeto com status e undefined não (DUP-83)", () => {
  const nao = new ApiError(404, { type: "x", title: "Not Found", status: 404, detail: "Não encontrado" });
  const muitas = new ApiError(429, { type: "x", title: "Too Many", status: 429, detail: "Aguarde" });
  assert.equal(ehStatus(nao, 404), true);
  assert.equal(ehStatus(nao, 409), false);
  assert.equal(ehStatus(muitas, 429, 403), true);
  assert.equal(ehStatus(new ApiError(403, { type: "x", title: "Forbidden", status: 403, detail: "Proibido" }), 429, 403), true);
  assert.equal(ehStatus(api, 429, 403), false);
  assert.equal(ehStatus(nao), false, "sem códigos nunca casa");
  assert.equal(ehStatus(new Error("404"), 404), false);
  assert.equal(ehStatus({ status: 404 }, 404), false, "objeto qualquer com status não é ApiError");
  assert.equal(ehStatus(rede, 404), false);
  assert.equal(ehStatus(undefined, 404), false);
  assert.equal(ehStatus(null, 404), false);
});

test("statusDe: o status do erro da API; senão undefined (DUP-83)", () => {
  assert.equal(statusDe(api), 422);
  assert.equal(statusDe(new Error("x")), undefined);
  assert.equal(statusDe({ status: 409 }), undefined);
  assert.equal(statusDe(undefined), undefined);
});

test("ehSemPermissao: só o 403 da API (TD-ERRO-LISTAS-b: opções sem permissão não mostram «Tentar de novo»)", () => {
  assert.equal(ehSemPermissao(new ApiError(403, { type: "x", title: "Forbidden", status: 403, detail: "Sem permissão" })), true);
  assert.equal(ehSemPermissao(new ApiError(404, { type: "x", title: "Not Found", status: 404, detail: "Não encontrado" })), false);
  assert.equal(ehSemPermissao(new ApiError(500, { type: "x", title: "Erro", status: 500, detail: "Falha" })), false);
  assert.equal(ehSemPermissao(rede), false);
  assert.equal(ehSemPermissao(new Error("403")), false);
  assert.equal(ehSemPermissao({ status: 403 }), false, "objeto qualquer com status não é ApiError (DUP-85)");
  assert.equal(ehSemPermissao(undefined), false);
});

// ROB-101: o passo vem depois de um ponto final, com ou sem ponto no texto da API.
test("msgErroComPasso: pontua entre a mensagem e o passo", () => {
  const sem = new ApiError(502, { type: "x", title: "t", status: 502, detail: "Serviço fora do ar" });
  const com = new ApiError(502, { type: "x", title: "t", status: 502, detail: "Serviço fora do ar." });
  assert.equal(msgErroComPasso(sem, "Falhou.", "Tente de novo."), "Serviço fora do ar. Tente de novo.");
  assert.equal(msgErroComPasso(com, "Falhou.", "Tente de novo."), "Serviço fora do ar. Tente de novo.");
  assert.equal(msgErroComPasso(new Error("x"), "Falhou.", "Tente de novo."), "Falhou. Tente de novo.");
});

test("erros locais preservam a mensagem, exceto na queda de rede", () => {
  assert.equal(msgErroLocal(rede, "padrão"), MSG_SEM_CONEXAO);
  assert.equal(msgErroLocal(new Error("Arquivo grande"), "padrão"), "Arquivo grande");
  assert.equal(msgErroLocal(api, "padrão"), api.message);
  assert.equal(msgErroLocal(null, "padrão"), "padrão");
});
