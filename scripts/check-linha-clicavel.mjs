#!/usr/bin/env node
// Guarda do A11Y-03/A11Y-04: `<tr onClick=…>` sem `linhaClicavel(…)`, e `<li>`/`<div>` com onClick sem teclado, não abrem pelo teclado (WCAG 2.1.1) e reprovam.
// Linha clicável usa `<tr {...linhaClicavel(() => abrir(id))}>` (apps/web/src/ui/linhaClicavel.ts).
// Cobre `<tr` e `<motion.tr`. Limite: só vê `onClick=` escrito na própria tag; `<tr {...props}>` com o onClick vindo de um
// spread, ou um componente que embrulha o `<tr>`, passa sem ser visto (revise à mão).
// Lê o arquivo inteiro (a tag pode ocupar várias linhas). Sem teto: o ponto de partida é zero.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { arquivosDe } from "./lib/varredor.mjs";

// Só o web: o console do dono (apps/console) é outro app e já trata o teclado nas suas linhas.
const PASTAS = ["apps/web/src"];

/** Fim da tag aberta em `i` (o `>` fora de chaves e de strings). */
function fimDaTag(src, i) {
  let prof = 0;
  for (; i < src.length; i++) {
    const c = src[i];
    if (prof === 0 && (c === '"' || c === "'")) { for (i++; i < src.length && src[i] !== c; i++); continue; }
    if (c === "{") prof++;
    else if (c === "}") prof--;
    else if (c === ">" && prof === 0 && src[i - 1] !== "=") return i;
  }
  return src.length;
}

/**
 * Linhas (1-based) de `<tr … onClick=…>` sem `linhaClicavel(` e (A11Y-04) de `<li>`/`<div>` com `onClick` sem teclado.
 * `<li>`/`<div>` passa com `linhaClicavel(`, `tabIndex`, `onKeyDown`/`onKeyUp`, `role="button|link|…"`, `stopPropagation`
 * (fundo de diálogo: o Esc fecha) ou `data-sem-teclado="motivo"` (exceção justificada: há outro caminho pelo teclado).
 */
export function analisar(src) {
  const achados = [];
  const linha = (i) => src.slice(0, i).split("\n").length;
  for (const m of src.matchAll(/<(?:motion\.)?tr(?=[\s>])/g)) {
    const tag = src.slice(m.index, fimDaTag(src, m.index));
    if (/\bonClick=/.test(tag) && !/linhaClicavel\(/.test(tag)) achados.push(linha(m.index));
  }
  for (const m of src.matchAll(/<(?:motion\.)?(?:li|div)(?=[\s>])/g)) {
    const tag = src.slice(m.index, fimDaTag(src, m.index));
    if (!/\bonClick=/.test(tag)) continue;
    if (/linhaClicavel\(|\btabIndex=|\bonKey(?:Down|Up|Press)=|\brole=|stopPropagation|\bdata-sem-teclado=/.test(tag)) continue;
    achados.push(linha(m.index));
  }
  return achados.sort((a, b) => a - b);
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const ruins = [];
  for (const pasta of PASTAS) {
    let lista = [];
    try { lista = [...arquivosDe(join(raiz, pasta), { extensoes: /\.tsx$/, excluir: /\.test\./ })]; } catch { continue; }
    for (const f of lista) for (const l of analisar(readFileSync(f, "utf8"))) ruins.push(`${relative(raiz, f)}:${l}`);
  }
  if (ruins.length) {
    console.error("check-linha-clicavel: <tr>/<li>/<div> com onClick sem teclado (use linhaClicavel, <button>/<Link> ou data-sem-teclado=\"motivo\"):\n  " + ruins.join("\n  "));
    process.exit(1);
  }
  console.log("check-linha-clicavel: ok");
}
