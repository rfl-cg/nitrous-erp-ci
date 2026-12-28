import assert from "node:assert/strict";
import test from "node:test";
import { impressao } from "./check-impressao.mjs";
import { acharProibidos, varrerProibidos } from "./lib/proibido.mjs";

test("impressão de documentos centralizada", () => {
  assert.deepEqual(acharProibidos("// window.print()\nagendarImpressao();\nwindow.print();", impressao.padroes), [3]);
  assert.deepEqual(varrerProibidos(impressao), []);
});
