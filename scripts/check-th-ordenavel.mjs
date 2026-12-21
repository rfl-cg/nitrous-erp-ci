#!/usr/bin/env node
// Guarda do A11Y-20: cabeçalho de coluna ordenável só pelo mouse. `<th onClick>` não recebe foco, não responde a Enter/Espaço e
// não diz ao leitor de tela qual coluna está ordenada (`aria-sort`). Use `ThOrdenavel` de apps/web/src/ui/ui.tsx: um `<button>` dentro
// do `<th scope="col" aria-sort>`. Sem teto e sem exceção: qualquer `<th …onClick…>` em apps/web/src reprova (o `.test.*` fica fora).
// Reaproveita o leitor de tag do check-th-vazio (`lerTag`: o `>` dentro de `{…}` ou de aspas não fecha a tag) e o varredor.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { arquivosDe, tira } from "./lib/varredor.mjs";
import { lerTag } from "./check-th-vazio.mjs";

const PASTA = "apps/web/src";
const ABRE = /<th(?=[\s/>])/g; // `<th` (e não `<thead`)
const CLIQUE = /\bonClick\s*=/;

/** `<th>` com `onClick`: [{ linha, trecho }]. `fonte` é o texto do arquivo; comentários e textos entre aspas não contam como código. */
export function analisar(fonte) {
  const limpo = tira(fonte, { semTextos: true });
  const orig = fonte.split("\n");
  const achados = [];
  for (const m of limpo.matchAll(ABRE)) {
    const tag = lerTag(limpo, m.index + 3);
    if (!CLIQUE.test(tag.atributos)) continue;
    const linha = limpo.slice(0, m.index).split("\n").length;
    achados.push({ linha, trecho: orig[linha - 1].trim().slice(0, 140) });
  }
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const erros = [];
  for (const arq of arquivosDe(join(raiz, PASTA), { excluir: /\.d\.ts$|\.test\.tsx?$/ })) {
    const rel = relative(raiz, arq).replaceAll("\\", "/");
    for (const x of analisar(readFileSync(arq, "utf8"))) erros.push(`${rel}:${x.linha} ${x.trecho}`);
  }
  if (erros.length) {
    console.error(`check-th-ordenavel: ${erros.length} <th onClick> (só o mouse alcança). Use ThOrdenavel de apps/web/src/ui/ui.tsx.\n  ${erros.join("\n  ")}`);
    process.exit(1);
  }
  console.log("check-th-ordenavel: ok (nenhum <th onClick>; coluna ordenável é ThOrdenavel)");
}
