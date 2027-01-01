// Rode: node --test scripts/check-campos-erro.test.mjs
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { achar, verificar } from "./check-campos-erro.mjs";

test("achar: pega a conta solta, no ternário e com outro nome de erro", () => {
  assert.deepEqual(achar("if (Object.keys(e.fields).length) irParaErro();"), [1]);
  assert.deepEqual(achar("if (!Object.keys(err.fields).length) setErro(err.message);"), [1]);
  assert.deepEqual(achar("setErros(Object.keys(e.fields).length ? e.fields : { nome: e.message });"), [1]);
  assert.deepEqual(achar("ok\nif (e instanceof ApiError && Object.keys(e.fields).length) setErros(e.fields);"), [2]);
  assert.deepEqual(achar("toast(Object.keys(e.fields).length ? \"x\" : e.message);\nif (Object.keys(e.fields).length) y();"), [1, 2]);
  assert.deepEqual(achar("Object.keys( e.fields ).length"), [1]);
});

test("achar: ignora os helpers, a lista de campos sem .length e comentário", () => {
  assert.deepEqual(achar("if (temErrosDeCampo(e)) irParaErro();\nsetErros(errosDeCampos(e, \"nome\"));"), []);
  assert.deepEqual(achar("const alvo = passoDoErro(Object.keys(e.fields), codigos);"), []);
  assert.deepEqual(achar("// Object.keys(e.fields).length\n/* Object.keys(e.fields).length */"), []);
});

test("achar: `// campos:ok <motivo>` na linha ou na de cima libera; sem motivo não", () => {
  assert.deepEqual(achar("// campos:ok conta o objeto do SSE\nx(Object.keys(e.fields).length);"), []);
  assert.deepEqual(achar("x(Object.keys(e.fields).length); // campos:ok motivo"), []);
  assert.deepEqual(achar("// campos:ok\nx(Object.keys(e.fields).length);"), [2]);
  assert.deepEqual(achar("x(Object.keys(e.fields).length); // campos:ok"), [1]);
});

function raizCom(arquivos, teto) {
  const raiz = mkdtempSync(join(tmpdir(), "campos-erro-"));
  mkdirSync(join(raiz, "scripts"), { recursive: true });
  if (teto) writeFileSync(join(raiz, "scripts", "check-campos-erro.teto.json"), JSON.stringify(teto));
  for (const [rel, src] of Object.entries(arquivos)) {
    const p = join(raiz, "apps/web/src", rel);
    mkdirSync(join(p, ".."), { recursive: true });
    writeFileSync(p, src);
  }
  return raiz;
}

test("verificar: lib/erro.ts é o dono da conta; fora dele reprova (teto zero), ignora *.test.*", () => {
  const raiz = raizCom({
    "lib/erro.ts": "export const t = (e) => Object.keys(e.fields).length > 0;",
    "pages/A.tsx": "if (Object.keys(e.fields).length) y();",
    "pages/A.test.tsx": "if (Object.keys(e.fields).length) y();",
    "pages/B.tsx": "if (temErrosDeCampo(e)) y();",
  });
  const r = verificar(raiz);
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/A\.tsx: 1 `Object\.keys\(x\.fields\)\.length`, o teto é 0/);
  assert.equal(r.total, 1);
  assert.deepEqual(verificar(raiz, { "apps/web/src/pages/A.tsx": { max: 1, motivo: "x" } }).erros, []);
});

test("verificar: arquivo do teto sem a conta vira aviso para tirar do teto", () => {
  const r = verificar(raizCom({ "pages/B.tsx": "x();" }), { "apps/web/src/pages/B.tsx": { max: 1, motivo: "x" } });
  assert.deepEqual(r.erros, []);
  assert.equal(r.avisos.length, 1);
});
