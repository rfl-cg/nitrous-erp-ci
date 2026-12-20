import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";

// S-09: alertas de segurança. Senhas erradas na API geram o alerta; a lista mostra, a configuração desliga um tipo e a escolha volta do servidor.
// Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os três).

test("segurança: alerta de senhas erradas na lista e configuração salva", async ({ page, request }, info) => {
  const { email } = await empresaPorApi(request, { prefixo: "seguranca", empresa: "Segurança E2E", nome: "Operador Segurança", base }, info);

  // cinco senhas erradas seguidas da mesma conta: o alerta nasce uma vez só
  for (let i = 0; i < 6; i++) {
    const x = await request.post(base + "/v1/auth/login", { data: { email, senha: "senha-errada-xyz" } });
    expect(x.status()).toBe(401);
  }

  await entrar(page, email, { exato: true, titulo: "Operador" });

  await page.goto("/configuracoes/seguranca");
  await expect(page.getByRole("heading", { level: 1, name: "Segurança" })).toBeVisible();
  const linha = page.getByTestId("seg-linha").filter({ hasText: "Senhas erradas na conta de Operador Segurança" });
  await expect(async () => {
    await page.reload();
    await expect(linha).toHaveCount(1, { timeout: 3000 });
  }).toPass({ timeout: 20_000 });
  await expect(linha).toContainText("Alta");
  await expect(linha).not.toContainText("senha-errada-xyz");
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true });

  // configuração: desliga um tipo, salva e a escolha volta ao recarregar
  await page.getByRole("tab", { name: "Quem recebe e o quê" }).click();
  const chaves = page.getByRole("switch", { name: /Receber: Chave de API criada/ });
  await expect(chaves).toHaveAttribute("aria-checked", "true");
  await chaves.click();
  await page.getByTestId("seg-salvar").click();
  await expect(page.getByText("Configuração de segurança salva.")).toBeVisible();
  await page.reload();
  await expect(page.getByRole("switch", { name: /Receber: Chave de API criada/ })).toHaveAttribute("aria-checked", "false");
  await expect(page.getByRole("switch", { name: /Receber: Tentativas de senha errada/ })).toHaveAttribute("aria-checked", "true");
  // sem rolagem lateral
  await semRolagemLateral(page);
});

// PERM-27: a trilha de acesso da empresa e «meu histórico de acesso». Mudar a guarda grava uma linha de política; a verificação confere a cadeia.
test("segurança: trilha de acesso mostra a mudança, verifica a cadeia e há histórico próprio", async ({ page, request }, info) => {
  const { email } = await empresaPorApi(request, { prefixo: "trilha", empresa: "Trilha E2E", nome: "Auditor Trilha", base }, info);
  await entrar(page, email, { exato: true, titulo: "Auditor" });
  await page.goto("/configuracoes/seguranca?aba=trilha");
  await expect(page.getByTestId("trilha-acesso")).toBeVisible();
  await page.getByRole("spinbutton", { name: "Meses de guarda" }).or(page.getByLabel("Meses de guarda")).fill("24");
  await page.getByTestId("trilha-guardar").click();
  await expect(page.getByText("Guarda da trilha salva.")).toBeVisible();
  const linha = page.getByTestId("trilha-linha").filter({ hasText: "Mudou a política de acesso" });
  await expect(async () => {
    await page.getByRole("combobox", { name: "Evento" }).selectOption("politica");
    await expect(linha.first()).toBeVisible({ timeout: 3000 });
  }).toPass({ timeout: 20_000 });
  await expect(linha.first()).toContainText("Guarda da trilha alterada");
  await page.getByTestId("trilha-verificar").click();
  await expect(page.getByTestId("trilha-resultado")).toContainText("Íntegra");
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true });
  await semRolagemLateral(page);
  // cada pessoa vê o próprio histórico junto das sessões
  await page.goto("/configuracoes/seguranca?aba=sessoes");
  await expect(page.getByTestId("meu-historico-acesso")).toBeVisible();
  await semRolagemLateral(page);
});
