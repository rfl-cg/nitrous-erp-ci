// Testa o scripts/check-atalhos.mjs com código sintético bom e ruim. Rode: node --test scripts/check-atalhos.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import { achar } from "./check-atalhos.mjs";

test("código bom passa: usa o helper ou só comenta", () => {
  assert.deepEqual(achar(`import { alvoDeTexto, camadaAberta, CAMADA_POP } from "../lib/atalhos";\nif (alvoDeTexto(e) || camadaAberta(document, CAMADA_POP)) return;`), []);
  assert.deepEqual(achar(`// document.querySelector(".modal-overlay:not(.saindo)")\nconst a = 1;`), []);
  assert.deepEqual(achar(`<aside className={\`drawer \${open ? "open" : ""}\`}>`), []);
  assert.deepEqual(achar(`<div className="cmdk-overlay open" />`), []);
});

test("caso plantado: o seletor de janela aberta escrito de novo reprova, com a linha certa", () => {
  assert.deepEqual(achar(`const a = 1;\nif (document.querySelector(".cmdk-overlay.open, .modal-overlay:not(.saindo), .pop.open")) return;`), [2]);
  assert.deepEqual(achar(`document.querySelector(".modal-overlay:not(.saindo)")`), [1]);
  assert.deepEqual(achar(`document.querySelector(".drawer.open")`), [1]);
  assert.deepEqual(achar(`el.closest(".pop.open")`), [1]);
});

test("caso plantado: o teste «digitando» por tag reprova", () => {
  assert.deepEqual(achar(`const d = !!alvo && (alvo.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(alvo.tagName));`), [1]);
  assert.deepEqual(achar(`if (ponteiroGrosso() && /^(INPUT|SELECT|TEXTAREA)$/.test((e.target as HTMLElement).tagName)) {}`), [1]);
  assert.deepEqual(achar(`const d = new RegExp("^(INPUT|TEXTAREA|SELECT)$").test(alvo.tagName);`), [1]);
  assert.deepEqual(achar(`const d = ["INPUT", "TEXTAREA", "SELECT"].includes(alvo.tagName);`), []); // limite: lista em array não é pega
  assert.deepEqual(achar(`if (e.key === "Enter" && t.tagName === "INPUT") avancar();`), [], "uma tag só não é «digitando»");
});
