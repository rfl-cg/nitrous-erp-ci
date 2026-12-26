#!/usr/bin/env node
// Guarda do DUP-39: copiar para a área de transferência passa só por apps/web/src/lib/copiar.ts
// (`copiarTexto`, com o plano B para HTTP/rede local). `clipboard.writeText` direto em outro arquivo reprova.
// Caso especial de verdade fica no teto de scripts/check-copiar.teto.json: arquivo -> { max, motivo }. O teto só desce.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir, lerTeto } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTAS = ["apps/web/src", "apps/console/src"];
const IGNORADOS = ["apps/web/src/lib/copiar.ts"];
const PADRAO = /\bclipboard\s*\??\.\s*writeText\b/;

/** Linhas que chamam clipboard.writeText: [{ linha, trecho }]. */
export function analisar(fonte) {
  const orig = fonte.split("\n");
  const achados = [];
  tira(fonte).split("\n").forEach((l, i) => { if (PADRAO.test(l)) achados.push({ linha: i + 1, trecho: orig[i].trim().slice(0, 140) }); });
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const teto = lerTeto(join(raiz, "scripts", "check-copiar.teto.json"));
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
    novo: (arq, l) => `${arq}: ${l.length} chamada(s) direta(s) a clipboard.writeText. Use copiarTexto (apps/web/src/lib/copiar.ts).\n  ${l.join("\n  ")}`,
    acima: (arq, l, max) => `${arq}: ${l.length} chamada(s), o teto é ${max}. Use copiarTexto.\n  ${l.join("\n  ")}`,
    abaixo: (arq, l, max) => `${arq}: usa ${l.length}, o teto é ${max}; baixe o teto em scripts/check-copiar.teto.json.`,
    sumiu: (arq) => `${arq}: sem chamadas diretas; tire do teto em scripts/check-copiar.teto.json.`,
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-copiar: ok (clipboard.writeText só em lib/copiar.ts)");
}
