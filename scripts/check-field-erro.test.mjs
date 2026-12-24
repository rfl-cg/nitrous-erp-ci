// Testa o scripts/check-field-erro.mjs com código sintético bom e ruim. Rode: node --test scripts/check-field-erro.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { achar } from "./check-field-erro.mjs";

test("código bom passa: Input, Select e Textarea, ou campo sem erro", () => {
  assert.deepEqual(achar(`<Field label="Nome" error={erros.nome}><Input value={n} onChange={f} /></Field>`), []);
  assert.deepEqual(achar(`<Field label="Nome" error={erros.nome}>\n  <Textarea rows={3} value={n} />\n</Field>`), []);
  assert.deepEqual(achar(`<Field label="Nome"><input value={n} /></Field>`), []);
  assert.deepEqual(achar(`// <Field error={e}><input />\nconst a = 1;`), []);
});

test("dispensa: checkbox, readOnly, arquivo e quem já liga o erro à mão", () => {
  assert.deepEqual(achar(`<Field label="x" error={e}><input type="checkbox" checked={c} /></Field>`), []);
  assert.deepEqual(achar(`<Field label="x" error={e}><input readOnly value={v} /></Field>`), []);
  assert.deepEqual(achar(`<Field label="x" error={e}><input type="file" onChange={f} /></Field>`), []);
  assert.deepEqual(achar(`<Field label="x" error={e} errorId="a"><input aria-describedby="a" value={v} /></Field>`), []);
});

test("caso plantado: <input> e <textarea> crus abrindo um Field com erro reprovam, com a linha certa", () => {
  assert.deepEqual(achar(`const a = 1;\n<Field label="Nome" error={erros.nome}>\n  <input value={n} />\n</Field>`), [3]);
  assert.deepEqual(achar(`<Field label="N" error={(x) => x > 1 ? "a" : ""}><textarea rows={3} /></Field>`), [1]);
  assert.deepEqual(achar(`<Field label="A" error={a}><input value={a} /></Field>\n<Field label="B" error={b}><input value={b} /></Field>`), [1, 2]);
});
