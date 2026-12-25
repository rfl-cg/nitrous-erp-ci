// Roda o deploy/backup/testar-backup-local.sh junto dos testes de node. Rode: node --test scripts/backup-local.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync } from "node:fs";
import { fileURLToPath } from "node:url";

const roteiro = fileURLToPath(new URL("../deploy/backup/testar-backup-local.sh", import.meta.url));
// O espelho público de testes não leva o deploy/backup; o backup é do host Linux e precisa de rsync.
const pular = !existsSync(roteiro)
  ? "deploy/backup não está nesta árvore"
  : process.platform !== "linux" || spawnSync("rsync", ["--version"]).status !== 0
    ? "precisa de Linux com rsync"
    : false;

test("backup local: cópias com hard link, piso de espaço, interrupção e restauração", { skip: pular }, () => {
  const r = spawnSync("bash", [roteiro], { encoding: "utf8", timeout: 300_000 });
  assert.equal(r.status, 0, `${r.stdout}\n${r.stderr}`);
});
