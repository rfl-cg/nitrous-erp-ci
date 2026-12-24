// Testa o scripts/check-teto-texto.mjs com um OpenAPI de brinquedo. Rode: node --test scripts/check-teto-texto.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { analisar, schemasDeEntrada, verificar } from "./check-teto-texto.mjs";

const corpo = (ref) => ({ requestBody: { content: { "application/json": { schema: { $ref: `#/components/schemas/${ref}` } } } } });
const oa = (schemas, paths = { "/x": { post: corpo("Entrada") } }) => ({ paths, components: { schemas } });
const obj = (properties) => ({ type: "object", properties });

test("texto livre de entrada sem maxLength reprova; com maxLength passa", () => {
  const sem = oa({ Entrada: obj({ nome: { type: "string" }, logradouro: { type: "string" } }) });
  assert.deepEqual(analisar(sem), { Entrada: ["Entrada.nome", "Entrada.logradouro"] });
  const com = oa({ Entrada: obj({ nome: { type: "string", maxLength: 150 }, logradouro: { type: "string", maxLength: 120 } }) });
  assert.deepEqual(analisar(com), {});
});

test("só vale nome de texto livre do tipo string: número, lista e outros nomes passam", () => {
  const s = oa({ Entrada: obj({ numero: { type: "integer" }, nome: { type: "array", items: { type: "string" } }, codigo: { type: "string" }, id: { type: "string" } }) });
  assert.deepEqual(analisar(s), {});
});

test("enum, pattern, format, const e readOnly já limitam: passam", () => {
  const s = oa({ Entrada: obj({
    nome: { type: "string", readOnly: true }, email: { type: "string", format: "email" }, cidade: { type: "string", enum: ["A", "B"] },
    bairro: { type: "string", pattern: "^[a-z]+$" }, marca: { type: "string", const: "x" },
  }) });
  assert.deepEqual(analisar(s), {});
});

test("só schema de entrada conta: o que só aparece em resposta fica de fora", () => {
  const s = oa({ Entrada: obj({ nome: { type: "string", maxLength: 10 } }), Saida: obj({ nome: { type: "string" } }) },
    { "/x": { post: { ...corpo("Entrada"), responses: { 200: { content: { "application/json": { schema: { $ref: "#/components/schemas/Saida" } } } } } } } });
  assert.deepEqual([...schemasDeEntrada(s)], ["Entrada"]);
  assert.deepEqual(analisar(s), {});
});

test("o schema aninhado (objeto, lista, allOf) de uma entrada também é de entrada", () => {
  const s = oa({
    Entrada: obj({ enderecos: { type: "array", items: { $ref: "#/components/schemas/Endereco" } }, dono: { allOf: [{ $ref: "#/components/schemas/Dono" }] } }),
    Endereco: obj({ cidade: { type: "string" } }), Dono: obj({ site: { type: "string" } }),
  });
  assert.deepEqual(analisar(s), { Endereco: ["Endereco.cidade"], Dono: ["Dono.site"] });
});

test("referência circular não trava", () => {
  const s = oa({ Entrada: obj({ filho: { $ref: "#/components/schemas/Entrada" }, nome: { type: "string" } }) });
  assert.deepEqual(analisar(s), { Entrada: ["Entrada.nome"] });
});

function raiz(openapi, teto) {
  const r = mkdtempSync(join(tmpdir(), "teto-texto-"));
  mkdirSync(join(r, "packages", "api-client"), { recursive: true });
  mkdirSync(join(r, "scripts"), { recursive: true });
  writeFileSync(join(r, "packages", "api-client", "openapi.json"), JSON.stringify(openapi));
  if (teto) writeFileSync(join(r, "scripts", "check-teto-texto.teto.json"), JSON.stringify(teto));
  return r;
}

test("verificar lê o openapi.json commitado: campo novo sem teto é erro", () => {
  const r = raiz(oa({ Entrada: obj({ nome: { type: "string" } }) }));
  const { erros } = verificar(r);
  assert.equal(erros.length, 1);
  assert.match(erros[0], /Entrada: 1 texto\(s\) de entrada sem maxLength/);
});

test("o teto por schema libera o caso com motivo, avisa quando ele desce e quando sobra", () => {
  const aberto = oa({ Entrada: obj({ modelo: { type: "string" } }) });
  const teto = { Entrada: { max: 1, motivo: "nome do modelo, escolhido da lista" } };
  assert.deepEqual(verificar(raiz(aberto, teto)), { erros: [], avisos: [] });
  const fechado = oa({ Entrada: obj({ modelo: { type: "string", maxLength: 60 } }) });
  const { erros, avisos } = verificar(raiz(fechado, teto));
  assert.deepEqual(erros, []);
  assert.equal(avisos.length, 1);
  assert.match(avisos[0], /tire do teto/);
  const dois = oa({ Entrada: obj({ modelo: { type: "string" }, nome: { type: "string" } }) });
  assert.equal(verificar(raiz(dois, teto)).erros.length, 1);
});

test("o OpenAPI do repositório passa no guarda", () => {
  const { erros } = verificar(join(fileURLToPath(import.meta.url), "..", ".."));
  assert.deepEqual(erros, []);
});
