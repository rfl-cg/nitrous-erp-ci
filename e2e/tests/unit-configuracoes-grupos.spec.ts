import { expect, test } from "@playwright/test";
import { configIndice } from "../../apps/web/src/pages/configIndice";
import { grupoDaRota, OPCOES_SO_DO_CELULAR } from "../../apps/web/src/pages/configGrupos";
import { modulos } from "../../apps/web/src/shell/modules";

// CEL-17: cada tela de Configurações tem um grupo no índice do celular. O último grupo é o das telas de módulo: só entra
// nele o que está nesta lista. Rota nova ou tirada do menu reprova aqui, em vez de cair nele sem ninguém ver.
const DE_MODULO = [
  "/vendas/auxiliares", "/estoque/auxiliares", "/financeiro/auxiliares", "/fiscal/auxiliares", "/fiscal/nfse/configuracoes", "/configuracoes/vendas-campo",
];

test("nenhuma tela de Configurações cai no grupo geral por acaso", () => {
  const menu = (modulos.find((m) => m.id === "config")?.grupos ?? []).flatMap((g) => g.itens.map((i) => i.to)).filter((to) => to !== "/configuracoes");
  const rotas = [...configIndice, ...OPCOES_SO_DO_CELULAR].map((o) => o.to).concat(menu).map((to) => to.split("?")[0]);
  expect([...new Set(rotas.filter((r) => grupoDaRota(r).id === "modulos"))].sort()).toEqual([...DE_MODULO].sort());
  expect(grupoDaRota("/configuracoes/contabilidade").id).toBe("integracoes");
});
