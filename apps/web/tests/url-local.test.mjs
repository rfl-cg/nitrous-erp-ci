import assert from "node:assert/strict";
import test from "node:test";
import { criarUrlLocal } from "../src/lib/url-local.ts";

// URL falsa: conta o que foi criado e revogado, sem DOM.
function fakeUrl() {
  const log = { criadas: [], revogadas: [] };
  return {
    log,
    createObjectURL: (b) => { const u = `blob:${log.criadas.length}`; log.criadas.push(b); return u; },
    revokeObjectURL: (u) => { log.revogadas.push(u); },
  };
}

test("sem blob: não cria nada e liberar não revoga", () => {
  const f = fakeUrl();
  const r = criarUrlLocal(null, f);
  assert.equal(r.url, null);
  r.liberar();
  assert.deepEqual(f.log, { criadas: [], revogadas: [] });
});

test("cria uma vez por blob e revoga ao liberar (desmontar)", () => {
  const f = fakeUrl();
  const b = new Blob(["x"]);
  const r = criarUrlLocal(b, f);
  assert.equal(r.url, "blob:0");
  assert.equal(f.log.criadas.length, 1);
  r.liberar();
  assert.deepEqual(f.log.revogadas, ["blob:0"]);
});

test("liberar duas vezes revoga uma só", () => {
  const f = fakeUrl();
  const r = criarUrlLocal(new Blob(["x"]), f);
  r.liberar();
  r.liberar();
  assert.equal(f.log.revogadas.length, 1);
});

test("trocar de blob (efeito novo) revoga a anterior e cria a nova", () => {
  const f = fakeUrl();
  const a = criarUrlLocal(new Blob(["a"]), f);
  a.liberar();
  const b = criarUrlLocal(new Blob(["b"]), f);
  assert.deepEqual(f.log.revogadas, ["blob:0"]);
  assert.equal(b.url, "blob:1");
});
