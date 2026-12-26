import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { mesclarConsultaCNPJ, normalizarReceita, titulo, tituloNome } from "../src/lib/consulta-cnpj-mapa.ts";

// TD-02: o mapeamento único da resposta da Receita que todas as telas de CNPJ usam.
const receita = {
  cnpj: "11222333000181",
  razao_social: "LUXUS COMERCIO DE ROUPAS LTDA",
  nome_fantasia: "",
  email: "contato@nitrous.test",
  telefone: "1133334444",
  cnae: "4781400",
  situacao: "ATIVA",
  endereco: { cep: "01001000", logradouro: "RUA DAS FLORES", numero: undefined, complemento: "", bairro: "CENTRO", cidade: "São Paulo", uf: "SP", codigo_ibge: "3550308" },
};

test("normaliza sem alterar o texto e sem valores nulos", () => {
  const n = normalizarReceita(receita);
  assert.equal(n.endereco.logradouro, "RUA DAS FLORES");
  assert.equal(n.endereco.numero, "");
  assert.equal(n.telefone, "1133334444");
  assert.equal(n.nome_fantasia, "");
  assert.equal(n.fantasia, "LUXUS COMERCIO DE ROUPAS LTDA", "sem fantasia, usa a razão social");
  assert.equal(n.alerta, false);
});

test("capitaliza e mascara o telefone quando pedido", () => {
  const n = normalizarReceita(receita, { titulo: tituloNome, mascararTelefone: true });
  assert.equal(n.telefone, "(11) 3333-4444");
  assert.equal(n.endereco.logradouro, "Rua Das Flores");
  assert.equal(n.endereco.bairro, "Centro");
  assert.equal(n.fantasia, "Luxus Comercio de Roupas Ltda");
  assert.equal(titulo("MARIA DA SILVA"), "Maria Da Silva");
  assert.equal(tituloNome("MARIA DA SILVA"), "Maria da Silva");
  // DUP-73b: espaço no começo não vira «undefined». DUP-82: e sai, como no Go (strings.Fields), sem o espaço da frente.
  assert.equal(tituloNome(" MARIA DA SILVA"), "Maria da Silva");
  assert.equal(tituloNome(""), "");
});

// DUP-82: a tabela de casos é a mesma que o teste Go de consultas.titulo lê: o título de nome do navegador e o do servidor
// seguem uma regra só (palavra de até 2 letras em minúscula, menos a primeira; espaços repetidos viram um).
test("tituloNome: tabela comum com o Go (api/internal/consultas/testdata/titulo.json)", () => {
  const caminho = new URL("../../../api/internal/consultas/testdata/titulo.json", import.meta.url);
  const casos = JSON.parse(readFileSync(caminho, "utf8"));
  assert.ok(casos.length >= 20, `tabela de casos curta demais: ${casos.length}`);
  for (const { entrada, saida } of casos) {
    assert.equal(tituloNome(entrada), saida, JSON.stringify(entrada));
  }
});

test("situação diferente de ATIVA vira alerta, em qualquer caixa", () => {
  assert.equal(normalizarReceita({ ...receita, situacao: "BAIXADA" }).alerta, true);
  assert.equal(normalizarReceita({ ...receita, situacao: "Ativa" }).alerta, false);
  assert.equal(normalizarReceita({ ...receita, situacao: "" }).alerta, false);
});

const loja = { cnpj: "", email: "", telefone: "", cidade: "São Paulo", uf: "SP", codigo_municipio: "3550308", cnae: "1111111", razao_social: "", fantasia: "" };

test("mesclar mantém e-mail e telefone já preenchidos e o código do município da mesma cidade", () => {
  const m = mesclarConsultaCNPJ({ ...loja, email: "meu@nitrous.test", telefone: "(71) 99999-0000" }, receita);
  assert.equal(m.email, "meu@nitrous.test");
  assert.equal(m.telefone, "(71) 99999-0000");
  assert.equal(m.codigo_municipio, "3550308");
  assert.equal(m.cnae, "4781400");
  assert.equal(m.numero, "");
  assert.equal("codigo_ibge" in m, false);
});

test("mesclar limpa o código do município quando a cidade muda", () => {
  assert.equal(mesclarConsultaCNPJ({ ...loja, cidade: "Salvador", uf: "BA" }, receita).codigo_municipio, "");
});
