#!/usr/bin/env node
// Guarda do SEG-36 (o seguimento do SEG-33 e do SEG-35): todo texto livre que a API recebe tem tamanho máximo. Lê o
// packages/api-client/openapi.json COMMITADO (o `pnpm gen:api` o regenera) e reprova todo `string` de ENTRADA, com nome de texto
// livre (nome, endereço, descrição, observação, e-mail, telefone…), sem `maxLength`: um corpo chega a 1 MB, e um campo sem teto
// aceita todo ele e estoura o layout da ficha, do DANFE e da etiqueta. Entrada é todo schema alcançável de um `requestBody`.
// Não contam: o que é só de leitura (`readOnly`), e o que já se limita por `enum`, `pattern`, `format` ou `const`.
// Como consertar: ponha `maxLength:"N"` na tag do campo Go, com o N de uma constante de api/internal/platform/texto/limites.go (o
// TestLimitesDasTagsIguaisAsConstantes confere que o número mora só ali) e rode `pnpm gen:api`.
// Caso especial de verdade (campo que não é texto livre, ou que outro valor já limita) fica no teto de
// scripts/check-teto-texto.teto.json: schema -> { max, motivo }. O teto só desce.
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";

// Nomes de campo que guardam texto livre. Campo novo com outro nome de texto livre entra aqui.
export const NOMES = new Set([
  "nome", "razao_social", "fantasia", "nome_fantasia", "apelido", "responsavel", "contato", "email", "copia_para", "telefone", "celular",
  "celular1", "celular2", "fax", "site", "observacao", "observacoes", "obs", "anotacao", "comentario", "motivo", "mensagem", "assunto",
  "corpo", "titulo", "texto", "descricao", "detalhe", "justificativa", "logradouro", "numero", "complemento", "bairro", "cidade",
  "endereco", "marca", "variacao", "rotulo", "codigo_barras", "cupom_codigo", "vale_codigo", "tipo_nome", "loja_nome", "modelo",
]);

const nomeDoRef = (r) => r.replace("#/components/schemas/", "");

/** Schemas alcançáveis de um requestBody (os de entrada). */
export function schemasDeEntrada(openapi) {
  const S = openapi.components?.schemas ?? {};
  const entrada = new Set();
  const visita = (sc) => {
    if (!sc || typeof sc !== "object") return;
    if (sc.$ref) {
      const n = nomeDoRef(sc.$ref);
      if (!entrada.has(n)) { entrada.add(n); visita(S[n]); }
      return;
    }
    for (const k of ["items", "additionalProperties"]) visita(sc[k]);
    for (const k of ["allOf", "anyOf", "oneOf"]) for (const x of sc[k] ?? []) visita(x);
    for (const p of Object.values(sc.properties ?? {})) visita(p);
  };
  for (const item of Object.values(openapi.paths ?? {})) {
    for (const op of Object.values(item)) {
      for (const m of Object.values(op?.requestBody?.content ?? {})) visita(m.schema);
    }
  }
  return entrada;
}

/** Campos de texto livre de entrada sem maxLength: { schema: ["schema.campo", …] }. */
export function analisar(openapi) {
  const S = openapi.components?.schemas ?? {};
  const uso = {};
  for (const nome of schemasDeEntrada(openapi)) {
    for (const [campo, v] of Object.entries(S[nome]?.properties ?? {})) {
      if (!NOMES.has(campo) || v.type !== "string" || v.readOnly) continue;
      if (v.enum || v.pattern || v.format || v.const !== undefined || v.maxLength != null) continue;
      (uso[nome] ??= []).push(`${nome}.${campo}`);
    }
  }
  return uso;
}

/** Confere o OpenAPI commitado em `raiz`; devolve { erros, avisos }. */
export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-teto-texto.teto.json")), openapi = JSON.parse(readFileSync(join(raiz, "packages", "api-client", "openapi.json"), "utf8"))) {
  return compararComTeto(analisar(openapi), teto, {
    novo: (s, l) => `${s}: ${l.length} texto(s) de entrada sem maxLength (${l.join(", ")}). Ponha maxLength:"N" na tag do campo Go, com o N de uma constante de platform/texto/limites.go, e rode pnpm gen:api; só um campo que não é texto livre entra no teto, com motivo.`,
    acima: (s, l, max) => `${s}: ${l.length} texto(s) de entrada sem maxLength, o teto é ${max} (${l.join(", ")}). Ponha maxLength:"N" na tag do campo Go e rode pnpm gen:api.`,
    abaixo: (s, l, max) => `${s}: ${l.length} texto(s) sem maxLength, o teto é ${max}; baixe o teto em scripts/check-teto-texto.teto.json.`,
    sumiu: (s) => `${s}: já tem maxLength em todo texto livre; tire do teto em scripts/check-teto-texto.teto.json.`,
  });
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const resultado = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(resultado)) process.exit(1);
  console.log("check-teto-texto: ok (todo texto livre de entrada tem maxLength)");
}
