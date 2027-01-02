import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// LX-11: a foto da fachada acompanha a assinatura, mas é de UM cliente: a de um nunca pode aparecer no pedido de outro. E o sistema que
// recusa a foto não pode mandar o vendedor assinar de novo para sempre.
const { assinaturaNoCliente, recusouAFoto } = await carregar("pages/campo/assinatura-regras.ts");

const assinada = { imagem: "data:image/png;base64,x", em: "2026-11-09T10:00:00Z", hash: "h", foto: "data:image/jpeg;base64,fachada-do-A" };

test("trocar o cliente do pedido tira a foto e guarda o resto da assinatura", () => {
  for (const [antes, agora] of [["A", "B"], ["A", undefined], [undefined, "B"]]) {
    const r = assinaturaNoCliente(assinada, antes, agora);
    assert.equal(r.foto, undefined, `${antes} → ${agora}`);
    assert.equal(r.imagem, assinada.imagem);
    assert.equal(r.hash, assinada.hash);
  }
  assert.equal(assinada.foto, "data:image/jpeg;base64,fachada-do-A", "não muda o objeto guardado");
});

test("o mesmo cliente mantém a foto; sem assinatura ou sem foto nada muda", () => {
  assert.equal(assinaturaNoCliente(assinada, "A", "A"), assinada);
  assert.equal(assinaturaNoCliente(undefined, "A", "B"), undefined);
  const sem = { imagem: "i", em: "e", hash: "h" };
  assert.equal(assinaturaNoCliente(sem, "A", "B"), sem);
});

test("só a recusa da foto manda a assinatura sem ela", () => {
  assert.equal(recusouAFoto(422, { foto: "unexpected property" }), true);
  assert.equal(recusouAFoto(413, {}), true);
  assert.equal(recusouAFoto(422, { imagem: "Desenhe a assinatura" }), false);
  assert.equal(recusouAFoto(409, {}), false);
  assert.equal(recusouAFoto(500, { foto: "x" }), false);
});
