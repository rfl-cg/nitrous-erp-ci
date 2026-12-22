import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

// Ajudantes dos testes que conferem o código-fonte de `src/pages` (papel ARIA no mesmo elemento do texto).
export const fonte = (p) => readFileSync(new URL(`../src/pages/${p}`, import.meta.url), "utf8");

export const linhaCom = (txt, trecho) => {
  const linhas = txt.split("\n").filter((l) => l.includes(trecho));
  assert.ok(linhas.length > 0, `não achei «${trecho}»`);
  return linhas;
};
