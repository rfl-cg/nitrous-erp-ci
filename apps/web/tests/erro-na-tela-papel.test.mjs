import assert from "node:assert/strict";
import test from "node:test";
import { fonte, linhaCom } from "./fonte-pagina.mjs";

// A11Y-24 (WCAG 4.1.3): o erro que aparece na tela depois de uma ação ou consulta é anunciado (`role="alert"`).

test("as mensagens de erro de carteira, checklist e lista de separação são role=alert", () => {
  for (const [arq, trecho] of [
    ["contador/Portal.tsx", "{error && <div className=\"ctd-erro\""],
    ["contador/Conferencia.tsx", "ck.error ? <div className=\"ctd-erro\""],
    ["canais/Etiquetas.tsx", "<p className=\"cv-erro\""],
  ]) {
    for (const l of linhaCom(fonte(arq), trecho)) assert.match(l, /role="alert"/, `${arq}: ${trecho}`);
  }
});

test("no código do vale, o erro da venda é alert e o resultado da conferência é status", () => {
  const [l] = linhaCom(fonte("vendas/Vales.tsx"), "className=\"erro-txt\"");
  assert.match(l, /erro \? <small className="erro-txt" role="alert">/);
  assert.match(l, /<small className="erro-txt" role="status">\{msg\}/);
});
