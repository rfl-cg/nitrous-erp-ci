// Testa o scripts/check-dialogos.mjs com código sintético bom e ruim. Rode: node --test scripts/check-dialogos.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-dialogos.mjs";

test("código bom passa: useConfirm, evento de instalação e comentários", () => {
  assert.deepEqual(analisar(`const confirm = useConfirm();\nif (await confirm("Excluir?", "…", "Excluir", true)) acao();`), []);
  assert.deepEqual(analisar(`await e.prompt();`), []);
  assert.deepEqual(analisar(`// window.confirm("x") não é mais usado\nconst a = 1;`), []);
  assert.deepEqual(analisar(`/* window.alert("x") */ const a = 1;`), []);
});

test("window.confirm, window.alert e window.prompt reprovam, com a linha", () => {
  const a = analisar(`const a = 1;\nif (window.confirm("Excluir?")) x();\nwindow.alert("oi");\nconst n = window.prompt("nome");`);
  assert.deepEqual(a.map((x) => x.linha), [2, 3, 4]);
});

test("espaços em volta do ponto e do parêntese não escapam", () => {
  assert.equal(analisar(`window . confirm ("x")`).length, 1);
});

test("UI-12: globalThis, self e optional chaining reprovam", () => {
  assert.equal(analisar(`globalThis.confirm("x")`).length, 1);
  assert.equal(analisar(`self.alert("x")`).length, 1);
  assert.equal(analisar(`window?.prompt("x")`).length, 1);
});

test("UI-12: acesso por colchete reprova", () => {
  assert.equal(analisar(`window["confirm"]("x")`).length, 1);
  assert.equal(analisar(`self['alert']("x")`).length, 1);
  assert.equal(analisar("globalThis[`prompt`](\"x\")").length, 1);
});

test("UI-12: desestruturar de window/globalThis/self reprova", () => {
  assert.equal(analisar(`const { confirm } = window;`).length, 1);
  assert.equal(analisar(`const { alert, prompt: p } = globalThis;`).length, 1);
  assert.deepEqual(analisar(`const { a, b } = window;`), []);
});

test("UI-12: alert( e prompt( soltos reprovam; .prompt() de objeto passa", () => {
  assert.equal(analisar(`alert("oi");`).length, 1);
  assert.equal(analisar(`const n = prompt("nome");`).length, 1);
  assert.deepEqual(analisar(`await deferred.prompt();\nawait e.prompt();`), []);
  assert.deepEqual(analisar(`const meuAlert = 1; showAlert(x);`), []);
});

test("UI-12: confirm( solto reprova sem useConfirm e passa com ele", () => {
  assert.equal(analisar(`if (confirm("x")) a();`).length, 1);
  assert.deepEqual(analisar(`import { useConfirm } from "../ui/ui";\nif (await confirm("x")) a();`), []);
  assert.deepEqual(analisar(`const confirm = useConfirm();\nawait confirm("x");`), []);
  assert.deepEqual(analisar(`function confirm(x) { return x; }\nconfirm(1);`), []);
  assert.deepEqual(analisar(`let confirm = fn;\nconfirm(1);`), []);
});

test("UI-12: // dentro de texto não corta o resto da linha", () => {
  assert.equal(analisar(`const u = "http://x"; window.confirm("x");`).length, 1);
  assert.equal(analisar(`const u = 'a//b'; alert("x");`).length, 1);
  assert.equal(analisar("const u = `//`; globalThis.alert(1);").length, 1);
  assert.deepEqual(analisar(`const u = "http://x"; // alert("x")`), []);
});

test("UI-12: confirm( dentro de literal de regex não conta", () => {
  assert.deepEqual(analisar(`const r = /^(sim)?confirm(o|a)$/.test(t);`), []);
  assert.equal(analisar(`const r = /a/; window.confirm("x");`).length, 1);
});
