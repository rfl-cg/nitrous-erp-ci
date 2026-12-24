import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { TEMPO } from "./helpers/tempos";

// A janela que encolhe a quase nada e volta (a captura de tela da página inteira do Chromium faz isso; divisor de tela e rotação também)
// passa pelo modo «celular» com o «Tamanho da tela» limitado a 90% e, na volta, por «computador» por um instante. As medidas da barra de
// salvar (`--vv-h`, `--vv-top`, `--teclado`, ui/viewport-formulario.ts) ficavam com o valor do meio do caminho (1 px de altura): a barra,
// ancorada nelas, saía da tela e o clique em «Salvar» esperava até o tempo acabar (cf09-ip.spec.ts, lote 34).
// Contexto próprio por largura, com toque e sem `isMobile` (o mesmo de cf09-ip.spec.ts), porque é nele que o Chromium encolhe a janela.

for (const largura of [820, 1180]) {
  test(`a barra de salvar fica na tela depois de capturas da página inteira em ${largura}px`, async ({ browser }) => {
    test.setTimeout(TEMPO.fluxo);
    const altura = 1000;
    const ctx = await browser.newContext({ baseURL: test.info().project.use.baseURL, viewport: { width: largura, height: altura }, hasTouch: true, locale: "pt-BR" });
    const page = await ctx.newPage();
    await cadastrarEmpresa(page, "Janela Colapsa", emailUnico("janela", test.info()), { nome: "Dona Janela", titulo: "Dona" });
    await page.goto("/cadastros/funcionarios/novo?completo=1");
    const salvar = page.getByTestId("salvar");
    await expect(salvar).toBeVisible();

    for (let volta = 0; volta < 10; volta++) {
      await page.screenshot({ path: `test-results/viewport-colapsa-${largura}-${volta}.png`, fullPage: true });
      // sem sobra do meio do caminho: as medidas e o zoom acompanham a janela de agora (e a janela voltou ao tamanho de antes)
      await expect
        .poll(() =>
          page.evaluate(() => {
            const r = document.documentElement;
            return { ui: r.dataset.ui, zoom: r.dataset.zoom ?? "100", vvh: parseFloat(r.style.getPropertyValue("--vv-h")), altura: window.innerHeight };
          }),
        )
        .toMatchObject({ ui: "tablet", zoom: "100", vvh: altura, altura });
      const caixa = (await salvar.boundingBox())!;
      expect(caixa.y).toBeGreaterThanOrEqual(0);
      expect(caixa.y + caixa.height).toBeLessThanOrEqual(altura);
    }
    await salvar.click({ trial: true });
    await ctx.close();
  });
}
