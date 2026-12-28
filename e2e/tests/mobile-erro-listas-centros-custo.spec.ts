// DUP-189: os «Centros de custo» do Estoque e do Financeiro são o mesmo componente (pages/comum/CentrosCusto.tsx). Com a API em
// 500, as duas abas mostram «Não foi possível carregar os centros de custo» com «Tentar de novo», nunca o vazio («Nenhum centro
// de custo»); o Financeiro ganhou esse estado (antes caía no vazio). Tentar de novo recarrega e, sem dado, cai no vazio de verdade.
// Computador e os perfis de toque.
import { expect, test } from "@playwright/test";
import { cadastrarEmpresa } from "./helpers/empresa";
import { falharLista } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, verificaLayout, verificaNaTela } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

const API = /\/v1\/centros-custo(\?|$)/;
const ABAS = [
  { nome: "estoque", url: "/estoque/auxiliares?aba=centros" },
  { nome: "financeiro", url: "/financeiro/auxiliares?aba=centros" },
];

test("centros de custo (estoque e financeiro): lista que falha mostra o erro com «Tentar de novo», não o «Nenhum…»", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque } = perfil(info);
  await cadastrarEmpresa(page, "Erro Centros", `tderro.centros.${info.project.name}.${Date.now()}@nitrous.test`);

  for (const a of ABAS) {
    await test.step(`${a.nome}: 500`, async () => {
      // ApiError com status não é repetido pelo query-client: só a 1ª chamada falha e o «Tentar de novo» chega à API
      const f = await falharLista(page, API, 1);
      await page.goto(a.url);
      const erro = page.getByRole("alert").filter({ hasText: "Não foi possível carregar os centros de custo" });
      await expect(erro).toBeVisible();
      await expect(erro).toContainText("Falha simulada");
      await expect(page.getByText("Nenhum centro de custo")).toHaveCount(0);
      await verificaNaTela(erro, `erro de centros de custo (${a.nome})`);
      const tentar = erro.getByRole("button", { name: "Tentar novamente" });
      if (toque) {
        conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);
        await verificaLayout(page, { conteudo: ".empty-state" });
      }
      await tentar.click();
      await expect(page.getByText("Nenhum centro de custo")).toBeVisible();
      await expect(erro).toHaveCount(0);
      expect(f.falhas()).toBe(1);
      await f.parar();
    });
  }
});
