#!/usr/bin/env node
// Guarda do DUP-126: «estou digitando» e «há janela aberta» saem de apps/web/src/lib/atalhos.ts (`alvoDeTexto`, `camadaAberta`,
// `SELETOR_MODAL`, `SELETOR_CAMADA`, `CAMADA_POP`, `CAMADA_GAVETA`). O literal `.modal-overlay:not(.saindo)`, a paleta aberta
// (`.cmdk-overlay.open`), o menu e a gaveta abertos (`.pop.open`, `.drawer.open` dentro de um seletor) e o teste
// `/^(INPUT|TEXTAREA|SELECT)$/` em outro arquivo reprovam. Feita sobre o executor comum `scripts/lib/proibido.mjs` (QUAL-24).
import { fileURLToPath } from "node:url";
import { acharProibidos, rodarProibido } from "./lib/proibido.mjs";

const PASTA = "apps/web/src";
const EXCECOES = {
  "apps/web/src/lib/atalhos.ts": "a regra única: define os seletores e as funções.",
  "apps/web/src/lib/ir-para-erro.ts": "`RAIZ_CAMADA` escolhe o diálogo ou a gaveta onde procurar o primeiro erro (não é «há janela aberta»; regra 11: não muda).",
};
// `:not(.saindo)` do modal; `.cmdk-overlay.open`; `.pop.open`/`.drawer.open` num seletor (a classe `drawer open` no JSX não casa);
// o teste de campo de texto pela tag: `.test(x.tagName)` (o literal de regex some em `tira`, mas a chamada fica) e uma lista
// `INPUT|TEXTAREA|SELECT` (em qualquer ordem) em texto ou `new RegExp`. `t.tagName === "INPUT"` (uma tag só) não é «digitando».
const PADROES = [
  /\.modal-overlay:not\(\.saindo\)/,
  /\.cmdk-overlay\.open/,
  /\.(?:pop|drawer)\.open\b/,
  /\.test\(.*\btagName\b/,
  /\b(?:INPUT|TEXTAREA|SELECT)\s*\|\s*(?:INPUT|TEXTAREA|SELECT)\b/,
];

/** Linhas (1-based) com o padrão proibido. */
export function achar(fonte) {
  return acharProibidos(fonte, PADROES);
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  rodarProibido({
    pasta: PASTA,
    padroes: PADROES,
    excecoes: EXCECOES,
    mensagem: "use apps/web/src/lib/atalhos.ts (alvoDeTexto, camadaAberta, SELETOR_MODAL, CAMADA_POP, CAMADA_GAVETA) em vez de repetir o seletor de janela aberta ou o teste de campo de texto",
    ok: "check-atalhos: ok (seletor de janela aberta e teste «digitando» só em lib/atalhos.ts e lib/ir-para-erro.ts)",
  });
}
