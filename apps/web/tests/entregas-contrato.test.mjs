import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { lerOpenApi, operacao, violacoes } from "./contrato-openapi.mjs";
import { carregar } from "./offline-ambiente.mjs";

// TEST-95: o corpo que o aparelho sobe (`corpoDe`, `lib/offline/entregas-regras.ts`) é conferido contra o OpenAPI do servidor
// (`packages/api-client/openapi.json`, commitado e sem rede). Os corpos caem em schemas com `additionalProperties: false`: uma ação nova ou um campo
// renomeado no Go passa no `tsc` do aparelho e só falharia na rua. Aqui falha no teste.
// Substitui a comparação do TEST-93 (que lia só nomes e `required` do `schema.d.ts`): esta vê também enum, tamanhos, faixas e tipos.
// O comparador (`contrato-openapi.mjs`) é o chão comum; ele mesmo é testado no fim.

const { corpoDe, FORMAS_RECEBIMENTO } = await carregar("lib/offline/entregas-regras.ts");

const PONTO = { em: "2026-12-10T11:30:00.000Z", lat: -12.97, lng: -38.5, precisao_m: 12 };
const BORDA = { em: "2026-12-10T11:30:00.000Z", lat: 90, lng: -180, precisao_m: 0 };
const outra = { ...PONTO, lat: -90, lng: 180 };
const rep = (n) => "x".repeat(n);
const ids = (n) => Array.from({ length: n }, (_, i) => `p${i}`);

/** `[nome, ação, schema esperado]`: uma ação de exemplo de cada tipo de `Acao` (a `entregar` com e sem recebimento) e os de borda. */
const NORMAIS = [
  ["separar", { tipo: "separar", itens: [{ id: "i-a", separado: 2.5 }, { id: "i-b", separado: 0 }] }, "SeparacaoEntregaInput"],
  ["papel", { tipo: "papel" }, "SeparacaoEntregaInput"],
  ["sair", { tipo: "sair" }, undefined],
  ["rota", { tipo: "rota", paradas: ["c", "a", "b"] }, "RotaEntregaInput"],
  ["chegou", { tipo: "chegou", parada: "p1", ponto: PONTO }, "PontoEntregaInput"],
  ["chegou sem GPS", { tipo: "chegou", parada: "p1", ponto: {} }, "PontoEntregaInput"],
  ["adiar", { tipo: "adiar", parada: "p1", motivo: "cliente pediu para depois", ponto: PONTO }, "AdiarEntregaInput"],
  ["adiar sem motivo", { tipo: "adiar", parada: "p1", ponto: PONTO }, "AdiarEntregaInput"],
  ["nao-entregue tentar_hoje", { tipo: "nao-entregue", parada: "p1", motivo: "loja fechada", depois: "tentar_hoje", ponto: PONTO }, "NaoEntregueEntregaInput"],
  ["nao-entregue voltar com foto", { tipo: "nao-entregue", parada: "p1", motivo: "recusou", depois: "voltar", foto: "data:image/jpeg;base64,xx", ponto: PONTO }, "NaoEntregueEntregaInput"],
  ["entregar sem recebimento", { tipo: "entregar", parada: "p1", recebeu_nome: "Maria", ponto: PONTO }, "EntregarParadaInput"],
  ["entregar com recebimento", { tipo: "entregar", parada: "p1", recebeu_nome: "Maria", foto: "f", assinatura: "s", forma: "pix", valor: "10", ponto: PONTO }, "EntregarParadaInput"],
];
const FORMAS = FORMAS_RECEBIMENTO.map(([valor]) => valor); // DUP-245: o que as telas oferecem; o teste abaixo confere com o enum do servidor
/** Os limites do schema que o aparelho ainda pode respeitar: o que passa do limite o servidor recusa (422), então o limite em si tem de passar. */
const BORDAS = [
  ["separar com 2000 itens", { tipo: "separar", itens: Array.from({ length: 2000 }, (_, i) => ({ id: `i${i}`, separado: 1 })) }, "SeparacaoEntregaInput"],
  ["rota com 1 parada", { tipo: "rota", paradas: ["a"] }, "RotaEntregaInput"],
  ["rota com 100 paradas", { tipo: "rota", paradas: ids(100) }, "RotaEntregaInput"],
  ["chegou no limite do GPS", { tipo: "chegou", parada: "p1", ponto: BORDA }, "PontoEntregaInput"],
  ["chegou no outro limite do GPS", { tipo: "chegou", parada: "p1", ponto: outra }, "PontoEntregaInput"],
  ["adiar com motivo de 200", { tipo: "adiar", parada: "p1", motivo: rep(200), ponto: PONTO }, "AdiarEntregaInput"],
  ["nao-entregue com motivo de 1", { tipo: "nao-entregue", parada: "p1", motivo: "x", depois: "voltar", ponto: PONTO }, "NaoEntregueEntregaInput"],
  ["nao-entregue com motivo de 200 e foto de 4 000 000", { tipo: "nao-entregue", parada: "p1", motivo: rep(200), depois: "tentar_hoje", foto: rep(4_000_000), ponto: PONTO }, "NaoEntregueEntregaInput"],
  ["entregar com nome de 1", { tipo: "entregar", parada: "p1", recebeu_nome: "M", ponto: PONTO }, "EntregarParadaInput"],
  ["entregar com nome de 120, foto de 4 000 000 e assinatura de 360 000", { tipo: "entregar", parada: "p1", recebeu_nome: rep(120), foto: rep(4_000_000), assinatura: rep(360_000), forma: "dinheiro", valor: "0.01", ponto: BORDA }, "EntregarParadaInput"],
  ...FORMAS.map((f) => [`entregar com forma «${f}»`, { tipo: "entregar", parada: "p1", recebeu_nome: "Maria", forma: f, ponto: PONTO }, "EntregarParadaInput"]),
];

