import { expect, type Locator } from "@playwright/test";

/**
 * A miniatura da célula é um quadrado de 40 px (`.mini` sozinho é o estilo de campo pequeno e espremia a foto). Onde o alvo é a linha de
 * produto (`.lp`, a lista do celular), vale o tamanho do padrão (docs/DESIGN-UI.md §2): 72 px, ou 64 px com o menos/mais ao lado e em
 * telas de até 374 px.
 */
export async function miniatura(alvo: Locator, onde: string, comImagem = true) {
  const foto = alvo.getByTestId("campo-foto");
  await foto.scrollIntoViewIfNeeded(); // a foto só baixa perto da tela
  await expect(foto.locator(comImagem ? "img" : "svg")).toBeVisible();
  const lado = await alvo.evaluate((e) => (!e.matches(".lp") ? 40 : e.matches(".lp-com-controle") || window.innerWidth <= 374 ? 64 : 72));
  for (const caixa of comImagem ? [foto, foto.locator("img")] : [foto]) {
    await expect.poll(() => caixa.evaluate((e) => [(e as HTMLElement).offsetWidth, (e as HTMLElement).offsetHeight]), { message: onde }).toEqual([lado, lado]);
  }
}
