#!/usr/bin/env node
// Guarda do DUP-198: o menu «Colunas» (botão com o ícone `Columns` + Popover com caixas de marcar) vive em `ui/ColunasMenu.tsx`.
// Reprova o botão escrito à mão, que se reconhece pelo `aria-label="Colunas"` ou `aria-label="Gerenciar colunas"` fora do componente.
// O botão «Quadro» (ícone `Columns` sem esse rótulo) não é o menu e passa.
// Limite: um menu escrito à mão sem esse `aria-label` (só com o ícone e as caixas) passa sem ser visto; o revisor confere.
import { fileURLToPath } from "node:url";
import { acharProibidos, rodarProibido } from "./lib/proibido.mjs";

const PASTA = "apps/web/src";
const EXCECOES = {
  "apps/web/src/ui/ColunasMenu.tsx": "o próprio menu.",
};
const PADROES = [/aria-label=(?:"|\{?["'`])(?:Gerenciar c|C)olunas["'`]/];

/** Linhas (1-based) com o padrão proibido. */
export function achar(fonte) {
  return acharProibidos(fonte, PADROES);
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  rodarProibido({
    pasta: PASTA,
    padroes: PADROES,
    excecoes: EXCECOES,
    mensagem: "use <ColunasMenu> (apps/web/src/ui/ColunasMenu.tsx) em vez de escrever o menu «Colunas» à mão",
    ok: "check-colunas-menu: nenhum menu «Colunas» escrito à mão.",
  });
}
