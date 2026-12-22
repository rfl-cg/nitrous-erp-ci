import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import ts from "typescript";

// Exercita o JSX real do cabeçalho sem subir a web/API.
// O restante do assistente (busca, quantidades e confirmação) é coberto pelo E2E.
function trecho(arquivo, selecionar) {
  const codigo = readFileSync(new URL(arquivo, import.meta.url), "utf8");
  const fonte = ts.createSourceFile(arquivo, codigo, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  let encontrado;
  function visitar(no) {
    if (selecionar(no, fonte)) encontrado = no.getText(fonte);
    else ts.forEachChild(no, visitar);
  }
  visitar(fonte);
  assert.ok(encontrado, `Trecho não encontrado em ${arquivo}`);
  return encontrado;
}

const cabecalho = trecho("../src/pages/vendas/Devolucoes.tsx", (no, fonte) =>
  ts.isJsxElement(no) && no.openingElement.tagName.getText(fonte) === "h2" && no.getText(fonte).includes("da venda nº"),
);
const selo = trecho("../src/pages/vendas/Vales.tsx", (no) => ts.isVariableDeclaration(no) && no.name.getText() === "SemPrint");
const compilado = ts.transpileModule(`const ${selo};\nconst renderizar = (tipo, venda) => { const TIPO = { devolucao: "Devolução", troca: "Troca" }; return (${cabecalho}); };`, {
  compilerOptions: { jsx: ts.JsxEmit.React, module: ts.ModuleKind.None },
}).outputText;
const renderizar = new Function("React", `${compilado}\nreturn renderizar;`)(React);

test("mostra selo sem print no cabeçalho da página", () => {
  for (const tipo of ["devolucao", "troca"]) {
    const html = renderToStaticMarkup(renderizar(tipo, { numero: 42 }));
    assert.match(html, /sem print/);
    assert.match(html, /da venda nº 42/);
  }
});
