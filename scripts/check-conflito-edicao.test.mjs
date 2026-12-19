// Rode: node --test scripts/check-conflito-edicao.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { achar } from "./check-conflito-edicao.mjs";

test("achar: pega a conta do conflito escrita à mão, nas duas formas", () => {
  assert.deepEqual(achar('toast(m, "erro", e instanceof ApiError ? acaoConflitoDeEdicao(e) : undefined);'), [1]);
  assert.deepEqual(achar("x\nconst acao = err instanceof ApiError && acaoConflitoDeEdicao(err, recarregar);"), [2]);
  assert.deepEqual(achar("if (e instanceof ApiError && acaoConflitoDeEdicao(e)) break;"), [1]);
});
test("achar: pega o texto «Confira os campos destacados.» escrito à mão", () => {
  assert.deepEqual(achar('toast(Object.keys(e.fields).length ? "Confira os campos destacados." : e.message, "erro");'), [1]);
  assert.deepEqual(achar('toast(er._ ?? "Confira os campos destacados.", "erro");'), [1]);
});
test("achar: pega o refetch com o resultado guardado (a recarga do registro escrita à mão)", () => {
  assert.deepEqual(achar("const atualizado = await lista.refetch();\nif (!atualizado.isSuccess) return;"), [1]);
  assert.deepEqual(achar("x\n  const atual = await grupos.refetch();"), [2]);
});
test("achar: ignora o refetch solto, o desestruturado, o helper e comentário", () => {
  assert.deepEqual(achar("await config.refetch();"), []);
  assert.deepEqual(achar("const { isError } = await existente.refetch();"), []);
  assert.deepEqual(achar("const registro = await registroAtualizado(lista, id);"), []);
  assert.deepEqual(achar("// const atualizado = await lista.refetch();"), []);
});
test("achar: ignora os helpers, o rótulo sem ponto, o ApiError que já está estreitado e comentário", () => {
  assert.deepEqual(achar('toast(msgCampos(e), "erro", acaoDoConflito(e));'), []);
  assert.deepEqual(achar('toast(msgCampos(e), "erro", acaoConflitoDeEdicao(e));'), []);
  assert.deepEqual(achar('<span style={{ color: "var(--danger)" }}>Confira os campos destacados</span>'), []);
  assert.deepEqual(achar('// e instanceof ApiError ? acaoConflitoDeEdicao(e) : undefined\n// "Confira os campos destacados."'), []);
});
