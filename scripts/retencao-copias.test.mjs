// CD-29: regras de retenção e de prazo das cópias (scripts/retencao-copias.sh). Rode: node --test scripts/retencao-copias.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const roteiro = fileURLToPath(new URL("retencao-copias.sh", import.meta.url));
const pular = process.platform !== "linux" ? "o backup é do servidor Linux" : false;

const rodar = (args, linhas = []) => spawnSync("bash", [roteiro, ...args.map(String)], { input: linhas.map((l) => l + "\n").join(""), encoding: "utf8" });
const apagados = (args, linhas) => {
  const r = rodar(args, linhas);
  assert.equal(r.status, 0, r.stderr);
  return r.stdout.split("\n").filter(Boolean);
};
const dump = (dia, hora = "031500") => `/b/nitrous-202601${String(dia).padStart(2, "0")}-${hora}.dump`;

test("diárias: a mais nova de cada dia, nos 7 dias mais recentes", { skip: pular }, () => {
  const semana = [1, 2, 3, 4, 5, 6, 7].map((d) => dump(d));
  const recem = dump(8);
  assert.deepEqual(apagados(["diarias", 7, recem], [...semana, recem]), [dump(1)]);
});

test("diárias: várias no mesmo dia não empurram os outros dias para fora", { skip: pular }, () => {
  const semana = [1, 2, 3, 4, 5, 6, 7].map((d) => dump(d));
  const repetidas = ["090000", "093000", "100000", "103000", "110000", "113000", "120000", "123000"].map((h) => dump(7, h));
  const recem = repetidas.at(-1);
  const fora = apagados(["diarias", 7, recem], [...semana, ...repetidas]);
  assert.deepEqual(fora.sort(), [dump(7), ...repetidas.slice(0, -1)].sort());
});

test("sob demanda: ficam as 2 mais novas, contando a recém-feita", { skip: pular }, () => {
  const copias = ["090000", "093000", "100000", "103000"].map((h) => `/b/uploads-copias/manual-20260107-${h}`);
  assert.deepEqual(apagados(["ultimas", 2, copias[3]], copias), [copias[1], copias[0]]);
});

test("relógio atrasado: a recém-feita fica e ocupa um lugar; nome sem data nunca é apagado", { skip: pular }, () => {
  const futuras = [1, 2, 3].map((d) => dump(d).replace("2026", "2999"));
  const recem = dump(5);
  assert.deepEqual(apagados(["diarias", 3, recem], [...futuras, recem, "/b/restaura-manual"]), [futuras[0]]);
  assert.deepEqual(apagados(["ultimas", 2, recem], [...futuras, recem]), [futuras[1], futuras[0]]);
});

test("antes de deploy: ficam as 5 mais novas, e várias no mesmo dia não se substituem", { skip: pular }, () => {
  const copias = [1, 2, 3, 4, 5, 6].map((h) => `/b/nitrous-deploy-20260107-0${h}0000.dump`);
  assert.deepEqual(apagados(["ultimas", 5, copias[5]], copias), [copias[0]]);
  assert.deepEqual(apagados(["ultimas", 5, copias[1]], copias.slice(0, 2)), []);
});

test("pedido com mais de 15 minutos está vencido", { skip: pular }, () => {
  assert.equal(rodar(["pedido-vencido", 1000, 1000 + 900]).status, 1);
  assert.equal(rodar(["pedido-vencido", 1000, 1000 + 901]).status, 0);
});

test("intervalo mínimo de 30 minutos entre backups sob demanda", { skip: pular }, () => {
  assert.equal(rodar(["intervalo-cumprido", "", 5000]).status, 0);
  assert.equal(rodar(["intervalo-cumprido", 1000, 1000 + 1799]).status, 1);
  assert.equal(rodar(["intervalo-cumprido", 1000, 1000 + 1800]).status, 0);
});
