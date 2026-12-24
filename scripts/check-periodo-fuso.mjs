#!/usr/bin/env node
// Guarda do ROB-152: o período inicial das listas sai de `periodoDoMes()` (apps/web/src/lib/datas.ts), que parte do dia de
// Brasília, o mesmo dos atalhos «Este mês»/«Mês passado». `mesDe(new Date())` usa os campos locais do aparelho e, na virada
// do mês, abre a lista em outro mês que o do atalho. Reprova `mesDe(new Date())` (e `mesDe(new Date(Date.now()))`) em apps/web/src.
// `mesDe(x)` com outro argumento (`const agora = new Date(); mesDe(agora)`) só vale onde o mês é o de um registro: lib/datas.ts e
// estoque/comum.tsx (`VazioPeriodo`, «Ver outubro»). Fora deles, `mesDe(` reprova. Caso especial leva `// periodo-fuso:ok motivo` na linha.
// Teto zero (scripts/lib/teto.mjs): não há arquivo de teto.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir } from "./lib/teto.mjs";
import { arquivosDe } from "./lib/varredor.mjs";

const COPIA = /\bmesDe\(\s*new Date\(\s*(?:Date\.now\(\)\s*)?\)\s*\)/;
const QUALQUER = /\bmesDe\(/;
const LIBERADOS = new Set(["apps/web/src/lib/datas.ts", "apps/web/src/pages/estoque/comum.tsx"]);
const OK = /\/\/\s*periodo-fuso:ok\s+\S/;

/** Ocorrências em um arquivo: [{ linha, trecho }]. */
export function analisar(fonte, rel = "") {
  const linhas = fonte.split("\n");
  const achados = [];
  linhas.forEach((l, i) => {
    const codigo = l.replace(/\/\/.*$/, "");
    if ((COPIA.test(codigo) || (QUALQUER.test(codigo) && !LIBERADOS.has(rel))) && !OK.test(l) && !(i > 0 && OK.test(linhas[i - 1]))) achados.push({ linha: i + 1, trecho: l.trim().slice(0, 140) });
  });
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const uso = {};
  for (const arq of arquivosDe(join(raiz, "apps/web/src"), { excluir: /\.test\./ })) {
    const rel = relative(raiz, arq);
    const a = analisar(readFileSync(arq, "utf8"), rel);
    if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} ${x.trecho}`);
  }
  const resultado = compararComTeto(uso, {}, {
    acima: (arq, l) => `${arq}: ${l.length} período inicial pelo fuso do aparelho. Use periodoDoMes() (apps/web/src/lib/datas.ts); se for caso especial, comente \`// periodo-fuso:ok motivo\`.\n  ${l.join("\n  ")}`,
    abaixo: () => "",
    sumiu: () => "",
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-periodo-fuso: ok (nenhum período inicial pelo fuso do aparelho)");
}
