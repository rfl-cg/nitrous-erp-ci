#!/usr/bin/env node
// Guarda do UX-34: o tipo do campo vem do `kind` de `Input` (ou de `InputInteiro`/`InputDecimal`), nunca de `type="number"` cru.
// docs/modulos/mobile.md §3.5: `type="number"` deixa a roda do mouse mudar o valor, guarda número e não texto (apagar vira «0») e
// abre o teclado errado no celular. Reprova, em apps/web/src fora de ui/ (onde mora a implementação dos campos):
//   1. `<Input|input ... type="number">`: use `InputInteiro` (ui/ui.tsx) ou `Input kind="decimal"` / `InputDecimal` (ui/InputDecimal.tsx);
//   2. `<Input|input ... type="email">` ou `type="tel"` sem `kind`: acrescente `kind="email"` / `kind="telefone"` (teclado, `enterKeyHint`).
// Teto zero. Caso especial de verdade entra em EXCECOES (arquivo -> motivo): uma linha com o motivo, e o revisor confere.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTA = "apps/web/src";
const IGNORADOS = "apps/web/src/ui/";
export const EXCECOES = {};

// Fim da marcação de abertura que começa em `ini` (depois do nome): o primeiro `>` fora de `{...}` e de aspas.
function fimDaTag(src, ini) {
  let prof = 0;
  for (let i = ini; i < src.length; i++) {
    const c = src[i];
    if (c === "{") prof++;
    else if (c === "}") prof--;
    else if (prof === 0 && (c === '"' || c === "'")) i = src.indexOf(c, i + 1) < 0 ? src.length : src.indexOf(c, i + 1);
    else if (prof === 0 && c === ">") return i;
  }
  return src.length;
}

/** Problemas do arquivo: [{ linha, motivo }]. Comentários não contam; `kind` presente e o texto fora da marcação também não. */
export function analisar(fonte) {
  const src = tira(fonte);
  const achados = [];
  for (const m of src.matchAll(/<[Ii]nput(?=[\s/>])/g)) {
    const tag = src.slice(m.index, fimDaTag(src, m.index + m[0].length) + 1);
    const linha = src.slice(0, m.index).split("\n").length;
    const tipo = /\btype=(?:"([^"]*)"|'([^']*)')/.exec(tag);
    const t = tipo?.[1] ?? tipo?.[2];
    if (t === "number") achados.push({ linha, motivo: 'type="number" cru: use InputInteiro ou Input kind="decimal" (InputDecimal)' });
    else if ((t === "email" || t === "tel") && !/\bkind=/.test(tag)) achados.push({ linha, motivo: `type="${t}" sem kind: acrescente kind="${t === "tel" ? "telefone" : "email"}"` });
  }
  return achados;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const erros = [];
  for (const arq of arquivosDe(join(raiz, PASTA), { excluir: /\.test\./ })) {
    const rel = relative(raiz, arq);
    if (rel.startsWith(IGNORADOS) || EXCECOES[rel]) continue;
    for (const a of analisar(readFileSync(arq, "utf8"))) erros.push(`${rel}:${a.linha} ${a.motivo}`);
  }
  if (erros.length) {
    console.error(`check-tipo-campo: ${erros.length} campo(s) com o tipo errado (UX-34, docs/modulos/mobile.md §3.5):`);
    for (const e of erros) console.error("  " + e);
    process.exit(1);
  }
  console.log('check-tipo-campo: ok (nenhum type="number" cru; e-mail e telefone com kind)');
}
