// Roda o teste de shell do MEL-01 junto dos testes de node: ele confere, entre outras, que o script acha a lista de ruído
// que a API embute (api/internal/plataforma/sentry-ignorar.json).
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import test from "node:test";
import { fileURLToPath } from "node:url";

const temJq = (() => {
  try {
    execFileSync("jq", ["--version"], { stdio: "ignore" });
    return true;
  } catch {
    return false; // sem jq o script sai sem fazer nada, e não há o que conferir
  }
})();

test("sincronia Sentry → GitHub com a lista de ruído da API", { skip: !temJq }, () => {
  execFileSync("bash", [fileURLToPath(new URL("./sentry-issues.test.sh", import.meta.url))], { stdio: "pipe" });
});
