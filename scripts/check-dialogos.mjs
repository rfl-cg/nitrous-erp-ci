#!/usr/bin/env node
// Guarda UI-11: nada de caixas do navegador (`window.confirm`, `window.alert`, `window.prompt`, e as variantes `globalThis`/`self`, colchete, desestruturação, `alert(`/`prompt(` soltos e `confirm(` solto sem `useConfirm`) no web e no console. UI-12.
// Elas não têm o estilo do produto, são bloqueadas em alguns aplicativos instalados (PWA) e somem atrás do teclado no celular.
// Confirmação usa `useConfirm` (apps/web/src/ui/ui.tsx); aviso usa `useToast`. Teto zero (scripts/lib/teto.mjs): não há exceção.
import { readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { compararComTeto, imprimir } from "./lib/teto.mjs";
import { arquivosDe, tira } from "./lib/varredor.mjs";

const PASTAS = ["apps/web/src", "apps/console/src"];
const NOMES = "confirm|alert|prompt";
const GLOBAIS = "window|globalThis|self";
// Acesso por ponto ou colchete (`window.confirm(`, `self["alert"](`, `window?.prompt(`).
const ACESSO = new RegExp(`\\b(?:${GLOBAIS})\\s*(?:\\??\\.\\s*|\\[\\s*["'\`])(?:${NOMES})\\b`, "g");
// Desestruturação: `const { confirm } = window`.
const DESESTRUTURA = new RegExp(`\\{[^{}]*\\b(?:${NOMES})\\b[^{}]*\\}\\s*=\\s*(?:${GLOBAIS})\\b`, "g");
// `alert(` e `prompt(` soltos; `e.prompt()` (método de objeto) não conta.
const SOLTO = /(?<![.\w$])(?:alert|prompt)\s*\(/g;
const CONFIRM_SOLTO = /(?<![.\w$])confirm\s*\(/g;
// `confirm(` é o nome certo de `const confirm = useConfirm()`: só vale como achado em arquivo que não o declara nem o importa.
const CONFIRM_LIBERADO = /\buseConfirm\b|\b(?:const|let|var|function)\s+confirm\b/;

/** Ocorrências em um arquivo: [{ linha, trecho }]. Comentários não contam. */
export function analisar(fonte) {
  const src = tira(fonte);
  const linhas = fonte.split("\n");
  const padroes = [ACESSO, DESESTRUTURA, SOLTO];
  if (!CONFIRM_LIBERADO.test(src)) padroes.push(CONFIRM_SOLTO);
  const vistos = new Set();
  for (const re of padroes) {
    for (const m of src.matchAll(re)) vistos.add(src.slice(0, m.index).split("\n").length);
  }
  return [...vistos].sort((x, y) => x - y).map((linha) => ({ linha, trecho: linhas[linha - 1].trim().slice(0, 140) }));
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const raiz = join(dirname(fileURLToPath(import.meta.url)), "..");
  const uso = {};
  for (const pasta of PASTAS) {
    for (const arq of arquivosDe(join(raiz, pasta))) {
      const rel = relative(raiz, arq);
      const a = analisar(readFileSync(arq, "utf8"));
      if (a.length) uso[rel] = a.map((x) => `${rel}:${x.linha} ${x.trecho}`);
    }
  }
  const resultado = compararComTeto(uso, {}, {
    acima: (arq, l) => `${arq}: ${l.length} caixa(s) do navegador. Use useConfirm (confirmação) ou useToast (aviso) de ui/ui.tsx.\n  ${l.join("\n  ")}`,
    abaixo: () => "",
    sumiu: () => "",
  });
  if (imprimir(resultado)) process.exit(1);
  console.log("check-dialogos: ok (nenhum window.confirm/alert/prompt)");
}
