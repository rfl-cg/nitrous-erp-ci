import assert from "node:assert/strict";
import test from "node:test";
import { urlExportacao } from "../src/lib/urlExportacao.ts";

// DUP-240: a URL de exportação das listas de pessoas e de itens.
const sort = { campo: "nome", ordem: "asc" };

test("urlExportacao: sem filtros leva só formato, sort e order, nesta ordem", () => {
  assert.equal(urlExportacao("clientes", "csv", sort, {}), "/clientes/exportar?formato=csv&sort=nome&order=asc");
});

test("urlExportacao: filtros vazios não entram; os preenchidos, sim", () => {
  const url = urlExportacao("produtos", "xlsx", { campo: "preco", ordem: "desc" }, { q: "", ativo: "true", grupo_id: "", uf: "SP" });
  assert.equal(url, "/produtos/exportar?formato=xlsx&sort=preco&order=desc&ativo=true&uf=SP");
});

test("urlExportacao: `ignorar` tira o filtro que só existe na tela", () => {
  const url = urlExportacao("produtos", "csv", sort, { fornecedor_id: "f1", fornecedor_nome: "Acme" }, ["fornecedor_nome"]);
  assert.equal(url, "/produtos/exportar?formato=csv&sort=nome&order=asc&fornecedor_id=f1");
});

test("urlExportacao: valores com espaço e acento são codificados", () => {
  const url = urlExportacao("clientes", "csv", sort, { cidade: "São Paulo" });
  assert.equal(new URL(url, "http://x").searchParams.get("cidade"), "São Paulo");
});
