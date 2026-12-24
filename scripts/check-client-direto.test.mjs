// Testa o scripts/check-client-direto.mjs com código sintético. Rode: node --test scripts/check-client-direto.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { analisar, verificar } from "./check-client-direto.mjs";

test("await direto no cliente reprova, com a linha certa (logado, público e com const/destructuring)", () => {
  const a = analisar("const x = 1;\nconst req = await api.client.GET(\"/a\", {});");
  assert.deepEqual(a.map((x) => x.linha), [2]);
  assert.equal(analisar(`const { data, response } = await api.client.PUT(\`/\${rota}/{id}\`, {});`).length, 1);
  assert.equal(analisar(`const r = await api . client . DELETE("/anexos/{id}", {});`).length, 1);
  assert.equal(analisar(`const r = await clientePublico.GET("/publico/x", {});`).length, 1);
  assert.equal(analisar(`const r = await (api.client.GET("/a"));`).length, 1);
});

test("as formas seguras passam: api.call*, callResposta, chamarPublico e o ternário dentro de api.call", () => {
  assert.deepEqual(analisar(`const d = await api.call(api.client.GET("/a"));`), []);
  assert.deepEqual(analisar(`const { response } = await api.callResposta(api.client.PUT("/a"));`), []);
  assert.deepEqual(analisar(`const t = await api.callTruncada(api.client.GET("/a"));`), []);
  assert.deepEqual(analisar(`const b = await api.callBlob(api.client.GET("/a", { parseAs: "blob" }));`), []);
  assert.deepEqual(analisar(`const d = await chamarPublico(clientePublico.GET("/publico/x"));`), []);
  assert.deepEqual(analisar(`const d = await api.call(ok ? api.client.GET("/a") : api.client.GET("/b"));`), []);
  assert.deepEqual(analisar(`const d = await api.call(\n  api.client.GET("/a"),\n);`), []);
});

// QUAL-47: a guarda deixou de procurar o `await` e passou a exigir o invólucro; as formas que a regex antiga não via.
test("QUAL-47: .then sem await, return, a chamada na linha de baixo e o apelido reprovam", () => {
  assert.equal(analisar(`api.client.GET("/a").then((r) => r.data);`).length, 1);
  assert.equal(analisar(`clientePublico\n  .GET("/publico/x", {})\n  .then((r) => r.data);`).length, 1);
  assert.equal(analisar(`function f() {\n  return api.client.GET("/a");\n}`).length, 1);
  assert.deepEqual(analisar(`const r = await\n  api.client.GET("/a");`).map((x) => x.linha), [2]);
  assert.deepEqual(analisar(`const r = await\n  clientePublico.GET("/a");`).map((x) => x.linha), [2]);
  const apelido = analisar(`const c = api.client;\nawait api.call(c.GET("/a"));`);
  assert.equal(apelido.length, 1);
  assert.equal(apelido[0].tipo, "apelido");
  assert.equal(analisar(`const { GET } = api.client;`).length, 1);
  assert.equal(analisar(`const pub = clientePublico;`).length, 1);
  assert.equal(analisar(`const m = api.client["GET"]("/a");`)[0].tipo, "sem-involucro");
});

test("QUAL-47: desestruturar o client do api e api[\"client\"] reprovam", () => {
  assert.equal(analisar(`const { client } = api;`).length, 1);
  assert.equal(analisar(`const { call, client: c } = api;\nawait api.call(c.GET("/a"));`).length, 1);
  assert.equal(analisar(`const m = api["client"].GET("/a");`).length, 1);
  assert.deepEqual(analisar(`const { call, callBlob } = api;\nconst { client } = outro;\nconst x = api.call(y);`), []);
});

