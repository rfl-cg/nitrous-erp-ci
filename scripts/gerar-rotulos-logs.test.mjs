import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { gerar, SAIDA } from "./gerar-rotulos-logs.mjs";

test("o dicionário do servidor tem os mesmos textos das telas de histórico (LOGS-01)", async () => {
  assert.equal(readFileSync(SAIDA, "utf8"), await gerar(), "rode: node scripts/gerar-rotulos-logs.mjs e commite api/internal/platform/rotuloslog/telas.json");
});
