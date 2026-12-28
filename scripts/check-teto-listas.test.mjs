// Testa o scripts/check-teto-listas.mjs com um OpenAPI de brinquedo. Rode: node --test scripts/check-teto-listas.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { analisar, verificar } from "./check-teto-listas.mjs";

const corpo = (ref) => ({ requestBody: { content: { "application/json": { schema: { $ref: `#/components/schemas/${ref}` } } } } });
const oa = (schemas, paths = { "/x": { post: corpo("Entrada") } }) => ({ paths, components: { schemas } });
const obj = (properties) => ({ type: "object", properties });
const lista = (extra = {}) => ({ type: "array", items: { type: "string" }, ...extra });

test("lista de entrada sem maxItems reprova; com maxItems passa", () => {
  const sem = oa({ Entrada: obj({ ids: lista(), contatos: lista({ items: { $ref: "#/components/schemas/Contato" } }) }), Contato: obj({ nome: { type: "string" } }) });
  assert.deepEqual(analisar(sem), { Entrada: ["Entrada.ids", "Entrada.contatos"] });
  const com = oa({ Entrada: obj({ ids: lista({ maxItems: 1000 }), contatos: lista({ maxItems: 200 }) }) });
  assert.deepEqual(analisar(com), {});
});

test("só lista conta: texto, número e objeto passam", () => {
  const s = oa({ Entrada: obj({ nome: { type: "string" }, valor: { type: "integer" }, filho: { $ref: "#/components/schemas/Filho" } }), Filho: obj({ x: { type: "string" } }) });
  assert.deepEqual(analisar(s), {});
});

test("readOnly já fica de fora: o Huma ignora na entrada", () => {
  const s = oa({ Entrada: obj({ numeracoes: lista({ readOnly: true }) }) });
  assert.deepEqual(analisar(s), {});
});

test("só schema de entrada conta: a lista que só aparece em resposta fica de fora", () => {
  const s = oa({ Entrada: obj({ ids: lista({ maxItems: 10 }) }), Saida: obj({ itens: lista() }) },
    { "/x": { post: { ...corpo("Entrada"), responses: { 200: { content: { "application/json": { schema: { $ref: "#/components/schemas/Saida" } } } } } } } });
  assert.deepEqual(analisar(s), {});
});

test("lista aninhada (lista de listas, mapa de listas, allOf) e schema aninhado de uma entrada também contam", () => {
  const s = oa({
    Entrada: obj({
      matriz: lista({ maxItems: 5, items: lista() }),
      porLoja: { type: "object", additionalProperties: lista() },
      dono: { allOf: [{ $ref: "#/components/schemas/Dono" }] },
    }),
    Dono: obj({ tags: lista() }),
  });
  assert.deepEqual(analisar(s), { Entrada: ["Entrada.matriz[]", "Entrada.porLoja{}"], Dono: ["Dono.tags"] });
});

test("referência circular não trava", () => {
  const s = oa({ Entrada: obj({ filho: { $ref: "#/components/schemas/Entrada" }, ids: lista() }) });
  assert.deepEqual(analisar(s), { Entrada: ["Entrada.ids"] });
});

test("parâmetro de consulta ou de cabeçalho do tipo lista sem maxItems reprova; o de caminho não conta", () => {
  const s = oa({ Entrada: obj({}) }, {
    "/x": { get: { parameters: [
      { name: "loja_ids", in: "query", schema: lista() },
      { name: "ok", in: "query", schema: lista({ maxItems: 200 }) },
      { name: "id", in: "path", schema: lista() },
      { name: "q", in: "query", schema: { type: "string" } },
    ] } },
  });
  assert.deepEqual(analisar(s), { consulta: ["GET /x query:loja_ids"] });
});

function raiz(openapi, teto) {
  const r = mkdtempSync(join(tmpdir(), "teto-listas-"));
  mkdirSync(join(r, "packages", "api-client"), { recursive: true });
  mkdirSync(join(r, "scripts"), { recursive: true });
  writeFileSync(join(r, "packages", "api-client", "openapi.json"), JSON.stringify(openapi));
  if (teto) writeFileSync(join(r, "scripts", "check-teto-listas.teto.json"), JSON.stringify(teto));
  return r;
}

test("verificar lê o openapi.json commitado: lista nova sem teto é erro", () => {
  const r = raiz(oa({ Entrada: obj({ ids: lista() }) }));
  const { erros } = verificar(r);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /Entrada: 1 lista\(s\) de entrada sem maxItems/);
});

test("o teto por schema libera o caso com motivo, avisa quando ele desce e quando sobra", () => {
  const aberto = oa({ Entrada: obj({ itens: lista() }) });
  const teto = { Entrada: { max: 1, motivo: "a tela devolve a lista que recebeu, inteira" } };
  assert.deepEqual(verificar(raiz(aberto, teto)), { erros: [], avisos: [] });
  const fechado = oa({ Entrada: obj({ itens: lista({ maxItems: 50 }) }) });
  const { erros, avisos } = verificar(raiz(fechado, teto));
  assert.deepEqual(erros, []);
  assert.equal(avisos.length, 1);
  assert.match(avisos[0], /tire do teto/);
  const dois = oa({ Entrada: obj({ itens: lista(), ids: lista() }) });
  assert.equal(verificar(raiz(dois, teto)).erros.length, 1);
});

test("o OpenAPI do repositório passa no guarda", () => {
  const { erros } = verificar(join(fileURLToPath(import.meta.url), "..", ".."));
  assert.deepEqual(erros, []);
});
