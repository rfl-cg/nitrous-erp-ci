import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// TEST-96: quem entra no Modo vendedor (`/campo`) e quem é «perfil vendedor» (abre direto em `/campo` no celular). O `can` é o de `lib/session`
// (`podeComPermissoes`, já coberto no `permissoes.test.mjs`): aqui está a REGRA de cada função. `modo-campo.ts` importa `@tanstack/react-router`,
// o `qc` e a sessão, e o `carregar` do TEST-89 os abre sem navegador (nada foi extraído).

const { PERM_CAMPO, PERM_ENTREGAS, podeEntregar, podeUsarCampo, ehVendedor } = await carregar("shell/modo-campo.ts");

const eu = (...permissoes) => ({ permissoes });
const VENDE = "vendas.vendas.criar";
const ORCA = "vendas.orcamentos.criar";
const VE = "vendas.vendas.ver";
const TODOS = "vendas.comissoes.todos";

test("PERM_CAMPO e PERM_ENTREGAS são as strings que a gaveta e o Layout do campo usam", () => {
  assert.equal(PERM_CAMPO, "vendas.orcamentos.criar|vendas.vendas.criar");
  assert.equal(PERM_ENTREGAS, "vendas.entregas.editar|vendas.entregas.criar");
  // a gaveta (item «Modo vendedor») e o Layout do campo importam a constante: nenhuma cópia da string fica solta nas telas
  const src = (f) => readFileSync(new URL(`../src/${f}`, import.meta.url), "utf8");
  for (const f of ["shell/Gaveta.tsx", "pages/campo/Layout.tsx"]) {
    assert.match(src(f), /\bPERM_CAMPO\b/, `${f} usa PERM_CAMPO`);
    assert.doesNotMatch(src(f), /["']vendas\.orcamentos\.criar\|vendas\.vendas\.criar["']/, `${f} não repete a string`);
  }
});

test("podeEntregar: qualquer uma das duas permissões de entrega; só vender não basta", () => {
  assert.equal(podeEntregar(eu("vendas.entregas.editar")), true);
  assert.equal(podeEntregar(eu("vendas.entregas.criar")), true);
  assert.equal(podeEntregar(eu(VENDE, VE)), false);
  assert.equal(podeEntregar(eu("vendas.entregas.ver")), false, "só ver as entregas não entrega");
  assert.equal(podeEntregar(eu()), false);
});

test("podeUsarCampo: quem monta pedido OU quem entrega; sem sessão ou sem permissão, não", () => {
  assert.equal(podeUsarCampo(eu(ORCA)), true);
  assert.equal(podeUsarCampo(eu(VENDE)), true);
  assert.equal(podeUsarCampo(eu("vendas.entregas.criar")), true, "o entregador entra, só para as Entregas");
  assert.equal(podeUsarCampo(eu(VE)), false, "só ver as vendas não abre o campo");
  assert.equal(podeUsarCampo(eu()), false);
  assert.equal(podeUsarCampo(undefined), false);
});

test("podeUsarCampo: os curingas do grupo de acesso valem (`vendas.*` e `*`)", () => {
  assert.equal(podeUsarCampo(eu("vendas.*")), true);
  assert.equal(podeUsarCampo(eu("*")), true);
  assert.equal(podeUsarCampo(eu("estoque.*")), false);
});

test("ehVendedor: vende, vê as vendas e NÃO vê as dos outros → sim", () => {
  assert.equal(ehVendedor(eu(VENDE, VE)), true);
  assert.equal(ehVendedor(eu(ORCA, VE)), true, "orçamento criar também é perfil vendedor");
});

test("ehVendedor: com `vendas.comissoes.todos` (gerente) ou com o curinga (dono) abre o ERP completo → não", () => {
  assert.equal(ehVendedor(eu(VENDE, VE, TODOS)), false);
  assert.equal(ehVendedor(eu("vendas.*")), false, "o curinga do módulo cobre a permissão de ver todos");
  assert.equal(ehVendedor(eu("*")), false);
});

test("ehVendedor: quem só entrega não é vendedor (não vê as vendas)", () => {
  assert.equal(ehVendedor(eu("vendas.entregas.editar")), false);
});

test("ehVendedor: cada exigência é necessária (sem criar, sem ver ou sem sessão → não)", () => {
  assert.equal(ehVendedor(eu(VE)), false, "vê mas não vende");
  assert.equal(ehVendedor(eu(VENDE)), false, "vende mas não vê as vendas");
  assert.equal(ehVendedor(eu()), false);
  assert.equal(ehVendedor(undefined), false);
});
