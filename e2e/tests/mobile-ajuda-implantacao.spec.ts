import { expect, test, type Page } from "@playwright/test";
import { aplicarTema, emTodasAsLarguras, verificaLayout } from "./helpers/layout";
import { irPara } from "./helpers/navegacao";
import { contextoDoPerfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// YT-08 (ajuda da tela) e YT-09 (checklist de implantação no Painel). Roda no desktop e em todos os perfis de toque.
const semAlvoDeToque = { navegacao: ".nao-existe-no-desktop" };

async function abrirAjuda(page: Page, toque: boolean) {
  if (toque) {
    await page.getByTestId("menu-gaveta").click();
    await page.getByTestId("gaveta-ajuda").click();
  } else {
    await page.getByRole("button", { name: "Ajuda", exact: true }).click();
  }
  await expect(page.getByRole("heading", { name: /^Ajuda/ })).toBeVisible();
}

async function fecharAjuda(page: Page) {
  await page.getByRole("button", { name: "Fechar ajuda" }).click();
  await expect(page.getByRole("heading", { name: /^Ajuda/ })).toHaveCount(0);
}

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
  await expect(quadro.getByRole("progressbar", { name: "Etapas concluídas" })).toBeVisible();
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

test("PERM-33: ajuda das telas de acesso exibe o fluxo entregue nos temas claro e escuro", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const toque = !!testInfo.project.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  const email = emailUnico("perm33ajuda", testInfo);
  await cadastrarEmpresa(page, "Empresa PERM33", email, { nome: "Admin PERM33" });

  // Navega pelo menu do sistema até Grupos de acesso e confere ajuda + passo expansível + temas/larguras
  await irPara(page, toque, "Configurações", "Grupos de acesso");
  await expect(page).toHaveURL(/\/configuracoes\/grupos$/);
  await abrirAjuda(page, toque);
  await expect(page.getByText(/Central de acesso da empresa: grupos com matriz tri-estado/)).toBeVisible();
  await page.locator(".ajuda summary", { hasText: "Configurar o perfil de IA e ver gastos" }).click();
  await expect(page.getByText(/não exclui conversas/)).toBeVisible();

  const larguraAtual = page.viewportSize()!.width;
  await emTodasAsLarguras(
    page,
    async () => {
      await verificaLayout(page, toque ? undefined : semAlvoDeToque);
    },
    toque ? { larguras: [larguraAtual], redimensionar: false } : { larguras: [1920, 1366], altura: "atual" },
  );
  await aplicarTema(page, "light");
  await fecharAjuda(page);

  // Confere a ajuda contextual das demais telas entregues de acesso, aprovações, delegação, segurança, agentes e funcionários
  const telas: [string, RegExp, string?][] = [
    ["/cadastros/funcionarios", /código de gerente para liberação presencial/, "Configurar liberação presencial"],
    ["/configuracoes/equipes", /Organiza a árvore de equipes, supervisores e membros/, "Criar e reorganizar equipes"],
    ["/configuracoes/alcada", /Define o valor \(e o desconto médio, na venda\)/, "Criar uma regra com níveis e substitutos"],
    ["/configuracoes/delegacoes", /Transfere parte do seu acesso a outra pessoa por até 30 dias/, "Criar ou revogar uma delegação"],
    ["/configuracoes/seguranca", /trilha de acesso com verificação de integridade/, "Consultar a trilha e revisar emergências"],
    ["/configuracoes/chaves-api", /A chave nunca tem mais permissões do que quem a criou/, "Criar uma chave com lista de IPs"],
    ["/configuracoes/chaves-api", /A chave nunca tem mais permissões do que quem a criou/, "Conectar um agente com a chave"],
    ["/configuracoes/aprovacoes-mcp", /Os limites são contados para quem solicitou/, "Revisar e aprovar um pedido"],
    ["/configuracoes/aplicativos", /os de todas as pessoas da empresa/, "Conectar um aplicativo (OAuth)"],
  ];

  for (const [rota, texto, passo] of telas) {
    await page.goto(rota);
    await abrirAjuda(page, toque);
    await expect(page.getByText(texto)).toBeVisible();
    if (passo) {
      const resumo = page.locator(".ajuda summary", { hasText: passo });
      await expect(resumo).toBeVisible();
      await resumo.click();
    }
    await fecharAjuda(page);
  }

  await context.close();
});
