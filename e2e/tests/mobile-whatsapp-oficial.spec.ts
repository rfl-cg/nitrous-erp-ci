import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { perfil } from "./helpers/perfil";
import { semRolagemLateral } from "./helpers/layout";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// WhatsApp oficial (Meta Cloud API): conectar a conta na Central de integrações, ver o endereço do webhook e os modelos aprovados e
// escolher o provedor em Canais de mensagem. A Graph API é o falso montado em /v1/teste/whatsapp-graph (nenhuma chamada real; token
// e2e-meta-token, número 100200300100, WABA 900800700600). Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os cinco).

test("WhatsApp oficial: conectar, ver webhook e modelos e escolher o provedor", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const { toque } = perfil(info);
  const api = await empresaPorApi(request, { prefixo: "waoficial", empresa: "WhatsApp Oficial E2E", nome: "Operador WhatsApp", cnpj: "11222333000181", base }, info);
  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  await page.goto("/configuracoes/integracoes?app=whatsapp_oficial");
  const gaveta = page.getByRole("dialog", { name: /WhatsApp/ }).or(page.getByRole("complementary", { name: /WhatsApp/ }));
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await gaveta.getByTestId("int-conectar").click();

  // 1) token errado: a Meta (o falso) recusa e nada é guardado
  await gaveta.getByLabel(/ID do número de telefone/).fill("100200300100");
  await gaveta.getByLabel(/ID da conta do WhatsApp Business/).fill("900800700600");
  await gaveta.getByLabel(/Token de acesso/).fill("token-que-nao-existe");
  await gaveta.getByLabel(/Segredo do aplicativo/).fill("segredo-do-aplicativo-e2e");
  await gaveta.getByLabel(/Token de verificação/).fill("verify-token-e2e-0123456789");
  await gaveta.getByRole("button", { name: "Conectar", exact: true }).click();
  await expect(gaveta.getByText(/token/i).first()).toBeVisible();
  await expect(gaveta).not.toContainText("token-que-nao-existe");

  // 2) token certo: conecta e os segredos não voltam na tela
  await gaveta.getByLabel(/Token de acesso/).fill("e2e-meta-token");
  await gaveta.getByRole("button", { name: "Conectar", exact: true }).click();
  await expect(page.getByText("Conectada.")).toBeVisible();
  await expect(gaveta).not.toContainText("e2e-meta-token");
  await expect(gaveta).not.toContainText("segredo-do-aplicativo-e2e");

  // 3) o painel do WhatsApp oficial: webhook e os modelos da conta (um aprovado, um em análise)
  const painel = gaveta.getByTestId("wa-oficial-config");
  await expect(painel).toBeVisible();
  await expect(painel.getByTestId("wa-oficial-webhook")).toBeVisible();
  const modelos = painel.getByTestId("wa-oficial-modelos");
  await expect(modelos).toContainText("pedido_enviado");
  await expect(modelos).toContainText("Aprovado");
  await expect(modelos).toContainText("oferta_natal");
  if (toque) await semRolagemLateral(page);

  // 4) escolher o provedor no canal de WhatsApp
  await page.goto("/configuracoes/canais-mensagem");
  const sel = page.getByLabel(/Provedor do WhatsApp/);
  await expect(sel).toBeVisible();
  await expect(sel.locator("option", { hasText: "WhatsApp oficial (Meta)" })).toHaveCount(1);
  if (toque) await semRolagemLateral(page);
});
