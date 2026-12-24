#!/usr/bin/env node
// Guarda do DUP-52: consulta de mídia e vibração passam só por apps/web/src/lib/midia.ts
// (`reduzMovimento`, `ponteiroFino`, `ponteiroGrosso`, `casa`, `useMedia`, `vibrar`). `matchMedia(` e `navigator.vibrate`
// em outro arquivo reprovam; a exceção é uma lista de arquivo -> motivo (teto zero para o resto).
import { fileURLToPath } from "node:url";
import { acharProibidos, rodarProibido } from "./lib/proibido.mjs";

const PASTA = "apps/web/src";
const EXCECOES = {
  "apps/web/src/lib/midia.ts": "o próprio helper.",
  "apps/web/src/shell/modo-ui.ts": "decide celular/tablet/computador por largura e ponteiro, com 4 consultas próprias, `change` de cada uma e zoom (regra 11: não muda o que ele decide).",
};
// `matchMedia(`, `window.matchMedia(`, `window.matchMedia;` (referência solta) e `navigator.vibrate`/`navigator?.vibrate`.
const PADROES = [/\bmatchMedia\b/, /\bnavigator\s*\??\.\s*vibrate\b/];

/** Linhas (1-based) com o padrão proibido. */
export function achar(fonte) {
  return acharProibidos(fonte, PADROES);
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  rodarProibido({
    pasta: PASTA,
    padroes: PADROES,
    excecoes: EXCECOES,
    mensagem: "use apps/web/src/lib/midia.ts (reduzMovimento, ponteiroFino, ponteiroGrosso, casa, useMedia, vibrar) em vez de matchMedia/navigator.vibrate à mão",
    ok: "check-midia: ok (matchMedia e vibrate só em lib/midia.ts e shell/modo-ui.ts)",
  });
}
