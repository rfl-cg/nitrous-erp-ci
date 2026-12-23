#!/usr/bin/env node
// Guarda do SEG-37 (o irmão do check-teto-texto, que cuida dos textos): toda lista que a API recebe tem tamanho máximo. Lê o
// packages/api-client/openapi.json COMMITADO (o `pnpm gen:api` o regenera) e reprova todo `type: array` de ENTRADA sem `maxItems`:
// um corpo chega a 1 MB, e uma lista sem teto aceita 200 mil ids, 100 mil parcelas ou 50 mil contatos, que viram um `IN (…)`
// gigante, um laço de gravações ou uma ficha que não abre. Entrada é todo schema alcançável de um `requestBody` (o mesmo
// `schemasDeEntrada` do check-teto-texto) e todo parâmetro de consulta ou de cabeçalho do tipo lista.
// Não contam: o que é só de leitura (`readOnly`, o Huma ignora na entrada).
// Como consertar: ponha `maxItems:"N"` na tag do campo Go, com o N de uma constante de api/internal/platform/texto/limites.go (o
// TestLimitesDasListasIguaisAsConstantes confere que o número mora só ali), confira o tamanho no service com texto.CabeLista (o MCP
// e a importação não leem a tag) e rode `pnpm gen:api`.
// Caso especial de verdade (lista de resposta que o cliente devolve inteira, por exemplo) fica no teto de
// scripts/check-teto-listas.teto.json: schema -> { max, motivo }. O teto só desce.
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { schemasDeEntrada } from "./check-teto-texto.mjs";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";

/** Listas sem maxItems dentro de um schema (propriedades, itens, mapas e composições inline): ["caminho", …]. */
function listasSemTeto(sc, caminho, achadas) {
  if (!sc || typeof sc !== "object" || sc.$ref || sc.readOnly) return;
  if (sc.type === "array" && sc.maxItems == null) achadas.push(caminho);
  if (sc.items) listasSemTeto(sc.items, `${caminho}[]`, achadas);
  if (sc.additionalProperties && typeof sc.additionalProperties === "object") listasSemTeto(sc.additionalProperties, `${caminho}{}`, achadas);
  for (const k of ["allOf", "anyOf", "oneOf"]) (sc[k] ?? []).forEach((x) => listasSemTeto(x, caminho, achadas));
  for (const [campo, v] of Object.entries(sc.properties ?? {})) listasSemTeto(v, `${caminho}.${campo}`, achadas);
}

/** Listas de entrada sem maxItems: { schema: ["schema.campo", …] }. Os parâmetros de consulta entram em «consulta». */
export function analisar(openapi) {
  const S = openapi.components?.schemas ?? {};
  const uso = {};
  for (const nome of schemasDeEntrada(openapi)) {
    const achadas = [];
    for (const [campo, v] of Object.entries(S[nome]?.properties ?? {})) listasSemTeto(v, `${nome}.${campo}`, achadas);
    if (achadas.length) uso[nome] = achadas;
  }
  const consulta = [];
  for (const [caminho, item] of Object.entries(openapi.paths ?? {})) {
    for (const [metodo, op] of Object.entries(item)) {
      for (const p of op?.parameters ?? []) {
        if (p.in !== "path") listasSemTeto(p.schema, `${metodo.toUpperCase()} ${caminho} ${p.in}:${p.name}`, consulta);
      }
    }
  }
  if (consulta.length) uso.consulta = consulta;
  return uso;
}

/** Confere o OpenAPI commitado em `raiz`; devolve { erros, avisos }. */
export function verificar(raiz, teto = lerTeto(join(raiz, "scripts", "check-teto-listas.teto.json")), openapi = JSON.parse(readFileSync(join(raiz, "packages", "api-client", "openapi.json"), "utf8"))) {
  return compararComTeto(analisar(openapi), teto, {
    novo: (s, l) => `${s}: ${l.length} lista(s) de entrada sem maxItems (${l.join(", ")}). Ponha maxItems:"N" na tag do campo Go, com o N de uma constante de platform/texto/limites.go, confira no service com texto.CabeLista e rode pnpm gen:api; só lista que o cliente devolve inteira entra no teto, com motivo.`,
    acima: (s, l, max) => `${s}: ${l.length} lista(s) de entrada sem maxItems, o teto é ${max} (${l.join(", ")}). Ponha maxItems:"N" na tag do campo Go e rode pnpm gen:api.`,
    abaixo: (s, l, max) => `${s}: ${l.length} lista(s) sem maxItems, o teto é ${max}; baixe o teto em scripts/check-teto-listas.teto.json.`,
    sumiu: (s) => `${s}: já tem maxItems em toda lista de entrada; tire do teto em scripts/check-teto-listas.teto.json.`,
  });
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const resultado = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (imprimir(resultado)) process.exit(1);
  console.log("check-teto-listas: ok (toda lista de entrada tem maxItems)");
}
