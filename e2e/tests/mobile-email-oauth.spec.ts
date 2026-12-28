import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CON-09: e-mails pelo Gmail da loja. Conectar na Central pela autorização no site do Google (o Google é o falso montado em
// /v1/teste/email-oauth, NITROUS_EMAIL_OAUTH_FALSO=1), escolher «Gmail» em Configurações › E-mails e enviar o e-mail de teste.
// Nenhuma chamada real. O nome mobile-*.spec.ts liga os cinco perfis de toque.

test("E-mails pelo Gmail: conectar, escolher e enviar o teste", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const toque = !!info.project.use.hasTouch;
  const api = await empresaPorApi(request, { prefixo: "gmail", empresa: "Gmail E2E", nome: "Operador Gmail", cnpj: "11222333000181", base }, info);

  // já há um SMTP guardado: escolher o Gmail o desliga e muda a versão dele, que o passo 4 precisa reler para salvar
  await api.put("/config/emails", { modo: "proprio", host: process.env.E2E_SMTP_HOST ?? "mailpit", porta: 1025, seguranca: "nenhuma", usuario: "", remetente_email: "contato@loja.nitrous.test", remetente_nome: "Loja" });

  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // 1) sem conta conectada o Gmail não pode ser escolhido
  await page.goto("/configuracoes/emails");
  await page.getByTestId("email-modo-gmail").click();
  await expect(page.getByTestId("email-externo-sem-conta")).toBeVisible();
  await expect(page.getByTestId("email-salvar")).toBeDisabled();

  // 2) conectar na Central (autorização no Google falso)
  await page.goto("/configuracoes/integracoes?app=gmail");
  const gaveta = page.getByRole("dialog", { name: /Integração Gmail/ }).or(page.getByRole("complementary", { name: /Integração Gmail/ }));
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await gaveta.getByTestId("int-conectar").click();
  await expect(page).toHaveURL(/\/configuracoes\/integracoes/);
  await expect(page.getByText("Conta conectada.")).toBeVisible();
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await expect(gaveta).toContainText("loja@nitrous.test");
  await expect(gaveta).not.toContainText("acesso-google");
  if (toque) await semRolagemLateral(page);

  // 3) escolher o Gmail e enviar o teste
  await page.goto("/configuracoes/emails");
  await page.getByTestId("email-modo-gmail").click();
  await expect(page.getByTestId("email-externo-conta")).toContainText("loja@nitrous.test");
  await page.getByTestId("email-externo-nome").fill("Loja E2E");
  await page.getByTestId("email-salvar").click();
  await expect(page.getByText("Os e-mails da empresa passam a ser enviados pelo Gmail")).toBeVisible();
  await page.getByTestId("email-testar").click();
  await page.getByRole("button", { name: "Enviar teste" }).click();
  await expect(page.getByTestId("email-aviso")).toContainText("E-mail de teste enviado de loja@nitrous.test");
  if (toque) await semRolagemLateral(page);

  // 4) voltar ao servidor do Nitrous
  await page.getByTestId("email-modo-sistema").click();
  await page.getByTestId("email-salvar").click();
  await expect(page.getByText("passam a ser enviados pelo servidor do sistema")).toBeVisible();
});
