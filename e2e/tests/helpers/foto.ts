import { expect, type Locator } from "@playwright/test";

/** A miniatura da célula é um quadrado de 40 px (`.mini` sozinho é o estilo de campo pequeno e espremia a foto). */
export async function miniatura(alvo: Locator, onde: string, comImagem = true) {
  const foto = alvo.getByTestId("campo-foto");
  await foto.scrollIntoViewIfNeeded(); // a foto só baixa perto da tela
  await expect(foto.locator(comImagem ? "img" : "svg")).toBeVisible();
  for (const caixa of comImagem ? [foto, foto.locator("img")] : [foto]) {
    await expect.poll(() => caixa.evaluate((e) => [(e as HTMLElement).offsetWidth, (e as HTMLElement).offsetHeight]), { message: onde }).toEqual([40, 40]);
  }
}
