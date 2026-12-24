import assert from "node:assert/strict";
import test from "node:test";
import { abrirBlobEmAba } from "../src/lib/format.ts";

// window, URL e setTimeout falsos: confere abertura, bloqueio, aba pré-aberta e prazo de revogação.
// Como o navegador de verdade: com "noopener" na lista de recursos, open devolve null mesmo com a aba aberta.
function ambiente({ aberta = true } = {}) {
  const log = { abriu: [], revogou: [], prazos: [] };
  const w = { location: { href: "" }, opener: "janela-original" };
  globalThis.window = { open: (...a) => (log.abriu.push(a), !aberta || /noopener/.test(a[2] ?? "") ? null : w) };
  globalThis.URL.createObjectURL = () => "blob:x";
  globalThis.URL.revokeObjectURL = (u) => log.revogou.push(u);
  globalThis.setTimeout = (fn, ms) => { log.prazos.push(ms); fn(); return 0; };
  return { log, w };
}
const blob = new Blob(["a"]);

test("abre sem noopener na lista, corta o opener, não chama seBloqueada e revoga em 60 s", () => {
  const { log, w } = ambiente();
  let bloqueada = false;
  abrirBlobEmAba(blob, { seBloqueada: () => (bloqueada = true) });
  assert.deepEqual(log.abriu, [["blob:x", "_blank"]]);
  assert.equal(w.opener, null);
  assert.equal(bloqueada, false);
  assert.deepEqual(log.prazos, [60_000]);
  assert.deepEqual(log.revogou, ["blob:x"]);
});

test("bloqueada chama seBloqueada", () => {
  const { log } = ambiente({ aberta: false });
  let url = "";
  abrirBlobEmAba(blob, { seBloqueada: (u) => (url = u) });
  assert.equal(url, "blob:x");
  assert.equal(log.revogou.length, 1);
});

test("aba pré-aberta recebe a URL; sem aba cai em seBloqueada; prazo configurável", () => {
  const { log, w } = ambiente();
  abrirBlobEmAba(blob, { aba: w, tempoMs: 120_000 });
  assert.equal(w.location.href, "blob:x");
  assert.deepEqual(log.abriu, []);
  assert.deepEqual(log.prazos, [120_000]);
  let caiu = false;
  abrirBlobEmAba(blob, { aba: null, seBloqueada: () => (caiu = true) });
  assert.ok(caiu);
});

test("semNoopener abre sem a opção e chama aoAbrir", () => {
  const { log, w } = ambiente();
  let recebida;
  abrirBlobEmAba(blob, { semNoopener: true, aoAbrir: (x) => (recebida = x) });
  assert.deepEqual(log.abriu, [["blob:x", "_blank"]]);
  assert.equal(recebida, w);
  assert.equal(w.opener, "janela-original");
});

test("pop-up de fato bloqueado (null) chama seBloqueada uma vez", () => {
  ambiente({ aberta: false });
  let n = 0;
  abrirBlobEmAba(blob, { seBloqueada: () => n++ });
  assert.equal(n, 1);
});
