#!/usr/bin/env node
// Guarda da linha de produto (Rafael, 26/12/2026; docs/DESIGN-UI.md §2): nunca «5×» nem «30 un × R$ 27,90». Cada número vai com o
// próprio título (apps/web/src/ui/LinhaProduto.tsx) e a embalagem se lê «caixa com 12». Reprova o sinal de vezes em texto das telas.
// Fora: medida (10 × 20 mm/cm, L×A×C) e os dois pontos da lista LIBERADOS, cada um com o motivo.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTA = "apps/web/src";
const VEZES = /×|&times;|\\u00[dD]7|&#215;|&#x[dD]7;/;
const MEDIDA = /\b(mm|cm)\b|L×A×C/;
export const LIBERADOS = {
  "apps/web/src/pages/fiscal/Danfe.tsx": "layout oficial do DANFE",
  "apps/web/src/pages/relatorios/Personalizados.tsx": "× é o operador que a pessoa digita na fórmula",
};

/** Ocorrências num arquivo: [{ linha, trecho }]. Comentário e medida não contam. */
export function analisar(fonte) {
  return tira(fonte)
    .split("\n")
    .flatMap((l, i) => (VEZES.test(l) && !MEDIDA.test(l) ? [{ linha: i + 1, trecho: l.trim().slice(0, 120) }] : []));
}

export function verificar(raiz) {
  const erros = [];
  for (const arq of arquivosDe(join(raiz, PASTA), { extensoes: /\.tsx?$/, excluir: /\.test\.|\.gen\./ })) {
    const rel = relative(raiz, arq).split("\\").join("/");
    if (LIBERADOS[rel]) continue;
    for (const a of analisar(readFileSync(arq, "utf8"))) erros.push(`${rel}:${a.linha}: ${a.trecho}`);
  }
  return erros;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const erros = verificar(join(dirname(fileURLToPath(import.meta.url)), ".."));
  if (erros.length) {
    console.error(`check-vezes: «×» em texto de tela (docs/DESIGN-UI.md §2, «Linha de produto»). Use colunas com título ou «com 12».\n  ${erros.join("\n  ")}`);
    process.exit(1);
  }
  console.log("check-vezes: ok (nenhum «×» fora de medida)");
}
