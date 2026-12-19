import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { ajustarCampos, camposPadrao } from "../src/pages/itens/etiquetas-campos.ts";

// Os tamanhos dos modelos prontos, lidos da própria tela: um modelo novo na lista entra no teste sozinho.
const tela = readFileSync(new URL("../src/pages/itens/Etiquetas.tsx", import.meta.url), "utf8");
const prontos = [...tela.matchAll(/\{ id: "[^"]+", nome: "[^"]+", pagina: "\w+", l: ([\d.]+), a: ([\d.]+),/g)].map((m) => [Number(m[1]), Number(m[2])]);
const duasCasas = (campos, onde) => {
  for (const k of campos)
    for (const m of ["x", "y", "largura", "altura"]) assert.match(String(k[m]), /^\d+(\.\d{1,2})?$/, `${onde}: ${k.campo}.${m} = ${k[m]}`);
};

test("ROB-154: os campos gerados para os modelos prontos têm no máximo 2 casas", () => {
  assert.ok(prontos.length >= 6, `modelos lidos: ${prontos.length}`);
  for (const [l, a] of prontos) duasCasas(camposPadrao(l, a), `${l} × ${a}`);
  assert.equal(camposPadrao(63.5, 33.9)[0].altura, 7.46);
});

test("ROB-154: trocar de modelo encaixa os campos sem criar casas novas", () => {
  for (const [l, a] of prontos)
    for (const [l2, a2] of prontos) duasCasas(ajustarCampos(camposPadrao(l, a), l2, a2), `${l} × ${a} → ${l2} × ${a2}`);
});

test("campo que cabe fica como estava", () => {
  const k = [{ campo: "texto", x: 1, y: 1, largura: 10, altura: 5 }];
  assert.deepEqual(ajustarCampos(k, 40, 25), k);
});
