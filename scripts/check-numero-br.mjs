#!/usr/bin/env node
// Guarda do DUP-51: ler número digitado no formato brasileiro («1.234,5» -> 1234.5) passa só por
// packages/numeros (`parseNum`, `decimalApi`, `parseNumOuZero`) e apps/web/src/lib/numeros.ts (`apiNum`). Trocar a vírgula por ponto à mão
// (`replace(",", ".")`, com ou sem `replace(/\./g, "")` antes) reprova (DUP-51, ROB-16).
// Caso especial de verdade fica no teto de scripts/check-numero-br.teto.json: arquivo -> { max, motivo }. O teto só desce.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTAS = ["apps/web/src", "apps/console/src"];
const IGNORADOS = ["apps/web/src/lib/numeros.ts"];
// ROB-16: qualquer `.replace(",", ".")` (ou `replaceAll`) à mão reprova, com ou sem tirar o milhar antes: sem tirar o
// ponto, «1.234,5» vira «1.234.5»; tirando, é a cópia do `parseNum`. O texto entre aspas fica (só regex vira espaço).
const PADRAO = /\.replace(?:All)?\(\s*","\s*,\s*"\."\s*\)/;

/** Linhas que trocam a vírgula por ponto à mão: [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => { if (PADRAO.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) }); });
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const teto = lerTeto(join(raiz, "scripts", "check-numero-br.teto.json"));
  const uso = {};
  for (const pasta of PASTAS) {
    for (const arq of arquivosDe(join(raiz, pasta))) {
      const rel = relative(raiz, arq);
      if (IGNORADOS.includes(rel)) continue;
      const a = analisar(readFileSync(arq, "utf8"));
      if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} ${x.trecho}`);
    }
  }
  const resultado = compararComTeto(uso, teto, {
    novo: (arq, l) => `${arq}: ${l.length} leitura(s) própria(s) de número brasileiro. Use parseNum/parseNumOuZero de @nitrous/numeros (ou apiNum, em apps/web/src/lib/numeros.ts).\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} leitura(s), o teto é ${max}. Use parseNum/apiNum.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-numero-br.teto.json.`,
    sumiu: (arq) => `${arq}: sem leitura própria; tire do teto em scripts/check-numero-br.teto.json.`,
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-numero-br: ok (número brasileiro só por lib/numeros.ts)");
}
