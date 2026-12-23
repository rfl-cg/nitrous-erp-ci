#!/usr/bin/env node
// Guarda do A11Y-16/17: cabeçalho de coluna sem nome. `<th />`, `<th></th>` e `<th ...></th>` sem texto, `aria-label`,
// `aria-labelledby`, `aria-hidden` nem filho fazem o leitor de tela anunciar «cabeçalho em branco» (o axe não acusa:
// `empty-table-header` é «melhor prática» e o spec só liga as etiquetas wcag2a/aa). Use `ThAcoes` (coluna de ações,
// seleção, ordem; rótulo em `.sr-only`) ou `ThVazio` (coluna só de decoração) de apps/web/src/ui/ui.tsx.
// A11Y-18: também reprova o cabeçalho «visualmente vazio» (`&nbsp;`, `{" "}`, `{""}`, comentário JSX, `<></>`, `<span />`).
// Desde o A11Y-17 não há teto: qualquer `<th>` sem nome reprova (o teto por pasta, que só descia, chegou a zero e saiu).
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTA = "apps/web/src";
const ABRE = /<th(?=[\s/>])/g; // `<th` (e não `<thead`)
const NOMEADO = /\baria-(?:label|labelledby|hidden)\s*=/;
const ROTULO = /\baria-(?:label|labelledby)\s*=/; // num filho, `aria-hidden` não dá nome (só o esconde)
const INERTE = /<(?:span|div|i|b|em|strong|small|p)(?=[\s/>])/g; // elementos que, vazios, não dizem nada (componente `<Foo />` pode renderizar texto)
// Só espaço: `{" "}`, `{""}`, `{}` (o comentário `{/* c */}` chega aqui já em branco, por `tira`), `&nbsp;` e parentes, `<></>`.
const BRANCO = [/\{\s*(?:(["'`])\s*\1)?\s*\}/g, /&(?:nbsp|ensp|emsp|thinsp);|&#(?:160|8194|8195|8201|x[aA]0);/gi, /<>\s*<\/>/g];

/**
 * O conteúdo de um `<th>` não dá nome ao cabeçalho: só espaço, `&nbsp;`, `{" "}`, `{""}`, comentário JSX, fragmento `<></>` vazio ou
 * elemento simples sem filho e sem `aria-label` (`<span />`, `<span className="x"></span>`), em qualquer aninhamento (A11Y-18).
 */
function semNome(conteudo) {
  let c = conteudo;
  for (let antes = null; antes !== c; ) {
    antes = c;
    for (const re of BRANCO) c = c.replace(re, "");
    for (const m of c.matchAll(INERTE)) {
      const nome = m[0].slice(1);
      const tag = lerTag(c, m.index + m[0].length, nome);
      if (tag.fim !== null && tag.vazio && !ROTULO.test(tag.atributos)) {
        c = c.slice(0, m.index) + c.slice(tag.fimTudo);
        break;
      }
    }
  }
  return c.trim() === "";
}

/**
 * Lê os atributos de uma tag `<nome` a partir de `i` (logo depois do nome) e devolve onde ela fecha. O `>` dentro de `{…}` (`{a > b}`,
 * `=>`) ou de aspas não fecha a tag: o regex antigo (`[^>]*`) parava nele e deixava o `<th style={{ a: b > c }} />` passar.
 * `{ fim, vazio, atributos, fimTudo }`: `vazio` = auto-fechada (`/>`) ou, na forma aberta, com um `</nome>` adiante e nada dentro que dê
 * nome (`semNome`, A11Y-18); `fim` = null se a tag não fecha; `fimTudo` = logo depois do `</nome>` (ou de `/>`).
 */
export function lerTag(src, i, nome = "th") {
  let chaves = 0;
  let aspas = "";
  const ini = i;
  for (; i < src.length; i++) {
    const c = src[i];
    if (aspas) {
      if (c === "\\") i++;
      else if (c === aspas) aspas = "";
    } else if (c === '"' || c === "'" || c === "`") aspas = c;
    else if (c === "{") chaves++;
    else if (c === "}") chaves--;
    else if (chaves === 0 && c === ">") {
      const atributos = src.slice(ini, src[i - 1] === "/" ? i - 1 : i);
      if (src[i - 1] === "/") return { fim: i + 1, fimTudo: i + 1, vazio: true, atributos };
      const fecha = src.indexOf(`</${nome}`, i + 1);
      if (fecha < 0) return { fim: i + 1, fimTudo: i + 1, vazio: false, atributos };
      const fimTudo = src.indexOf(">", fecha) + 1;
      return { fim: i + 1, fimTudo, vazio: semNome(src.slice(i + 1, fecha)), atributos };
    }
  }
  return { fim: null, fimTudo: null, vazio: false, atributos: "" };
}

/** `<th>` sem nome: [{ linha, trecho }]. `fonte` é o texto do arquivo; comentários e textos entre aspas não contam como código. */
export function analisar(fonte) {
  const limpo = tira(fonte);
  const orig = fonte.split("\n");
  const achados = [];
  for (const m of limpo.matchAll(ABRE)) {
    const tag = lerTag(limpo, m.index + 3);
    if (!tag.vazio || NOMEADO.test(tag.atributos)) continue;
    const linha = limpo.slice(0, m.index).split("\n").length;
    achados.push({ linha, trecho: orig[linha - 1].trim().slice(0, 140) });
  }
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const erros = [];
  for (const arq of arquivosDe(join(raiz, PASTA), { excluir: /\.d\.ts$/ })) {
    const rel = relative(raiz, arq).replaceAll("\\", "/");
    for (const x of analisar(readFileSync(arq, "utf8"))) erros.push(`${rel}:${x.linha} ${x.trecho}`);
  }
  if (erros.length) {
    console.error(`check-th-vazio: ${erros.length} <th> sem nome. Use ThAcoes/ThVazio de apps/web/src/ui/ui.tsx.\n  ${erros.join("\n  ")}`);
    process.exit(1);
  }
  console.log("check-th-vazio: ok (todo <th> tem texto, aria-label ou aria-hidden, ou ThAcoes/ThVazio)");
}
