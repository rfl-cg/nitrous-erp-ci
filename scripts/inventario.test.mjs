import assert from "node:assert/strict";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { inventario, modulosGo, pacotesNPM } from "./inventario.mjs";

test("go.mod: só os módulos diretos", () => {
  const goMod = `module exemplo\n\ngo 1.27.5\n\nrequire github.com/a/b v1.0.0\n\nrequire (\n\tgithub.com/c/d v2.1.0\n\tgithub.com/e/f v0.1.0 // indirect\n)\n\nreplace github.com/c/d => ../d\n`;
  assert.deepEqual(modulosGo(goMod), [
    { ecossistema: "go", nome: "github.com/a/b", versao: "v1.0.0" },
    { ecossistema: "go", nome: "github.com/c/d", versao: "v2.1.0" },
  ]);
});

test("pnpm-lock: versão instalada, sem pacotes locais, só dos pacotes pedidos", () => {
  const lock = `---
importers:

  .:
    packageManagerDependencies:
      pnpm:
        specifier: 1.0.0
        version: 1.0.0

packages: {}
---
importers:

  apps/web:
    dependencies:
      '@exemplo/ui':
        specifier: ^2.0.0
        version: 2.0.1(react@19.0.0)
      '@nitrous/numeros':
        specifier: workspace:*
        version: link:../../packages/numeros
      apelido:
        specifier: npm:real@^3
        version: real@3.1.0
    devDependencies:
      typescript:
        specifier: ~5.9.3
        version: 5.9.3

  e2e:
    devDependencies:
      fora:
        specifier: ^1
        version: 1.0.0

packages:

  outro@9.9.9:
    resolution: {}
`;
  assert.deepEqual(
    pacotesNPM(lock, ["apps/web"]).map((c) => `${c.nome}@${c.versao}`),
    ["@exemplo/ui@2.0.1", "real@3.1.0", "typescript@5.9.3"],
  );
});

test("o repositório gera um inventário completo", () => {
  const nomes = inventario(fileURLToPath(new URL("..", import.meta.url))).componentes;
  for (const nome of ["github.com/jackc/pgx/v5", "react", "typescript"]) assert.ok(nomes.some((c) => c.nome === nome), nome);
  assert.ok(nomes.every((c) => !c.nome.startsWith("@nitrous/") && /^v?\d/.test(c.versao)));
});
