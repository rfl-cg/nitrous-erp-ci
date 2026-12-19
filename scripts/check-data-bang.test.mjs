// Rode: node --test scripts/check-data-bang.test.mjs
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { achar, verificar } from "./check-data-bang.mjs";

test("achar: pega a.data!.x, a.data! e useMe().data!", () => {
  assert.deepEqual(achar("const x = a.data!.x;"), [1]);
  assert.deepEqual(achar("const x = a.data!;"), [1]);
  assert.deepEqual(achar("const escopo = escopoDe(useMe().data!);"), [1]);
  assert.deepEqual(achar("ok\n{lista.data!.items.map((c) => c)}\n{det.data!.id}"), [2, 3]);
  assert.deepEqual(achar("a.data!.x + b.data!.y"), [1, 1]);
});

test("achar: ignora a.data?.x, a.data ?? [], comparação e o `!` de outro campo", () => {
  assert.deepEqual(achar("a.data?.x ?? 1"), []);
  assert.deepEqual(achar("(a.data ?? []).map(f)"), []);
  assert.deepEqual(achar("if (a.data !== b) {}\nif (a.data!== b) {}"), []);
  assert.deepEqual(achar("const x = a.data.criado_em!;"), []);
  assert.deepEqual(achar("const metadata!: T = 1;"), []);
});

test("achar: comentário e texto de comentário não contam", () => {
  assert.deepEqual(achar("// nunca `lista.data!`"), []);
  assert.deepEqual(achar("/* lista.data!.x */ const y = 1;"), []);
  assert.deepEqual(achar("/**\n * lista.data!\n */"), []);
});

test("achar: `// data-bang:ok <motivo>` na linha ou na de cima libera; sem motivo não", () => {
  assert.deepEqual(achar("// data-bang:ok o TypeScript perde o estreitamento no setState\nx(a.data!.y);"), []);
  assert.deepEqual(achar("x(a.data!.y); // data-bang:ok motivo"), []);
  assert.deepEqual(achar("// data-bang:ok\nx(a.data!.y);"), [2]);
  assert.deepEqual(achar("x(a.data!.y); // data-bang:ok"), [1]);
  assert.deepEqual(achar("// data-bang:ok motivo\nx\nx(a.data!.y);"), [3]);
});

function raizCom(arquivos, teto) {
  const raiz = mkdtempSync(join(tmpdir(), "data-bang-"));
  mkdirSync(join(raiz, "scripts"), { recursive: true });
  if (teto) writeFileSync(join(raiz, "scripts", "check-data-bang.teto.json"), JSON.stringify(teto));
  for (const [rel, src] of Object.entries(arquivos)) {
    const p = join(raiz, "apps/web/src", rel);
    mkdirSync(join(p, ".."), { recursive: true });
    writeFileSync(p, src);
  }
  return raiz;
}

test("verificar: reprova ponto novo (teto zero), ignora *.test.* e respeita o teto por arquivo", () => {
  const raiz = raizCom({ "pages/A.tsx": "x(a.data!.y);", "pages/A.test.tsx": "x(a.data!.y);", "pages/B.tsx": "x(a.data?.y);" });
  const r = verificar(raiz);
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /pages\/A\.tsx: 1 `\.data!`, o teto é 0/);
  assert.equal(r.total, 1);

  const ok = verificar(raiz, { "apps/web/src/pages/A.tsx": { max: 1, motivo: "x" } });
  assert.deepEqual(ok.erros, []);
  const folga = verificar(raiz, { "apps/web/src/pages/A.tsx": { max: 2, motivo: "x" } });
  assert.deepEqual(folga.erros, []);
  assert.equal(folga.avisos.length, 1);
});

test("verificar: arquivo do teto sem `.data!` vira aviso para tirar do teto", () => {
  const r = verificar(raizCom({ "pages/B.tsx": "x(a.data?.y);" }), { "apps/web/src/pages/B.tsx": { max: 1, motivo: "x" } });
  assert.deepEqual(r.erros, []);
  assert.equal(r.avisos.length, 1);
});
