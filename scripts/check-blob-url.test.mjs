// Testa o scripts/check-blob-url.mjs com código sintético bom e ruim. Rode: node --test scripts/check-blob-url.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-blob-url.mjs";

test("código bom passa: hook, comentário ou texto comentado", () => {
  assert.deepEqual(analisar(`const url = useUrlLocal(foto);\nreturn <img src={url} />;`), []);
  assert.deepEqual(analisar(`// <img src={URL.createObjectURL(f)} />\nconst a = 1;`), []);
});

test("as 4 formas de vazamento reprovam, com a linha certa", () => {
  const a = analisar("const x = 1;\nreturn <img src={URL.createObjectURL(foto)} alt=\"\" />;");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(analisar(`<a href={URL.createObjectURL(b)}>x</a>`).length, 1);
  assert.equal(analisar(`const u = useMemo(() => URL.createObjectURL(f), [f]);`).length, 1);
  assert.equal(analisar(`const u = URL.createObjectURL(f);`).length, 1);
  assert.equal(analisar(`const [u] = useState(() => URL.createObjectURL(f));`).length, 1);
});

test("efeito com blob-url:ok e motivo passa (linha de cima ou mesma linha); sem motivo reprova", () => {
  assert.deepEqual(analisar(`useEffect(() => {\n  // blob-url:ok revoga no cleanup\n  const u = URL.createObjectURL(b);\n}, [b]);`), []);
  assert.deepEqual(analisar(`const u = URL.createObjectURL(b); // blob-url:ok cache de módulo`), []);
  assert.equal(analisar(`// blob-url:ok\nconst u = URL.createObjectURL(b);`).length, 1);
  assert.equal(analisar(`// blob-url:ok motivo\n\nconst u = URL.createObjectURL(b);`).length, 1);
});

test(".ts em apps/web/src/lib/ passa; .ts fora do lib e .tsx no lib reprovam", () => {
  const f = `const u = URL.createObjectURL(b);`;
  assert.deepEqual(analisar(f, "apps/web/src/lib/format.ts"), []);
  assert.equal(analisar(f, "apps/web/src/pages/x.ts").length, 1);
  assert.equal(analisar(f, "apps/web/src/lib/x.tsx").length, 1);
});
