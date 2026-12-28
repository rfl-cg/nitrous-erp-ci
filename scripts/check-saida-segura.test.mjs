import assert from "node:assert/strict";
import test from "node:test";
import { analisar, FORMULARIOS } from "./check-saida-segura.mjs";

const bom = "const saida = useSaidaSegura(tocou);\nreturn <section>{saida.node}</section>;";

test("formulário da lista sem o gancho reprova; com o gancho e o node passa", () => {
  assert.equal(analisar("export function F() { return <section /> }", true).length, 1);
  assert.equal(analisar(bom, true).length, 0);
});
test("arquivo fora da lista sem o gancho não reprova", () => {
  assert.equal(analisar("export function F() { return <section /> }", false).length, 0);
});
test("o gancho sem renderizar o node reprova, com qualquer nome de variável", () => {
  assert.equal(analisar("const saida = useSaidaSegura(tocou);\nreturn <section />;", true).length, 1);
  assert.equal(analisar("const s = useSaidaSegura(x);\nreturn <section>{s.node}</section>;", false).length, 0);
  assert.equal(analisar("const s = useSaidaSegura(x);\nreturn <section>{saida.node}</section>;", false).length, 1);
});
test("comentário que cita o gancho não conta como uso", () => {
  assert.equal(analisar("// useSaidaSegura(tocou) fica para depois\nexport function F() { return null }", true).length, 1);
});
test("a lista tem os doze formulários, sem repetir", () => {
  assert.equal(FORMULARIOS.length, 12);
  assert.equal(new Set(FORMULARIOS).size, 12);
});
