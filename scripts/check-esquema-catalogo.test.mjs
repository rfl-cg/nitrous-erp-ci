// Testa o scripts/check-esquema-catalogo.mjs com um OpenAPI de brinquedo. Rode: node --test scripts/check-esquema-catalogo.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { analisar, camposReais, numeroAtual, verificar } from "./check-esquema-catalogo.mjs";

const props = (...nomes) => Object.fromEntries(nomes.map((n) => [n, { type: "string" }]));
const oa = ({ item = ["id", "nome"], variacao = ["variacao"], embalagem = ["sigla"] } = {}) => ({
  components: { schemas: { CampoItem: { properties: props(...item) }, CampoVariacao: { properties: props(...variacao) }, CampoEmbalagem: { properties: props(...embalagem) } } },
});
const entrada = ({ item = ["id", "nome"], variacao = ["variacao"], embalagem = ["sigla"] } = {}) => ({ CampoItem: item, CampoVariacao: variacao, CampoEmbalagem: embalagem });

test("campos reais saem ordenados, e schema ausente vira lista vazia", () => {
  assert.deepEqual(camposReais(oa({ item: ["nome", "id"] })), entrada());
  assert.deepEqual(camposReais({ components: { schemas: {} } }), { CampoItem: [], CampoVariacao: [], CampoEmbalagem: [] });
});

test("o número vem da constante exportada de catalogo.ts", () => {
  assert.equal(numeroAtual("export const ESQUEMA_CATALOGO = 3;"), 3);
  assert.equal(numeroAtual("// ESQUEMA_CATALOGO = 9\nexport const ESQUEMA_CATALOGO=12;"), 12);
  assert.equal(numeroAtual("const OUTRO = 1;"), null);
});

test("campos iguais à entrada do número atual passam", () => {
  assert.deepEqual(analisar(oa(), { 1: entrada({ item: ["id"] }), 2: entrada() }, 2), { erros: [], avisos: [] });
});

test("campo novo sem subir o número reprova e diz o que fazer", () => {
  const { erros } = analisar(oa({ item: ["id", "nome", "sem_saldo_ok"] }), { 2: entrada() }, 2);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /CampoItem ganhou sem_saldo_ok/);
  assert.match(erros[0], /Suba ESQUEMA_CATALOGO/);
  assert.match(erros[0], /entrada 3/);
});

test("campo removido sem subir o número também reprova", () => {
  const { erros } = analisar(oa({ embalagem: [] }), { 2: entrada() }, 2);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /CampoEmbalagem perdeu sigla/);
});

test("número subido com a entrada nova passa", () => {
  const novo = { item: ["id", "nome", "preco_promo"] };
  assert.deepEqual(analisar(oa(novo), { 2: entrada(), 3: entrada(novo) }, 3), { erros: [], avisos: [] });
});

test("número subido sem entrada reprova", () => {
  const { erros } = analisar(oa(), { 2: entrada() }, 3);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /não tem a entrada «3»/);
});

test("número subido sem mudar campo nenhum (entrada igual à anterior) reprova", () => {
  const { erros } = analisar(oa(), { 2: entrada(), 3: entrada() }, 3);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /«3» de esquema-catalogo.json é igual à «2»/);
});

test("entrada acima do número atual reprova (a entrada veio sem subir o número)", () => {
  const { erros } = analisar(oa(), { 2: entrada(), 3: entrada({ item: ["id"] }) }, 2);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /entrada «3», acima do ESQUEMA_CATALOGO \(2\)/);
});

test("entrada igual à anterior só passa com o motivo do resync escrito (CAMPO-01)", () => {
  assert.deepEqual(analisar(oa(), { 2: entrada(), 3: { ...entrada(), _resync: "a regra de quem recebe o item mudou" } }, 3), { erros: [], avisos: [] });
  assert.match(analisar(oa(), { 2: entrada(), 3: { ...entrada(), _resync: " " } }, 3).erros[0], /é igual à «2»/);
  assert.match(analisar(oa(), { 2: entrada(), 3: entrada() }, 3).erros[0], /é igual à «2»/);
  // o motivo não esconde campo novo, nem conta como campo na entrada seguinte
  assert.match(analisar(oa({ item: ["id", "nome", "x"] }), { 2: entrada(), 3: { ...entrada(), _resync: "motivo" } }, 3).erros[0], /CampoItem ganhou x/);
  assert.match(analisar(oa(), { 3: { ...entrada(), _resync: "motivo" }, 4: entrada() }, 4).erros[0], /é igual à «3»/);
});

test("sem a constante em catalogo.ts reprova", () => {
  assert.match(analisar(oa(), {}, null).erros[0], /não achei/);
});