const api = lerOpenApi();
const ROTA = (sufixo) => `/entregas/{id}${sufixo.replace(/\/paradas\/[^/]+/, "/paradas/{parada_id}")}`;
/** O que de fato vai pela rede: `JSON.stringify` do corpo (some o `undefined`, como em `enviarEntrega`). */
const naRede = (corpo) => (corpo === undefined ? undefined : JSON.parse(JSON.stringify(corpo)));

function conferir(nome, acao, schema) {
  const r = corpoDe(acao);
  const rota = ROTA(r.sufixo);
  const op = operacao(api, r.metodo, rota);
  assert.ok(op, `${nome}: ${r.metodo} ${rota} não existe no openapi.json`);
  if (!schema) {
    assert.equal(op.schema, undefined, `${nome}: o servidor espera corpo em ${r.metodo} ${rota}, mas o aparelho não manda`);
    assert.equal(r.corpo, undefined, `${nome}: sem corpo`);
    return;
  }
  assert.ok(op.schema, `${nome}: ${r.metodo} ${rota} não declara corpo no openapi.json`);
  assert.equal(op.op.requestBody.content["application/json"].schema.$ref, `#/components/schemas/${schema}`, `${nome}: schema de ${rota}`);
  assert.deepEqual(violacoes(api, op.op.requestBody.content["application/json"].schema, naRede(r.corpo)), [], `${nome}: ${r.metodo} ${rota} fora do contrato`);
}

test("corpoDe: toda ação de exemplo cai numa operação do OpenAPI e o corpo cumpre o schema (campos, required, enum, tipos, tamanhos, faixas)", () => {
  for (const [nome, acao, schema] of NORMAIS) conferir(nome, acao, schema);
});

test("corpoDe: os limites do schema (itens, paradas, textos, fotos, GPS e formas de recebimento) passam no contrato", () => {
  for (const [nome, acao, schema] of BORDAS) conferir(nome, acao, schema);
});

test("corpoDe: cada tipo de `Acao` declarado em entregas-regras.ts tem uma ação de exemplo (ação nova sem exemplo falha aqui)", () => {
  const fonte = readFileSync(new URL("../src/lib/offline/entregas-regras.ts", import.meta.url), "utf8");
  const bloco = fonte.slice(fonte.indexOf("export type Acao ="), fonte.indexOf("\n\n", fonte.indexOf("export type Acao =")));
  const tipos = [...bloco.matchAll(/tipo: "([a-z-]+)"/g)].map((m) => m[1]).sort();
  assert.ok(tipos.length >= 8, `achou ${tipos.length} tipos de Acao`);
  const cobertos = [...new Set([...NORMAIS, ...BORDAS].map(([, a]) => a.tipo))].sort();
  assert.deepEqual(cobertos, tipos);
});

