// Testa o scripts/check-msgerro.mjs com código sintético bom e ruim. Rode: node --test scripts/check-msgerro.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-msgerro.mjs";

const formas = (src) => analisar(src).map((a) => a.forma);

test("código bom passa: usa o helper, trata campos/conflito/status ou não mostra a mensagem", () => {
  assert.deepEqual(formas(`setErro(msgErro(e, "Não foi possível salvar."));`), []);
  assert.deepEqual(formas(`if (e instanceof ApiError) { setErros(e.fields); const a = acaoConflitoDeEdicao(e); if (a) toast(e.message, "erro", a); }`), []);
  assert.deepEqual(formas(`if (e instanceof ApiError && e.status === 404) { setErro("sumiu"); }`), []);
  assert.deepEqual(formas(`if (!(e instanceof ApiError)) return; setX(e.message);`), []);
  assert.deepEqual(formas(`const r = e instanceof ApiError ? e.status : 0;`), []);
  assert.deepEqual(formas(`// e instanceof ApiError ? e.message : "x"\nconst a = 1;`), []);
});

test("ternário em uma linha reprova, com e sem Object.values(fields)", () => {
  assert.deepEqual(formas(`setErro(e instanceof ApiError ? e.message : "Falhou.");`), ["ternario"]);
  assert.deepEqual(formas(`setErro(x instanceof ApiError ? (Object.values(x.fields)[0] ?? x.message) : "Falhou.");`), ["ternario"]);
});

test("ternário quebrado em várias linhas reprova", () => {
  assert.deepEqual(formas(`setErro(\n  e instanceof ApiError\n    ? e.message\n    : "Falhou.",\n);`), ["ternario"]);
});

test("ternário com campo nomeado reprova", () => {
  assert.deepEqual(formas(`setErro(e instanceof ApiError ? (e.fields.arquivo ?? e.message) : "Falhou.");`), ["ternario"]);
  assert.deepEqual(formas(`setErro(e instanceof ApiError ? e.fields.a ?? e.fields.b ?? e.message : "Falhou.");`), ["ternario"]);
});

test("if que só mostra a mensagem reprova, com instrução ou bloco", () => {
  assert.deepEqual(formas(`catch (e) { if (e instanceof ApiError) toast(e.message); else toast("x"); }`), ["if"]);
  assert.deepEqual(formas(`catch (err) { if (err instanceof ApiError) {\n  setErro(err.message);\n  return;\n} }`), ["if"]);
});

test("if com Object.values(fields)[0] ?? message reprova; com campo nomeado ou setErros não", () => {
  assert.deepEqual(formas(`if (e instanceof ApiError) { toast(Object.values(e.fields)[0] ?? e.message); }`), ["if"]);
  assert.deepEqual(formas(`if (e instanceof ApiError) { setErros(e.fields); setErro(e.message); }`), []);
});
