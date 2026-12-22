// Testa o scripts/check-baixar-arquivo.mjs com código sintético bom e ruim. Rode: node --test scripts/check-baixar-arquivo.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-baixar-arquivo.mjs";

test("api.download e apiEmpresa.download à mão reprovam, com a linha certa", () => {
  const a = analisar("const x = 1;\nconst { blob, nome } = await api.download(`/a/${id}`);");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(analisar(`const r = await apiEmpresa.download("/contador/x");`).length, 1);
  assert.equal(analisar(`api.download(\`/a\`).then(({ blob }) => setBlob(blob));`).length, 1);
});

test("a quebra de linha entre o nome e o .download também é achada (campo/Foto.tsx)", () => {
  const a = analisar("p = api\n  .download(`/campo/foto/${id}`)\n  .then(f);");
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 1);
  assert.equal(analisar("p = apiEmpresa\n  // comentário no meio\n  .download(x);").length, 1);
});

test("código bom passa: gancho, comentário e texto entre aspas não contam", () => {
  assert.deepEqual(analisar("const { baixar } = useBaixarArquivo();\nbaixar(`/a`, { falha: \"x\" });"), []);
  assert.deepEqual(analisar("// antes: api.download(`/a`)\nconst a = 1;"), []);
  assert.deepEqual(analisar("/* api.download(x) */ const a = 1;"), []);
  assert.deepEqual(analisar(`const t = "use api.download(x) só no gancho";\nconst u = 'apiEmpresa.download(y)';`), []);
});

test("não acha a leitura por api.callBlob nem outros clientes e propriedades", () => {
  assert.deepEqual(analisar("const { blob } = await api.callBlob(api.client.POST(`/x`, { parseAs: \"blob\" }));"), []);
  assert.deepEqual(analisar("await apiConta.download(`/x`);"), []);
  assert.deepEqual(analisar("await M.api.download(`/x`);"), []);
  assert.deepEqual(analisar("const download = api.downloadUrl(x);"), []);
});

test("// baixar:ok <motivo> na linha ou na de cima libera; sem motivo ou mais acima, não", () => {
  assert.deepEqual(analisar("// baixar:ok compartilha pelo navigator.share\nconst r = await api.download(`/a`);"), []);
  assert.deepEqual(analisar("const r = await api.download(`/a`); // baixar:ok abre em aba"), []);
  assert.equal(analisar("// baixar:ok\nconst r = await api.download(`/a`);").length, 1);
  assert.equal(analisar("// baixar:ok motivo\n\nconst r = await api.download(`/a`);").length, 1);
});

test("ui/useBaixarArquivo.ts e tudo em lib/ passam; o resto não", () => {
  const f = "return api.download(caminho);";
  assert.deepEqual(analisar(f, "apps/web/src/ui/useBaixarArquivo.ts"), []);
  assert.deepEqual(analisar(f, "apps/web/src/lib/imagem.ts"), []);
  assert.equal(analisar(f, "apps/web/src/ui/Anexos.tsx").length, 1);
  assert.equal(analisar(f, "apps/web/src/pages/lib/x.ts").length, 1);
});
