import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { entrar } from "./helpers/empresa";
import { CNPJ_LOJA, configFiscal } from "./helpers/nfse";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// X-41: perfil «Contribuinte exclusivo de IBS/CBS» nas configurações fiscais da loja. Desligado por padrão; a loja normal segue intacta.
// Roda no computador e nos perfis de toque. Nada toca a SEFAZ.

test("perfil exclusivo de IBS/CBS: campo desligado e loja normal intacta", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email, put } = await empresaPorApi(request, { prefixo: "perfil", empresa: "Perfil Exclusivo E2E", nome: "Dono Perfil", base }, info);
  const cfg = await put("/fiscal/config", configFiscal("Perfil Ltda", "Perfil", CNPJ_LOJA, { crt: 3 }));
  expect(cfg).toHaveProperty("perfil_emissor", "normal");

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto("/fiscal/auxiliares?aba=configuracoes");
  const perfil = page.getByRole("switch", { name: "Emitir como contribuinte exclusivo de IBS/CBS" });
  await expect(perfil).toHaveAttribute("aria-checked", "false");
  await expect(page.getByRole("switch", { name: "Vincular pagamento à nota" })).toBeVisible();
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // Salvar sem mexer no perfil mantém a loja normal.
  const resposta = page.waitForResponse((x) => new URL(x.url()).pathname === "/v1/fiscal/config" && x.request().method() === "PUT");
  await page.getByTestId("salvar-config-fiscal").click();
  const salva = await resposta;
  expect(salva.status(), await salva.text()).toBe(200);
  expect(await salva.json()).toHaveProperty("perfil_emissor", "normal");
});
