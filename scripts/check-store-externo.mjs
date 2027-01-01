#!/usr/bin/env node
// Guarda do DUP-27: estado externo do web sai de `criarArmazem`/`criarAvisos`/`useArmazem` (apps/web/src/lib/store-externo.ts).
// Reprova a lista de ouvintes (`ouvintes`, `listeners`, `ao…`) `= new Set` escrita à mão (o miolo de um store caseiro) fora das exceções abaixo (arquivo -> motivo).
import { fileURLToPath } from "node:url";
import { acharProibidos, rodarProibido } from "./lib/proibido.mjs";

const PASTA = "apps/web/src";
const EXCECOES = {
  "apps/web/src/lib/store-externo.ts": "o próprio armazém.",
  "apps/web/src/pages/campo/busca-externa.ts": "barramento de pedidos com argumento e pedido pendente, sem estado para ler (não é armazém).",
};
// `ouvintes`, `listeners` e `ao…`/`quando…` (as listas de «avisar quem escuta»); `Set` de dados (`ids`, `vistos`) não conta.
const PADROES = [/\b(?:ouvintes|listeners|ao[A-Z]|quando[A-Z])\w*\s*(?::[^;]*?)?=\s*new Set\b/];

/** Linhas (1-based) com o padrão proibido. */
export function achar(fonte) {
  return acharProibidos(fonte, PADROES);
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  rodarProibido({
    pasta: PASTA,
    padroes: PADROES,
    excecoes: EXCECOES,
    mensagem: "use criarArmazem/criarAvisos/useArmazem (apps/web/src/lib/store-externo.ts) em vez de uma lista ouvintes à mão",
    ok: "check-store-externo: nenhum armazém externo escrito à mão.",
  });
}