test("QUAL-47: o ternário e o Promise.all dentro do invólucro passam; fora dele, reprovam", () => {
  assert.deepEqual(analisar(`const d = await api.call(ok ? api.client.GET("/a") : api.client.GET("/b"));`), []);
  assert.deepEqual(analisar(`const d = await api.call(\n  ok\n    ? api.client.GET("/a", { params: { query: { q: [1, 2] } } })\n    : api.client.GET(\`/b/\${id}\`),\n);`), []);
  assert.deepEqual(analisar(`const [a, b] = await Promise.all([api.call(api.client.GET("/a")), chamarPublico(clientePublico.GET("/b"))]);`), []);
  assert.deepEqual(analisar(`const d = await api.call<Lista>(api.client.GET("/a"));`), []);
  assert.deepEqual(analisar(`const d = await api.callResposta(api.client.PUT("/a", { body: { x: [api.call] } }), "x");`), []);
  assert.equal(analisar(`const [a, b] = await Promise.all([api.client.GET("/a"), api.client.GET("/b")]);`).length, 2);
  assert.equal(analisar(`await api.call(x);\nawait api.client.GET("/a");`).length, 1);
  // só o 1º argumento é a chamada; uma função dentro do argumento esconde o cliente do invólucro
  assert.equal(analisar(`api.call(p, api.client.GET("/a"));`).length, 1);
  assert.equal(analisar(`api.call(fila(() => api.client.GET("/a")));`).length, 1);
});

test("QUAL-47: import, re-export e a definição do cliente público não contam; o resto do arquivo conta", () => {
  assert.deepEqual(analisar(`import { api } from "../lib/api";\nimport { chamarPublico, clientePublico } from "../lib/publico";`), []);
  assert.deepEqual(analisar(`import {\n  chamarPublico,\n  clientePublico,\n} from "../lib/publico";`), []);
  assert.deepEqual(analisar(`export { clientePublico } from "./publico";`), []);
  assert.deepEqual(analisar(`export const clientePublico = criarClientePublico();`), []);
  assert.equal(analisar(`import { clientePublico } from "./p";\nconst r = clientePublico.GET("/a");`).length, 1);
  assert.equal(analisar(`const clientePublico = outro();`).length, 1);
});

test("QUAL-47: a mensagem diz o invólucro certo para cada caso", () => {
  assert.match(analisar(`await api.client.GET("/a");`)[0].dica, /api\.call.*callResposta/);
  assert.match(analisar(`clientePublico.GET("/a");`)[0].dica, /chamarPublico/);
  assert.match(analisar(`const c = api.client;`)[0].dica, /apelido/);
  const raiz = mkdtempSync(join(tmpdir(), "client-direto-"));
  mkdirSync(join(raiz, "apps/web/src"), { recursive: true });
  writeFileSync(join(raiz, "apps/web/src/A.tsx"), `clientePublico.GET("/a").then(f);\n`);
  const r = verificar(raiz, {});
  assert.match(r.erros[0], /A\.tsx:1 .*← use chamarPublico/);
});

test("comentário e texto não contam", () => {
  assert.deepEqual(analisar(`// const r = await api.client.GET("/a");\nconst a = 1;`), []);
  assert.deepEqual(analisar(`/* await clientePublico.GET("/x") */\nconst a = 1;`), []);
  assert.deepEqual(analisar(`const m = "await api.client.GET";`), []);
});

test("trecho plantado reprova com teto zero, o teto por arquivo aceita e avisa quando sobra; teste (.test.) não conta", () => {
  const raiz = mkdtempSync(join(tmpdir(), "client-direto-"));
  mkdirSync(join(raiz, "apps/web/src/pages"), { recursive: true });
  const tela = join(raiz, "apps/web/src/pages/Tela.tsx");
  writeFileSync(tela, `const a = 1;\nconst r = await api.client.DELETE("/x", {});\n`);
  const r = verificar(raiz, {});
  assert.equal(r.erros.length, 1);
  assert.match(r.erros[0], /apps\/web\/src\/pages\/Tela\.tsx:2 /);
  assert.match(r.erros[0], /callResposta/);
  const teto = { "apps/web/src/pages/Tela.tsx": { max: 1, motivo: "x" } };
  assert.deepEqual(verificar(raiz, teto).erros, []);
  writeFileSync(tela, `const a = 1;\n`);
  const baixo = verificar(raiz, teto);
  assert.deepEqual(baixo.erros, []);
  assert.equal(baixo.avisos.length, 1);
  writeFileSync(join(raiz, "apps/web/src/pages/Tela.test.ts"), `await api.client.GET("/x");\n`);
  assert.deepEqual(verificar(raiz, {}).erros, []);
});

test("o repositório passa", () => {
  assert.deepEqual(verificar(join(import.meta.dirname, "..")).erros, []);
});
