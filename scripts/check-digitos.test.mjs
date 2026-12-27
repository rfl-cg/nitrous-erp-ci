import assert from "node:assert/strict";
import test from "node:test";
import { documentoEmDigitos, usosCrus } from "./check-digitos.mjs";

test("pega o replace cru de não-dígitos", () => {
  assert.deepEqual(usosCrus('a\nconst x = s.replace(/\\D/g, "");\nb'), [2]);
  assert.deepEqual(usosCrus("v.replace(/\\D/g,'').slice(0, 6)"), [1]);
});
test("pega as grafias equivalentes", () => {
  assert.deepEqual(usosCrus('s.replace(/[^0-9]/g, "").slice(0, 6)'), [1]);
  assert.deepEqual(usosCrus('s.replace(/[^\\d]/g, "")'), [1]);
});
test("não pega o que faz outra coisa", () => {
  assert.deepEqual(usosCrus('s.replace(/[^\\d,]/g, "")'), []);
  assert.deepEqual(usosCrus('s.replace(/[^0-9A-Z]/g, "")'), []);
  assert.deepEqual(usosCrus('digits(s, 6)'), []);
});

test("QUAL-56: pega digits( sobre documento ou CNPJ pelo argumento", () => {
  assert.deepEqual(documentoEmDigitos("a\nconst x = digits(f.cnpj);"), [2]);
  assert.deepEqual(documentoEmDigitos('digits(documento ?? "", 14)'), [1]);
  assert.deepEqual(documentoEmDigitos('digits(cred["cnpj"])'), [1]);
  assert.deepEqual(documentoEmDigitos("digits(cnpjDaLoja)"), [1]);
  assert.deepEqual(documentoEmDigitos("const d = digits(doc).length;"), [1]);
  assert.deepEqual(documentoEmDigitos("digits(\n  cliente.documento,\n)"), [1]);
  assert.deepEqual(documentoEmDigitos("x = `${digits(c.documento)} ${digits(c.cnpj)}`;"), [1, 1]);
});
test("QUAL-56: pega pelo destino", () => {
  assert.deepEqual(documentoEmDigitos("({ ...d, documento: digits(v) })"), [1]);
  assert.deepEqual(documentoEmDigitos('{ nome,\n  "cnpj": digits(v) }'), [2]);
  assert.deepEqual(documentoEmDigitos("form.cnpj = digits(v);"), [1]);
  assert.deepEqual(documentoEmDigitos('onChange={(ev) => set("cnpj", digits(ev.target.value))}'), [1]);
  assert.deepEqual(documentoEmDigitos("onChange={(ev) => setCnpj(digits(ev.target.value))}"), [1]);
  assert.deepEqual(documentoEmDigitos("<CampoCnpj documento={digits(v)} />"), [1]);
});
test("QUAL-56: CPF, CEP, docAlfa e comentário passam", () => {
  assert.deepEqual(documentoEmDigitos('set("cpf", digits(ev.target.value))'), []);
  assert.deepEqual(documentoEmDigitos("setCep(digits(v)); <X value={digits(cep)} />; reset(digits(v))"), []);
  assert.deepEqual(documentoEmDigitos("({ documento: docAlfa(d.documento), cep: digits(d.cep) })"), []);
  assert.deepEqual(documentoEmDigitos("const t = tom.documento ? digits(tom.cep) : undefined;"), []);
  assert.deepEqual(documentoEmDigitos("f(documento, digits(cep)); digits(docker)"), []);
  assert.deepEqual(documentoEmDigitos("// digits(cnpj)\n/* documento: digits(v) */"), []);
});
