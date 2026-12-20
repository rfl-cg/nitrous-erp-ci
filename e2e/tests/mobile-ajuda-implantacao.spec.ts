import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// YT-08 (ajuda da tela) e YT-09 (checklist de implantação no Painel). Roda no desktop e em todos os perfis de toque.
const semAlvoDeToque = { navegacao: ".nao-existe-no-desktop" };

test("checklist de implantação marca sozinho e oculta com Desfazer; a ajuda abre por botão, atalho ou menu", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const projeto = testInfo.project;
  const toque = !!projeto.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  const email = emailUnico("yt0809", testInfo);
  await cadastrarEmpresa(page, "Empresa YT0809", email, { nome: "Admin YT0809" });

  // ---- YT-09: o quadro aparece no topo do Painel, com os 8 passos do administrador ----
  const quadro = page.getByTestId("pn-implantacao");
  await expect(quadro).toBeVisible();
  await expect(quadro.getByText(/\d+ de 8 passos/)).toBeVisible();
  await expect(quadro.getByRole("progressbar", { name: "Passos feitos" })).toBeVisible();
  await expect(quadro.getByRole("link", { name: /^Fazer agora: / })).toHaveCount(1); // só o próximo passo leva «Fazer agora»
  const clientes = quadro.locator('[data-passo="clientes"]');
  await expect(clientes).toHaveAttribute("data-feito", "false");
  await verificaLayout(page, toque ? undefined : semAlvoDeToque);

  // cadastra um cliente pela API e volta ao Painel: o passo marca sozinho
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const r = await page.request.post("/v1/clientes", { headers: h, data: { tipo_pessoa: "PJ", nome: "Cliente YT09", razao_social: "Cliente YT09 Ltda", email: `cli.${projeto.name}.${Date.now()}@nitrous.test` } });
  expect(r.ok(), await r.text()).toBeTruthy();
  await page.reload();
  await expect(page.getByTestId("pn-implantacao").locator('[data-passo="clientes"]')).toHaveAttribute("data-feito", "true");

  // plano de contas já vem pronto: só marca com «Marcar como revisado» (ou ao mexer no cadastro)
  const plano = page.getByTestId("pn-implantacao").locator('[data-passo="plano_contas"]');
  await expect(plano).toHaveAttribute("data-feito", "false");
  await plano.getByRole("button", { name: /^Marcar como revisado/ }).click();
  await expect(plano).toHaveAttribute("data-feito", "true");

  // ocultar com «Desfazer»
  await page.getByRole("button", { name: "Opções do checklist" }).click();
  await page.getByRole("button", { name: "Ocultar do Painel" }).click();
  await expect(page.getByTestId("pn-implantacao")).toHaveCount(0);
  await page.getByRole("button", { name: "Desfazer" }).click();
  await expect(page.getByTestId("pn-implantacao")).toBeVisible();

  // ---- YT-08: a ajuda ----
  if (toque) {
    await page.getByTestId("menu-gaveta").click();
    await page.getByTestId("gaveta-ajuda").click();
  } else {
    await page.getByRole("button", { name: "Ajuda", exact: true }).click();
  }
  await expect(page.getByRole("heading", { name: /^Ajuda/ })).toBeVisible();
  await expect(page.getByText("O Painel reúne os números do período")).toBeVisible();
  // IA-01: a ajuda virou porta de entrada do painel do Assistente (sem campo de pergunta próprio)
  await expect(page.getByRole("region", { name: "Perguntar ao Assistente" })).toBeVisible();
  await verificaLayout(page, toque ? undefined : semAlvoDeToque);
  await page.getByRole("button", { name: "Fechar ajuda" }).click();
  await expect(page.getByRole("heading", { name: /^Ajuda/ })).toHaveCount(0);

  // rota sem texto escrito mostra o aviso e os atalhos; «?» abre e fecha (só com teclado)
  await page.goto("/notificacoes/preferencias");
  if (!toque) {
    await expect(page.getByRole("heading", { level: 1, name: /Preferências/ })).toBeVisible();
    await page.waitForTimeout(500);
    await page.keyboard.press("?");
    await expect(page.getByRole("heading", { name: /^Ajuda/ })).toBeVisible();
    await page.keyboard.press("?");
    await expect(page.getByRole("heading", { name: /^Ajuda/ })).toHaveCount(0);
  }
  await context.close();
});
