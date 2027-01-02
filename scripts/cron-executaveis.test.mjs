// CD-29: o script que uma linha do cron chama direto precisa ser executável. Rode: node --test scripts/cron-executaveis.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { fileURLToPath } from "node:url";

const pasta = fileURLToPath(new URL("../deploy/backup/", import.meta.url));
// o espelho público de testes não leva o deploy/backup
const pular = !existsSync(pasta) ? "deploy/backup não está nesta árvore" : process.platform !== "linux" ? "o modo do arquivo só vale no Linux" : false;

test("scripts chamados direto pelo cron são executáveis", { skip: pular }, () => {
  const chamados = readdirSync(pasta)
    .filter((n) => n.endsWith(".cron"))
    .flatMap((n) => readFileSync(pasta + n, "utf8").split("\n"))
    .filter((l) => !l.startsWith("#"))
    .flatMap((l) => [...l.matchAll(/ionice -c3 \/opt\/nitrous\/backup\/([\w.-]+\.sh)/g)].map((m) => m[1]));
  assert.ok(chamados.length > 0, "nenhuma linha do cron reconhecida");
  for (const nome of chamados) assert.ok(statSync(pasta + nome).mode & 0o111, `deploy/backup/${nome} não é executável`);
});
