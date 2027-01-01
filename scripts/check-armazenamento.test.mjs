// Testa o scripts/check-armazenamento.mjs com código sintético bom e ruim. Rode: node --test scripts/check-armazenamento.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-armazenamento.mjs";

test("código bom passa: usa o módulo ou só comenta", () => {
  assert.deepEqual(analisar(`const [cols, setCols] = usePrefLocal("k", PADRAO);`), []);
  assert.deepEqual(analisar(`const v = ler("sessao", "k"); gravarJson("local", "k", v);`), []);
  assert.deepEqual(analisar(`// localStorage.getItem("x")\nconst a = 1;`), []);
  assert.deepEqual(analisar(`/* sessionStorage.setItem */ const a = 1;`), []);
  assert.deepEqual(analisar(`const aviso = "sem localStorage";`), []);
  assert.deepEqual(analisar(`const meuLocalStorage = 1;`), []);
});

test("uso direto de localStorage reprova, com a linha certa (a planta do ROB-15)", () => {
  const a = analisar("const a = 1;\nconst c = JSON.parse(localStorage.getItem(chave) ?? \"null\");");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(analisar(`useEffect(() => localStorage.setItem(k, v), [k]);`).length, 1);
  assert.equal(analisar(`localStorage?.removeItem(k);`).length, 1);
  assert.equal(analisar(`localStorage.clear();`).length, 1);
});

test("uso direto de sessionStorage reprova (a planta do DUP-84: o compraXML sem try)", () => {
  const a = analisar(`export function guardar(c) {\n  sessionStorage.setItem("compra-xml", JSON.stringify(c));\n}`);
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(analisar(`const raw = window.sessionStorage.getItem("k");`).length, 1);
  assert.equal(analisar(`sessionStorage . removeItem("k");`).length, 1);
});
