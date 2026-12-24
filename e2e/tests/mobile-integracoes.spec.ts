import { empresaPorApi } from "./helpers/api-empresa";
import { lerFixture } from "./helpers/certificado";
import { medirLayout } from "./helpers/layout";
import { contaBancaria } from "./helpers/financeiro-api";
import { expect, test, type Page } from "@playwright/test";
import { gavetaDoMenu } from "./helpers/navegacao";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// INT-00: Central de integrações (design/integracoes-preview.html). Abrir pelo dock (computador) ou pela gaveta (toque), filtrar,
// abrir o cartão do Mercado Livre (lido do módulo de canais), o do Inter já conectado, o do Mercado Pago disponível e mandar uma
// sugestão. Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os cinco).

async function abrirPelaNavegacao(page: Page, toque: boolean) {
  if (toque) {
    await page.getByTestId("menu-gaveta").click();
    await gavetaDoMenu(page).getByRole("link", { name: "Integrações" }).click();
  } else {
    await page.locator("nav.dock").getByRole("link", { name: "Integrações" }).click();
  }
  await expect(page).toHaveURL(/\/configuracoes\/integracoes/);
}

test("Central de integrações: abrir, filtrar, ver os cartões e sugerir", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const toque = !!info.project.use.hasTouch;
  const { email, get, put, resposta } = await empresaPorApi(request, { prefixo: "integracoes", empresa: "Integrações E2E", nome: "Operador Integrações", cnpj: "11222333000181", base }, info);
  // o Inter já conectado (banco simulado do servidor): a Central lê o estado da tabela do módulo financeiro
  const conta = await contaBancaria({ get });
  await put(`/financeiro/contas-bancarias/${conta}`, { nome: "Inter PJ", banco: "Banco Inter", agencia: "0001", conta: "1234567-8" });
  await put(`/financeiro/contas-bancarias/${conta}/api`, { banco: "077", ambiente: "sandbox", client_id: "e2e-client-WXYZ", client_secret: "e2e-segredo-central", certificado_pem: lerFixture("inter-teste.crt"), chave_pem: lerFixture("inter-teste.key"), usa_cobranca: true, usa_pix: true, usa_extrato: true, ativo: true });

  await entrar(page, email, { exato: true, titulo: "Operador" });

  // 1) ícone próprio no dock (computador) ou item na gaveta (toque)
  await abrirPelaNavegacao(page, toque);
  await expect(page.getByRole("heading", { level: 1, name: "Integrações" })).toBeVisible();
  const lista = page.getByTestId("int-lista");
  await expect(lista.getByTestId("int-app-mp")).toBeVisible();
  await expect(page.getByText("Pedem atenção")).toBeVisible();
  // a Central não estoura a largura no toque
  // (alvos de 44 px só valem no toque; no computador confere só que a página não rola para o lado)
  const problemas = await medirLayout(page, { formularios: true });
  expect(toque ? problemas : problemas.filter((x) => x.startsWith("rolagem"))).toEqual([]);


  // 2) o Inter aparece conectado (lido da conta bancária) e o Mercado Livre, disponível
  const inter = lista.getByTestId("int-app-inter");
  await expect(inter).toContainText("Conectada");
  await expect(lista.getByTestId("int-app-ml")).toContainText("Disponível");

  // 3) filtros: busca, categoria e situação
  await page.getByRole("searchbox", { name: "Buscar integração" }).fill("melhor");
  await expect(lista.getByTestId("int-app-me")).toBeVisible();
  await expect(lista.getByTestId("int-app-mp")).toHaveCount(0);
  await page.getByRole("searchbox", { name: "Buscar integração" }).fill("");
  await page.getByRole("button", { name: /^Logística/ }).click();
  await expect(lista.getByTestId("int-app-me")).toBeVisible();
  await expect(lista.getByTestId("int-app-inter")).toHaveCount(0);
  await page.getByRole("button", { name: /^Todas/ }).click();
  await page.getByLabel("Situação").selectOption("requer_contrato");
  await expect(lista.getByTestId("int-app-serasa")).toBeVisible();
  await expect(lista.getByTestId("int-app-mp")).toHaveCount(0);
  await page.getByRole("button", { name: "Limpar filtros" }).first().click();
  // o MDF-e já é emitido pelo Fiscal: aparece como Disponível, sem «Avisar-me», e leva à tela dele
  await expect(lista.getByTestId("int-app-mdfe")).toContainText("Disponível");
  await expect(lista.getByTestId("int-app-mdfe")).not.toContainText("Em breve");

  // 4) cartão do Inter (conectado) na gaveta: leva de volta à conta bancária, sem credencial na tela
  await inter.click();
  const gaveta = page.getByRole("dialog", { name: /Integração Banco Inter/ }).or(page.getByRole("complementary", { name: /Integração Banco Inter/ }));
  await expect(gaveta).toBeVisible();
  await expect(gaveta).toContainText("Boleto com Pix");
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await expect(gaveta).toContainText("Inter PJ");
  await expect(gaveta).not.toContainText("e2e-segredo-central");
  await expect(gaveta.getByRole("link", { name: /Abrir a conta bancária/ })).toBeVisible();
  await page.keyboard.press("Escape");

  // 5) cartão do Mercado Livre: texto do que faz e o que precisa
  await lista.getByTestId("int-app-ml").click();
  const gavetaMl = page.getByRole("dialog", { name: /Integração Mercado Livre/ }).or(page.getByRole("complementary", { name: /Integração Mercado Livre/ }));
  await expect(gavetaMl).toContainText("Conta de vendedor do Mercado Livre");
  await page.keyboard.press("Escape");

  // 6) Mercado Pago disponível: detalhe e conexão pronta (o E2E sobe o aplicativo do Mercado Pago falso: MP-01)
  await lista.getByTestId("int-app-mp").click();
  const gavetaMp = page.getByRole("dialog", { name: /Integração Mercado Pago/ }).or(page.getByRole("complementary", { name: /Integração Mercado Pago/ }));
  await expect(gavetaMp).toContainText("Link de pagamento");
  await expect(gavetaMp).toContainText("Nenhum dado de cartão passa pelo Nitrous");
  await gavetaMp.getByRole("tab", { name: "Conexão" }).click();
  await expect(gavetaMp.getByTestId("int-conectar")).toBeVisible();
  await page.keyboard.press("Escape");

  // 7) sugerir uma integração
  await page.getByTestId("int-sugerir").click();
  await page.getByTestId("int-sug-nome").fill("Asaas");
  await page.getByTestId("int-enviar-sugestao").click();
  await expect(page.getByText("Sugestão enviada")).toBeVisible();
  const lido = await resposta("GET", "/integracoes/sugestoes");
  expect(lido.status()).toBe(403); // o administrador de uma empresa não lê as sugestões
});
