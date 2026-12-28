import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { acessoOAuth } from "../src/lib/acesso-oauth.ts";

test("o acesso do OAuth é dito como é, inclusive o só de alteração", () => {
  assert.deepEqual(acessoOAuth(["mcp:read", "mcp:write"]), { rotulo: "Consultar e alterar", verbo: "ler e alterar" });
  assert.deepEqual(acessoOAuth(["mcp:read"]), { rotulo: "Só consultar", verbo: "ler" });
  assert.deepEqual(acessoOAuth(["mcp:write"]), { rotulo: "Apenas alterar", verbo: "alterar" });
});

test("a tela «Permitir» não interpreta o scope do endereço: mostra os escopos que o servidor devolveu", () => {
  const tela = readFileSync(new URL("../src/pages/OAuth.tsx", import.meta.url), "utf8");
  assert.match(tela, /info\.data\?\.escopos/);
  assert.doesNotMatch(tela, /pedido\.scope/);
});
