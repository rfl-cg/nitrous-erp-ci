import { cadastrarConfirmado } from "./helpers/confirmacao-email";
import { expect, test, type Locator, type Page } from "@playwright/test";
import { randomUUID } from "node:crypto";
import { SENHA } from "./helpers/empresa";
import { emTodasAsLarguras } from "./helpers/layout";
import { parteDaNota } from "./helpers/nota-celular";

async function conferirLinha(page: Page, campo: Locator, larguras: number[]) {
  const linha = campo.locator("..");
  await expect(linha).toHaveCSS("display", "flex");
  await emTodasAsLarguras(page, async ({ width: largura }) => {
    const caixa = await linha.boundingBox();
    const controle = await campo.boundingBox();
    expect(caixa && controle && caixa.x >= 0 && caixa.x + caixa.width <= largura &&
      controle.x >= caixa.x && controle.x + controle.width <= caixa.x + caixa.width).toBeTruthy();
  }, { larguras });
}

test("cadastro e nota avulsa permitem marcar órgão público", async ({ browser, isMobile, hasTouch, viewport }) => {
  const page = await browser.newPage({ isMobile, hasTouch, viewport: hasTouch ? viewport : { width: 1920, height: 900 } });
  try {
    const cadastro = await cadastrarConfirmado(page.request, "/v1/auth/cadastro", {
      data: { empresa: "Mercado Bahia", nome: "Admin Bahia", email: `orgao-${randomUUID()}@nitrous.test`, senha: SENHA },
    });
    expect(cadastro.ok(), await cadastro.text()).toBeTruthy();
    const primeiroAcesso = await page.request.post("/v1/primeiro-acesso/encerrar", {
      headers: { Authorization: `Bearer ${(await cadastro.json()).access_token}` },
      data: { acao: "dispensar" },
    });
    expect(primeiroAcesso.status()).toBe(204);

    const larguras = hasTouch ? [page.viewportSize()!.width] : [1920, 1366];
    await page.goto("/cadastros/clientes/novo?completo=1");
    const entidade = page.getByRole("switch", { name: "Entidade da administração pública" });
    await expect(entidade).toHaveAttribute("aria-checked", "false");
    await conferirLinha(page, entidade, larguras);
    await entidade.click();
    await expect(entidade).toHaveAttribute("aria-checked", "true");
    await page.getByRole("radio", { name: /Pessoa física/ }).click();
    await expect(entidade).toHaveCount(0);
    await page.getByRole("radio", { name: /Pessoa jurídica/ }).click();
    await expect(entidade).toHaveAttribute("aria-checked", "false");

    await page.goto("/fiscal/nfce/novo");
    await parteDaNota(page, "Destinatário");
    const destinatario = page.getByRole("switch", { name: "Destinatário da administração pública" });
    await expect(destinatario).toHaveAttribute("aria-checked", "false");
    await conferirLinha(page, destinatario, larguras);
    await destinatario.click();
    await expect(destinatario).toHaveAttribute("aria-checked", "true");
    await destinatario.click();
    await expect(destinatario).toHaveAttribute("aria-checked", "false");
  } finally {
    await page.close();
  }
});
