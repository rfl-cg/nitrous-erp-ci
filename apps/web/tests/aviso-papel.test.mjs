import assert from "node:assert/strict";
import test from "node:test";
import { papelDoAviso } from "../src/ui/aviso-papel.ts";

// A11Y-23: o erro interrompe a fala do leitor de tela (`alert`); o sucesso e a ação esperam (`status`).
test("o aviso de erro é role=alert", () => {
  assert.equal(papelDoAviso("erro"), "alert");
});

test("o aviso de sucesso é role=status", () => {
  assert.equal(papelDoAviso("ok"), "status");
});
