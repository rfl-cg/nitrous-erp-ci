// TEST-95: o chão comum dos testes que comparam um corpo que o aparelho monta com o contrato do servidor (`packages/api-client/openapi.json`, gerado do Huma).
// Não é um teste (não termina em `.test.mjs`): só importado por eles (`entregas-contrato.test.mjs`; o Modo vendedor pode usar o mesmo depois).
//  1. `lerOpenApi()`: o JSON commitado do repositório, sem rede.
//  2. `operacao(api, metodo, caminho)`: a operação (ou `undefined`) e o schema do corpo dela, com o `$ref` resolvido.
//  3. `violacoes(api, schema, valor)`: a lista (vazia = ok) do que o valor desrespeita no schema. Cobre o que o Huma emite hoje:
//     `type`, `properties`, `required`, `additionalProperties: false`, `enum`, `minLength`/`maxLength`, `minItems`/`maxItems`, `minimum`/`maximum`,
//     `format: date-time` e `items`. Um vocabulário que ele passe a emitir e que não esteja aqui **falha** em vez de passar calado.
import { readFileSync } from "node:fs";

export const lerOpenApi = () => JSON.parse(readFileSync(new URL("../../../packages/api-client/openapi.json", import.meta.url), "utf8"));

const CONHECIDAS = new Set(["$ref", "$schema", "type", "properties", "required", "additionalProperties", "enum", "minLength", "maxLength", "minItems", "maxItems", "minimum", "maximum", "format", "items", "description", "title", "examples", "default", "readOnly", "deprecated"]);

/** Segue o `$ref` (`#/components/schemas/Nome`). */
export function resolver(api, schema) {
  if (!schema?.$ref) return schema;
  const nome = schema.$ref.replace("#/components/schemas/", "");
  const achado = api.components?.schemas?.[nome];
  if (!achado) throw new Error(`schema ${nome} não existe no openapi.json`);
  return achado;
}

/** A operação `metodo` (`"PUT"`) do `caminho` (`"/entregas/{id}/rota"`) e o schema do corpo JSON dela (`undefined` quando não tem corpo). */
export function operacao(api, metodo, caminho) {
  const op = api.paths?.[caminho]?.[metodo.toLowerCase()];
  if (!op) return undefined;
  const corpo = op.requestBody?.content?.["application/json"]?.schema;
  return { op, schema: corpo ? resolver(api, corpo) : undefined, obrigatorio: op.requestBody?.required === true };
}

const tipoDe = (v) => (v === null ? "null" : Array.isArray(v) ? "array" : Number.isInteger(v) ? "integer" : typeof v === "object" ? "object" : typeof v);
const confere = (tipo, v) => {
  const t = tipoDe(v);
  return tipo === "number" ? t === "number" || t === "integer" : tipo === t;
};

/** O que `valor` desrespeita em `schema`. Texto do tipo `corpo.itens[0].separado: maxLength 3 (veio 7)`. */
export function violacoes(api, schemaBruto, valor, onde = "corpo") {
  const s = resolver(api, schemaBruto);
  const achados = [];
  for (const k of Object.keys(s)) if (!CONHECIDAS.has(k)) achados.push(`${onde}: o schema usa «${k}», que o comparador ainda não entende (acrescente em contrato-openapi.mjs)`);
  if (s.type && !confere(s.type, valor)) return [...achados, `${onde}: esperava ${s.type} e veio ${tipoDe(valor)}`];
  if (s.enum && !s.enum.includes(valor)) achados.push(`${onde}: ${JSON.stringify(valor)} fora do enum ${JSON.stringify(s.enum)}`);
  if (typeof valor === "string") {
    if (s.minLength !== undefined && [...valor].length < s.minLength) achados.push(`${onde}: minLength ${s.minLength} (veio ${[...valor].length})`);
    if (s.maxLength !== undefined && [...valor].length > s.maxLength) achados.push(`${onde}: maxLength ${s.maxLength} (veio ${[...valor].length})`);
    if (s.format === "date-time" && !/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$/.test(valor)) achados.push(`${onde}: ${JSON.stringify(valor)} não é date-time (RFC 3339)`);
  }
  if (typeof valor === "number") {
    if (!Number.isFinite(valor)) achados.push(`${onde}: número não finito`);
    if (s.minimum !== undefined && valor < s.minimum) achados.push(`${onde}: minimum ${s.minimum} (veio ${valor})`);
    if (s.maximum !== undefined && valor > s.maximum) achados.push(`${onde}: maximum ${s.maximum} (veio ${valor})`);
  }
  if (Array.isArray(valor)) {
    if (s.minItems !== undefined && valor.length < s.minItems) achados.push(`${onde}: minItems ${s.minItems} (veio ${valor.length})`);
    if (s.maxItems !== undefined && valor.length > s.maxItems) achados.push(`${onde}: maxItems ${s.maxItems} (veio ${valor.length})`);
    if (s.items) valor.forEach((v, i) => achados.push(...violacoes(api, s.items, v, `${onde}[${i}]`)));
  }
  if (tipoDe(valor) === "object") {
    const props = s.properties ?? {};
    for (const k of s.required ?? []) if (!(k in valor)) achados.push(`${onde}.${k}: campo obrigatório falta`);
    for (const [k, v] of Object.entries(valor)) {
      if (props[k]) achados.push(...violacoes(api, props[k], v, `${onde}.${k}`));
      else if (s.additionalProperties === false) achados.push(`${onde}.${k}: campo que o servidor não conhece (additionalProperties: false)`);
    }
  }
  return achados;
}
