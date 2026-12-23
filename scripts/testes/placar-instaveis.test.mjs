import test from "node:test";
import assert from "node:assert/strict";
import { consolidar, doJson, doLog } from "../placar-instaveis.mjs";

test("JSON aninhado separa perfis e ignora resultados esperados", () => {
  const tests = ["flaky", "unexpected", "expected", "skipped"].map((status, i) =>
    ({ status, projectName: i ? "desktop" : "celular" }));
  const dados = { suites: [{ suites: [{ specs: [{ file: "painel.spec.ts", line: 7, tests }] }] }] };
  assert.deepEqual(consolidar(doJson(dados)), [
    { local: "painel.spec.ts:7", perfil: "celular", instavel: true },
    { local: "painel.spec.ts:7", perfil: "desktop", instavel: false },
  ]);
});

test("list conta uma vez por teste após retry ou nova tentativa do job", () => {
  const linha = "1 [desktop] › tests/a.spec.ts:2:4 › ";
  const log = ["✘ " + linha + "A (2s)", "✓ " + linha + "A (retry #1) (1s)",
    "✘ " + linha + "B (3s)", "✘ " + linha + "B (2s)", "✓ " + linha + "C (3s)",
    "✘ " + linha + "D (4s)", "✓ " + linha + "D (600ms)"].join("\n");
  assert.deepEqual(consolidar(doLog(log)).map(t => t.instavel), [true, false, true]);
});
