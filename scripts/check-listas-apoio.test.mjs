// Testa o scripts/check-listas-apoio.mjs com código sintético bom e ruim. Rode: node --test scripts/check-listas-apoio.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { achar } from "./check-listas-apoio.mjs";

test("código bom passa: gancho, busca por texto, item, lista paginada e comentário", () => {
  assert.deepEqual(achar(`const funcs = useFuncionarios({ enabled: can("cadastros.funcionarios.ver") });`), []);
  assert.deepEqual(achar(`buscar={(q) => api.call(api.client.GET("/funcionarios", { params: { query: { q, per_page: 8 } } }))}`), []);
  assert.deepEqual(achar(`const x = useQuery({ queryKey: ["f", id], queryFn: () => api.call(api.client.GET("/funcionarios/{id}", { params: { path: { id } } })) });`), []);
  assert.deepEqual(achar(`const l = useListaPaginada(["funcionarios"], (page, per_page) => api.call(api.client.GET("/funcionarios", { params: { query: { page, per_page } } })));`), []);
  assert.deepEqual(achar(`// const f = useQuery({ queryFn: () => api.call(api.client.GET("/funcionarios")) });\nconst a = 1;`), []);
  // outra consulta logo depois não herda a rota da anterior
  assert.deepEqual(achar(`const a = useQuery({ queryKey: ["a"], queryFn: () => api.call(api.client.GET("/clientes")) });\nconst b = useFuncionarios();`), []);
});

test("caso plantado: useQuery copiado em /funcionarios reprova, com a linha certa", () => {
  const umaLinha = `const a = 1;\nconst funcs = useQuery({ queryKey: ["/funcionarios", "entregas"], queryFn: () => api.call(api.client.GET("/funcionarios", { params: { query: { per_page: 200 } } })) });`;
  assert.deepEqual(achar(umaLinha), [{ linha: 2, rota: "/funcionarios" }]);
  const variasLinhas = `const v = useQuery({\n  queryKey: ["funcionarios-vendedores"],\n  queryFn: () => api.call(api.client.GET("/funcionarios", { params: { query: { per_page: 200 } } })),\n  enabled: can("x"),\n});`;
  assert.deepEqual(achar(variasLinhas), [{ linha: 1, rota: "/funcionarios" }]);
  assert.deepEqual(achar(`const v = useSuspenseQuery<X>({ queryFn: () => api.call(api.client.GET('/funcionarios', { params: { query: { ativo: "true" } } })) });`), [{ linha: 1, rota: "/funcionarios" }]);
  // parêntese dentro de texto não fecha a consulta antes da hora
  assert.deepEqual(achar(`const v = useQuery({ queryKey: [")"], queryFn: () => api.call(api.client.GET("/funcionarios")) });`), [{ linha: 1, rota: "/funcionarios" }]);
});

test("caso plantado: useQuery copiado em /lojas reprova, com a linha certa", () => {
  const copia = `const a = 1;\nconst lojas = useQuery({ queryKey: ["lojas"], queryFn: () => api.call(api.client.GET("/lojas")), staleTime: 60_000 });`;
  assert.deepEqual(achar(copia), [{ linha: 2, rota: "/lojas" }]);
  // /lojas/{id}/... é outra rota: não reprova
  assert.deepEqual(achar(`const e = useQuery({ queryKey: ["empresa", loja], queryFn: () => api.call(api.client.GET("/lojas/{id}/empresa", { params: { path: { id: loja } } })) });`), []);
});

test("caso plantado: useQuery copiado em /centros-custo reprova, com a linha certa", () => {
  const copia = `const c = useQuery({\n  queryKey: ["centros-custo"],\n  queryFn: () => api.call(api.client.GET("/centros-custo")),\n});`;
  assert.deepEqual(achar(copia), [{ linha: 1, rota: "/centros-custo" }]);
  // invalidar a chave não é consulta
  assert.deepEqual(achar(`qc.invalidateQueries({ queryKey: ["centros-custo"] });`), []);
});

test("caso plantado: useQuery copiado em /formas-pagamento reprova, com a linha certa", () => {
  const copia = `const f = useSuspenseQuery<Forma[]>({ queryFn: () => api.call(api.client.GET('/formas-pagamento')) });`;
  assert.deepEqual(achar(copia), [{ linha: 1, rota: "/formas-pagamento" }]);
  // a rota da forma de pagamento do financeiro (PUT/POST) não é consulta
  assert.deepEqual(achar(`const x = useQuery({ queryKey: ["fp"], queryFn: () => api.call(api.client.GET("/financeiro/formas-pagamento")) });`), []);
});

test("caso plantado: /formas-pagamento ou /centros-custo em tabela de rotas reprova (DUP-124)", () => {
  const tabela = `const a = 1;\nconst fontes = { cliente_id: "/clientes", forma_id:"/formas-pagamento", centro_custo_id: '/centros-custo' };`;
  assert.deepEqual(achar(tabela), [
    { linha: 2, rota: "/formas-pagamento", tabela: true },
    { linha: 2, rota: "/centros-custo", tabela: true },
  ]);
  assert.deepEqual(achar(`const T = [["forma", "/formas-pagamento"]];`), [{ linha: 1, rota: "/formas-pagamento", tabela: true }]);
  assert.deepEqual(achar(`const T = ["/centros-custo", "x"];`), [{ linha: 1, rota: "/centros-custo", tabela: true }]);
  // o GET direto, a rota do financeiro, a chave sem barra e o comentário não são tabela
  assert.deepEqual(achar(`api.client.GET("/formas-pagamento")`), []);
  assert.deepEqual(achar(`const f = { forma_id: "/financeiro/formas-pagamento", k: ["centros-custo"] };`), []);
  assert.deepEqual(achar(`// { forma_id: "/formas-pagamento" }\nconst a = 1;`), []);
});

test("caso plantado: busca de cliente, transportadora ou fornecedor escrita à mão reprova, com a linha certa (DUP-264)", () => {
  const copia = `const a = 1;\nconst b = <BuscaSelect buscar={(t) => api.call(api.client.GET("/clientes", { params: { query: { q: t, per_page: 8 } } })).then((r) => r.items)} />;`;
  assert.deepEqual(achar(copia), [{ linha: 2, rota: "/clientes", busca: true }]);
  assert.deepEqual(achar(`buscar={(q) =>\n  api.call(api.client.GET('/transportadoras', { params: { query: { q, per_page: 8 } } }))}`), [{ linha: 2, rota: "/transportadoras", busca: true }]);
  assert.deepEqual(achar(`api.client.GET("/fornecedores", { params: { query: { q, per_page: 6 } } })`), [{ linha: 1, rota: "/fornecedores", busca: true }]);
  // sem `q` (contador da aba), com `c.q` só no valor, o registro por id e a rota do campo não são busca
  assert.deepEqual(achar(`api.client.GET("/clientes", { params: { query: { per_page: 1 } } })`), []);
  assert.deepEqual(achar(`api.client.GET("/clientes", { params: { query: { vendedor_id: c.q } } })`), []);
  assert.deepEqual(achar(`api.client.GET("/clientes/{id}", { params: { path: { id: q.id } } })`), []);
  assert.deepEqual(achar(`api.client.GET("/campo/clientes", { params: { query: { q } } })`), []);
  assert.deepEqual(achar(`// api.client.GET("/clientes", { params: { query: { q } } })\nconst a = 1;`), []);
});
