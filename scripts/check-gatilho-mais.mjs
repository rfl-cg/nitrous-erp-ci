#!/usr/bin/env node
// Guarda do DUP-215: o botão «Mais ações» do `Popover` (`<button ref={ref} className="btn ghost" onClick={toggle} ...>` com o ícone
// `DotsThree` logo depois) vive em `ui/GatilhoMais.tsx` (`trigger={gatilhoMais({ ... })}`). Reprova o botão escrito à mão (teto zero).
// Ficam de fora, por não casarem: o `icon-btn` por linha (classe própria e `aria-label` próprio), o «Editar ▾»/«Compartilhar ▾»
// (texto antes do ícone) e o `DotsThreeVertical`.
// Limite: um botão reescrito com outra classe, ou com o ícone dentro de outro elemento, passa sem ser visto; o revisor confere.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTA = "apps/web/src";
const RAIZ = join(dirname(fileURLToPath(import.meta.url)), "..");
const EXCECOES = {
  "apps/web/src/ui/GatilhoMais.tsx": "o próprio gatilho.",
};
// Abertura do botão (com `ref={ref}` e `onClick={toggle}`, classe `btn` ou `btn ghost`) seguida, só com espaço, do `<DotsThree`.
const PADRAO = /<button\b(?=[^>]*\bref=\{ref\})(?=[^>]*\bonClick=\{toggle\})(?=[^>]*\bclassName="btn(?: ghost)?")[^>]*>\s*<DotsThree\b/g;

/** Linhas (1-based) em que começa um botão «Mais ações» escrito à mão. */
export function achar(fonte) {
  const t = tira(fonte);
  return [...t.matchAll(PADRAO)].map((m) => t.slice(0, m.index).split("\n").length);
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const erros = [];
  for (const f of arquivosDe(join(RAIZ, PASTA), { excluir: /\.test\./ })) {
    const rel = relative(RAIZ, f).split("\\").join("/");
    if (rel in EXCECOES) continue;
    for (const l of achar(readFileSync(f, "utf8"))) {
      erros.push(`${rel}:${l}: use trigger={gatilhoMais({ ... })} (apps/web/src/ui/GatilhoMais.tsx) em vez de escrever o botão «Mais ações» à mão`);
    }
  }
  if (erros.length) {
    console.error(erros.join("\n"));
    process.exit(1);
  }
  console.log("check-gatilho-mais: nenhum botão «Mais ações» escrito à mão.");
}
