// Ajudantes para os testes de tela do estoque no celular (CEL-12). No computador e no tablet delegam ao fluxo atual.
import { expect, type Page } from "@playwright/test";

/** Define a quantidade de um produto em ajuste/transferência no celular (Stepper) ou no computador/tablet (input direto). */
export async function definirQtdEstoque(page: Page, celular: boolean, nomeProduto: string, valor: string) {
  if (!celular) {
    await page.getByLabel(`Quantidade de ${nomeProduto}`).fill(valor);
    return;
  }
  const grupo = page.getByRole("group", { name: `Quantidade de ${nomeProduto}` });
  await grupo.getByTestId("campo-qtd").click();
  const campo = grupo.getByTestId("campo-qtd-campo");
  await campo.fill(valor);
  await campo.press("Enter");
}

/** Salva ajuste: no celular passa pela folha de confirmação (`confirmar-ajuste`); no computador/tablet salva direto. */
export async function salvarAjuste(page: Page, celular: boolean) {
  await page.getByTestId("salvar-ajuste").click();
  if (celular) {
    const folha = page.getByTestId("folha-confirmar-ajuste");
    await expect(folha).toBeVisible();
    await folha.getByTestId("confirmar-ajuste").click();
  }
}

/** Salva transferência: no celular passa pela folha de confirmação (`confirmar-transferencia`); no computador/tablet salva direto. */
export async function salvarTransferencia(page: Page, celular: boolean) {
  await page.getByTestId("salvar-transferencia").click();
  if (celular) {
    const folha = page.getByTestId("folha-confirmar-transferencia");
    await expect(folha).toBeVisible();
    await folha.getByTestId("confirmar-transferencia").click();
  }
}

/** Troca a loja de destino na nova transferência (folha no celular, select no computador/tablet). */
export async function escolherDestinoTransferencia(page: Page, celular: boolean, nomeLoja: string) {
  if (!celular) {
    await page.getByLabel("Loja de destino", { exact: true }).selectOption({ label: nomeLoja });
    return;
  }
  await page.getByTestId("tr-alterar-destino").click();
  await page.getByRole("dialog", { name: "Loja de destino" }).getByRole("button", { name: nomeLoja, exact: true }).click();
}