// Um objeto aninhado que o cache guarda (`precos` de CampoItem/CampoVariacao): o campo novo ali também pede subir o número.
const comPreco = (campos, extra = {}) => {
  const o = oa(extra);
  o.components.schemas.CampoItem.properties.precos = { type: "array", items: { $ref: "#/components/schemas/PrecoTabelaVenda" } };
  o.components.schemas.PrecoTabelaVenda = { properties: props(...campos) };
  return o;
};
const comPrecoEntrada = (campos) => ({ ...entrada({ item: ["id", "nome", "precos"] }), PrecoTabelaVenda: campos });

test("schema alcançado por $ref entra nos campos reais, depois dos 3 e em ordem alfabética", () => {
  assert.deepEqual(camposReais(comPreco(["valor", "nome"])), comPrecoEntrada(["nome", "valor"]));
});

test("campo novo num objeto aninhado sem subir o número reprova", () => {
  const { erros } = analisar(comPreco(["nome", "valor", "validade"]), { 2: comPrecoEntrada(["nome", "valor"]) }, 2);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /PrecoTabelaVenda ganhou validade/);
  assert.match(erros[0], /entrada 3/);
});

test("o mesmo campo aninhado, com o número subido e a entrada nova, passa", () => {
  const campos = ["nome", "validade", "valor"];
  assert.deepEqual(analisar(comPreco(campos), { 2: comPrecoEntrada(["nome", "valor"]), 3: comPrecoEntrada(campos) }, 3), { erros: [], avisos: [] });
});

test("objeto aninhado que passa a ser referenciado (ou deixa de ser) reprova sem entrada nova", () => {
  assert.match(analisar(comPreco(["nome"]), { 2: entrada({ item: ["id", "nome", "precos"] }) }, 2).erros[0], /PrecoTabelaVenda entrou no catálogo/);
  assert.match(analisar(oa({ item: ["id", "nome", "precos"] }), { 2: comPrecoEntrada(["nome"]) }, 2).erros[0], /PrecoTabelaVenda saiu do catálogo/);
});

test("a ordem das chaves do JSON não importa", () => {
  const e = comPrecoEntrada(["nome"]);
  const embaralhada = { PrecoTabelaVenda: e.PrecoTabelaVenda, CampoEmbalagem: e.CampoEmbalagem, CampoVariacao: e.CampoVariacao, CampoItem: e.CampoItem };
  assert.deepEqual(analisar(comPreco(["nome"]), { 2: embaralhada }, 2), { erros: [], avisos: [] });
});

test("referência circular não trava e a profundidade é limitada", () => {
  const o = oa();
  o.components.schemas.CampoItem.properties.filho = { $ref: "#/components/schemas/CampoItem" };
  assert.deepEqual(camposReais(o).CampoItem, ["filho", "id", "nome"]);
  const cadeia = oa();
  for (let i = 0; i < 9; i++) cadeia.components.schemas[`N${i}`] = { properties: { ...props("x"), ...(i < 8 ? { prox: { $ref: `#/components/schemas/N${i + 1}` } } : {}) } };
  cadeia.components.schemas.CampoItem.properties.n = { $ref: "#/components/schemas/N0" };
  const achados = Object.keys(camposReais(cadeia)).filter((k) => k.startsWith("N"));
  assert.equal(achados.length, 5);
});

function raiz(openapi, esquemas, numero) {
  const r = mkdtempSync(join(tmpdir(), "esquema-catalogo-"));
  mkdirSync(join(r, "packages", "api-client"), { recursive: true });
  mkdirSync(join(r, "apps", "web", "src", "lib", "offline"), { recursive: true });
  writeFileSync(join(r, "packages", "api-client", "openapi.json"), JSON.stringify(openapi));
  writeFileSync(join(r, "apps", "web", "src", "lib", "offline", "esquema-catalogo.json"), JSON.stringify(esquemas));
  writeFileSync(join(r, "apps", "web", "src", "lib", "offline", "catalogo.ts"), `export const ESQUEMA_CATALOGO = ${numero};\n`);
  return r;
}

test("verificar lê o openapi.json, o JSON e o catalogo.ts do repositório", () => {
  assert.deepEqual(verificar(raiz(oa(), { 2: entrada() }, 2)), { erros: [], avisos: [] });
  assert.equal(verificar(raiz(oa({ item: ["id", "x"] }), { 2: entrada() }, 2)).erros.length, 1);
});

test("o repositório passa na guarda", () => {
  const { erros } = verificar(join(fileURLToPath(import.meta.url), "..", ".."));
  assert.deepEqual(erros, []);
});
