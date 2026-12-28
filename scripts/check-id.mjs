#!/usr/bin/env node
// Guarda do ROB-48: identificador novo nasce só por apps/web/src/lib/id.ts (`novoId`, DUP-33). `crypto.randomUUID(` quebra fora
// de HTTPS (campo aberto pelo IP) e no iOS antigo; `Math.random().toString(36)` não é UUID (a API declara ids `format: uuid`).
// Fora de lib/id.ts, os dois reprovam; a exceção é uma lista de arquivo -> motivo (teto zero para o resto).
// Chave de idempotência também não nasce à mão: use `useIntencao`/`criarIntencao` de lib/idempotencia.ts (ROB-19).
import { fileURLToPath } from "node:url";
import { acharProibidos, rodarProibido } from "./lib/proibido.mjs";

const PASTA = "apps/web/src";
const EXCECOES = {
  "apps/web/src/lib/id.ts": "o próprio helper.",
  "apps/web/src/painel/tipos.ts": "`uidNovo` gera o id curto de widget («w» + 6 caracteres), formato já gravado no layout salvo do painel; trocar por UUID mudaria o layout guardado (regra 11).",
};
// `crypto.randomUUID(`, `crypto?.randomUUID(`, `globalThis.crypto.randomUUID(` e `Math.random().toString(36)`.
const PADROES = [/\bcrypto\s*\??\.\s*randomUUID\s*\(/, /\bMath\s*\.\s*random\s*\(\s*\)\s*\.\s*toString\s*\(\s*36\s*\)/];

/** Linhas (1-based) com o padrão proibido. */
export function achar(fonte) {
  return acharProibidos(fonte, PADROES);
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  rodarProibido({
    pasta: PASTA,
    padroes: PADROES,
    excecoes: EXCECOES,
    mensagem: "use novoId() de apps/web/src/lib/id.ts (ou useIntencao de lib/idempotencia.ts para Idempotency-Key) em vez de crypto.randomUUID/Math.random().toString(36)",
    ok: "check-id: ok (crypto.randomUUID e Math.random().toString(36) só em lib/id.ts; exceção: painel/tipos.ts)",
  });
}
