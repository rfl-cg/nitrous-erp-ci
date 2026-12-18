import { expect, test } from "@playwright/test";
import { semRolagemLateral, emTodasAsLarguras } from "./helpers/layout";
import { cadastrarEmpresa } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

test("salva e desliga o valor líquido nas configurações fiscais da loja", async ({ browser, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const ctx = await contextoDoPerfil(browser, info, { viewportPadrao: { width: 1366, height: 850 } });
  try {
    const page = await ctx.newPage();
    await cadastrarEmpresa(page, "Fiscal Valor Líquido", `valor-liquido.${crypto.randomUUID()}@nitrous.test`, { nome: "Admin fiscal" });
    await page.goto("/fiscal/auxiliares?aba=configuracoes");

    const opcao = page.getByRole("switch", { name: "Emitir valor líquido" });
    const crt = page.getByLabel("Regime tributário", { exact: true });
    await crt.selectOption("1");
    await expect(opcao).toHaveCount(0);
    await crt.selectOption("3");
    await expect(opcao).toHaveAttribute("aria-checked", "false");
    await emTodasAsLarguras(page, async ({ width }) => {
      await expect(page.getByText(/Ative após confirmar o cálculo com seu contador/)).toBeVisible();
      const box = await opcao.boundingBox();
      expect(box!.x).toBeGreaterThanOrEqual(0);
      expect(box!.x + box!.width).toBeLessThanOrEqual(width);
      if (isMobile || hasTouch) {
        expect(box!.height).toBeGreaterThanOrEqual(44);
        expect(box!.width).toBeGreaterThanOrEqual(44);
      }
      await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1 });
    }, { larguras: hasTouch ? [page.viewportSize()!.width] : [1366, 1920], altura: "atual" });

    for (const ligado of [true, false]) {
      await opcao.click();
      const resposta = page.waitForResponse((r) =>
        new URL(r.url()).pathname === "/v1/fiscal/config" && r.request().method() === "PUT",
      );
      await page.getByTestId("salvar-config-fiscal").click();
      const r = await resposta;
      expect(r.status(), await r.text()).toBe(200);
      expect(await r.json()).toHaveProperty("valor_liquido", ligado);
      await page.reload();
      await expect(opcao).toHaveAttribute("aria-checked", String(ligado));
    }
  } finally {
    await ctx.close();
  }
});
