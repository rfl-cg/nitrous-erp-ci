#!/usr/bin/env node
// Guarda do A11Y-29: `role="radiogroup"` feito de botões não anda pelo teclado sozinho; a tag do grupo precisa do
// `{...radiosTeclado()}` de `apps/web/src/ui/useAbasTeclado.ts` (setas, Home, End e um só item no Tab).
// - O grupo de `<input type="radio">` fica de fora: o navegador já faz. Grupo cujas opções vêm de outro componente conta
//   como de botões (a guarda não tem como saber).
// - Comentário não conta (o `tira` do varredor); `.test.` fica de fora.
// Limite: não acha `role="radio"` solto, sem grupo, nem um `radiogroup` posto por variável; o revisor confere.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { arquivosDe, fechaChave, tira } from "./lib/varredor.mjs";

const PASTA = "apps/web/src";
const RAIZ = join(dirname(fileURLToPath(import.meta.url)), "..");

/** Posição do `>` que fecha a tag aberta em `ini` (pula `{…}` e textos, onde há `=>` e `>`); -1 se não fecha. */
function fimDaTag(t, ini) {
  for (let i = ini + 1; i < t.length; i++) {
    const c = t[i];
    if (c === "{") {
      i = fechaChave(t, i);
      if (i < 0) return -1;
    } else if (c === '"' || c === "'") {
      i = t.indexOf(c, i + 1);
      if (i < 0) return -1;
    } else if (c === ">") return i;
  }
  return -1;
}

/** O que há entre a abertura (`fim` = o `>` dela) e o `</nome>` correspondente. */
function miolo(t, nome, fim) {
  if (t[fim - 1] === "/") return "";
  const tags = new RegExp(`<(/?)${nome.replace(".", "\\.")}(?![\\w.-])`, "g");
  tags.lastIndex = fim + 1;
  let prof = 1;
  for (let m; (m = tags.exec(t)); ) {
    if (m[1]) {
      if (--prof === 0) return t.slice(fim + 1, m.index);
    } else {
      const f = fimDaTag(t, m.index);
      if (f >= 0 && t[f - 1] !== "/") prof++;
    }
  }
  return t.slice(fim + 1);
}

/** Linhas (1-based) dos grupos de botões sem o teclado. */
export function achar(fonte) {
  const t = tira(fonte);
  const linhas = [];
  for (const m of t.matchAll(/(?<![\w[-])role=\{?\s*["'`]radiogroup["'`]/g)) {
    // a tag que leva o atributo: o último `<nome` antes dele cuja abertura o alcança
    const ini = [...t.slice(0, m.index).matchAll(/<[A-Za-z][\w.-]*/g)].reverse().find((a) => fimDaTag(t, a.index) > m.index);
    if (!ini) continue;
    const fim = fimDaTag(t, ini.index);
    if (t.slice(ini.index, fim).includes("radiosTeclado(")) continue;
    const dentro = miolo(t, ini[0].slice(1), fim);
    if (/\btype=["']radio["']/.test(dentro) && !/\brole=["']radio["']/.test(dentro)) continue;
    linhas.push(t.slice(0, m.index).split("\n").length);
  }
  return linhas;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const erros = [];
  for (const f of arquivosDe(join(RAIZ, PASTA), { excluir: /\.test\./ })) {
    const rel = relative(RAIZ, f).split("\\").join("/");
    for (const l of achar(readFileSync(f, "utf8"))) {
      erros.push(`${rel}:${l}: role="radiogroup" de botões sem teclado: ponha {...radiosTeclado()} (apps/web/src/ui/useAbasTeclado.ts) na tag do grupo`);
    }
  }
  if (erros.length) {
    console.error(erros.join("\n"));
    process.exit(1);
  }
  console.log("check-radios-teclado: todo grupo de opção feito de botões responde ao teclado.");
}
