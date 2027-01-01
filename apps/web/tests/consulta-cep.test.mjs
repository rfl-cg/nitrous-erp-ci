import assert from "node:assert/strict";
import test from "node:test";
import { mesclarConsultaCEP, normalizarCEP } from "../src/lib/consulta-cep-mapa.ts";

// TD-02b: o mapeamento único da resposta do CEP que todas as telas de endereço usam.
const cep = { cep: "01001000", logradouro: "Praça da Sé", bairro: "Sé", complemento: "lado ímpar", cidade: "São Paulo", uf: "SP", codigo_ibge: "3550308" };
const empresa = { cnpj: "", email: "", telefone: "", cidade: "São Paulo", uf: "SP", codigo_municipio: "3550308", cnae: "", razao_social: "", fantasia: "" };

test("normaliza sem valores nulos e sem o código IBGE quando a API não acha", () => {
  const n = normalizarCEP({ cep: "01001000", logradouro: "Praça da Sé", bairro: "Sé", complemento: "", cidade: "São Paulo", uf: "SP" });
  assert.equal(n.codigo_ibge, "");
  assert.equal(n.complemento, "");
  assert.equal(normalizarCEP({ ...cep, codigo_ibge: undefined }).codigo_ibge, "");
  assert.equal(normalizarCEP(cep).codigo_ibge, "3550308");
});

test("mesclar sobrescreve o endereço e mantém o código do município da mesma cidade", () => {
  const m = mesclarConsultaCEP({ ...empresa, logradouro: "Antiga", complemento: "velho" }, cep);
  assert.equal(m.logradouro, "Praça da Sé");
  assert.equal(m.complemento, "lado ímpar");
  assert.equal(m.cep, "01001000");
  assert.equal(m.codigo_municipio, "3550308");
  assert.equal("codigo_ibge" in m, false);
});

test("trocar de cidade zera o código por padrão e usa o do CEP com codigoAoTrocarCidade «ibge»", () => {
  const outra = { ...empresa, cidade: "Salvador", uf: "BA" };
  assert.equal(mesclarConsultaCEP(outra, cep).codigo_municipio, "");
  assert.equal(mesclarConsultaCEP(outra, cep, { codigoAoTrocarCidade: "limpa" }).codigo_municipio, "");
  assert.equal(mesclarConsultaCEP(outra, cep, { codigoAoTrocarCidade: "ibge" }).codigo_municipio, "3550308");
  assert.equal(mesclarConsultaCEP(outra, cep, { codigoAoTrocarCidade: "ibge" }).cidade, "São Paulo");
});

test("cidade igual ignora caixa e espaços", () => {
  const m = mesclarConsultaCEP({ ...empresa, cidade: "  sao paulo " }, cep);
  assert.equal(m.codigo_municipio, "", "sem acento não é a mesma cidade");
  assert.equal(mesclarConsultaCEP({ ...empresa, cidade: " são paulo " }, cep).codigo_municipio, "3550308");
});

// ROB-101: o texto da falha da consulta de CEP (Funcionários e as telas de endereço) é um só.
test("msgFalhaCEP: só o 404 diz que o CEP não foi achado; o resto diz que não deu para buscar", async () => {
  const { ApiError } = await import("@nitrous/api-client");
  const { msgFalhaCEP } = await import("../src/lib/consulta-cep-mapa.ts");
  Object.defineProperty(globalThis, "navigator", { value: { onLine: true }, configurable: true });
  const { MSG_SEM_CONEXAO } = await import("../src/lib/erro.ts");
  const problema = (status, detail) => new ApiError(status, { type: "x", title: "t", status, detail });
  assert.equal(msgFalhaCEP(problema(404, "CEP inexistente")), "CEP não encontrado. Preencha o endereço.");
  assert.equal(msgFalhaCEP(problema(502, "Serviço de CEP fora do ar")), "Serviço de CEP fora do ar");
  assert.equal(msgFalhaCEP(new Error("falha")), "Não foi possível buscar o CEP. Tente novamente.");
  assert.equal(msgFalhaCEP(new TypeError("Failed to fetch")), MSG_SEM_CONEXAO); // sem rede: diz que é a conexão, não que o CEP não existe
});