test("corpoDe: o contrato guarda o que o aparelho assume (o corpo vai em JSON e as rotas são só as de entrega)", () => {
  for (const [nome, acao] of [...NORMAIS, ...BORDAS]) {
    const r = corpoDe(acao);
    const op = operacao(api, r.metodo, ROTA(r.sufixo));
    if (op.schema) assert.equal(op.obrigatorio, true, `${nome}: o corpo é obrigatório no servidor (o aparelho sempre manda um)`);
    assert.match(ROTA(r.sufixo), /^\/entregas\/\{id\}\//, nome);
  }
});

// ---------- o comparador pega o que deve pegar (senão um teste verde não prova nada) ----------

const RUIM = (schema, corpo) => violacoes(api, { $ref: `#/components/schemas/${schema}` }, corpo);
test("comparador: campo desconhecido, obrigatório faltando, enum, tamanhos, faixas, tipo e data são recusados", () => {
  assert.match(RUIM("RotaEntregaInput", { paradas: ["a"], extra: 1 }).join(), /extra: campo que o servidor não conhece/);
  assert.match(RUIM("RotaEntregaInput", {}).join(), /paradas: campo obrigatório falta/);
  assert.match(RUIM("RotaEntregaInput", { paradas: [] }).join(), /minItems 1/);
  assert.match(RUIM("RotaEntregaInput", { paradas: ids(101) }).join(), /maxItems 100/);
  assert.match(RUIM("RotaEntregaInput", { paradas: [3] }).join(), /esperava string e veio integer/);
  assert.match(RUIM("NaoEntregueEntregaInput", { motivo: "m", depois: "amanha" }).join(), /fora do enum/);
  assert.match(RUIM("NaoEntregueEntregaInput", { motivo: "", depois: "voltar" }).join(), /minLength 1/);
  assert.match(RUIM("AdiarEntregaInput", { motivo: rep(201) }).join(), /maxLength 200/);
  assert.match(RUIM("EntregarParadaInput", { recebeu_nome: "M", forma_recebimento: "boleto" }).join(), /fora do enum/);
  assert.deepEqual(RUIM("EntregarParadaInput", { recebeu_nome: "M", forma_recebimento: "" }), []); // «» é do enum
  assert.match(RUIM("PontoEntregaInput", { lat: 91 }).join(), /maximum 90/);
  assert.match(RUIM("PontoEntregaInput", { lng: -181 }).join(), /minimum -180/);
  assert.match(RUIM("PontoEntregaInput", { precisao_m: -1 }).join(), /minimum 0/);
  assert.match(RUIM("PontoEntregaInput", { lat: "1" }).join(), /esperava number e veio string/);
  assert.match(RUIM("PontoEntregaInput", { em: "ontem" }).join(), /não é date-time/);
  assert.match(RUIM("SeparacaoEntregaInput", { itens: [{ id: "i", separado: 1 }] }).join(), /itens\[0\]\.separado: esperava string e veio integer/);
  assert.match(RUIM("SeparacaoEntregaInput", { itens: [{ id: "i" }] }).join(), /itens\[0\]\.separado: campo obrigatório falta/);
  assert.match(RUIM("SeparacaoEntregaInput", { itens: Array.from({ length: 2001 }, () => ({ id: "i", separado: "1" })) }).join(), /maxItems 2000/);
  assert.match(RUIM("SeparacaoEntregaInput", { conferida_papel: "sim" }).join(), /esperava boolean e veio string/);
});

test("comparador: um vocabulário de schema que ele não entende falha em vez de passar calado", () => {
  assert.match(violacoes(api, { type: "string", pattern: "^a$" }, "b").join(), /«pattern», que o comparador ainda não entende/);
  assert.throws(() => violacoes(api, { $ref: "#/components/schemas/NaoExiste" }, {}), /NaoExiste não existe/);
});

test("FORMAS_RECEBIMENTO (DUP-245): as chaves são exatamente o enum forma_recebimento do EntregarParadaInput, sem o «» de «sem forma»", () => {
  const enumServidor = api.components.schemas.EntregarParadaInput.properties.forma_recebimento.enum;
  assert.deepEqual(enumServidor.filter(Boolean).sort(), [...FORMAS].sort());
  assert.equal(new Set(FORMAS).size, FORMAS.length, "sem forma repetida");
});
