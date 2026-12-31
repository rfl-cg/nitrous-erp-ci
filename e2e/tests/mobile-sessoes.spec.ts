import { expect, test } from "@playwright/test";
import { API_BASE } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar, SENHA } from "./helpers/empresa";
import { semRolagemLateral, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { abrirContaNoToque, botaoDoMenu } from "./helpers/navegacao";

// SES-01: «Aparelhos e sessões» em Segurança. A mesma pessoa tem sessões abertas pela API; a tela lista, encerra uma e depois as outras.
// Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os três); nada amarra a asserção ao nome do perfil.

test("segurança: aparelhos e sessões — encerrar uma e encerrar as outras", async ({ page, request }, info) => {
  const { email } = await empresaPorApi(request, { prefixo: "sessoes", empresa: "Sessões E2E", nome: "Operador Sessões", base: API_BASE }, info);
  const refreshes: string[] = [];

  // mais duas sessões da mesma pessoa, de navegadores diferentes
  for (const ua of ["Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 Chrome/126.0.0.0 Mobile Safari/537.36", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/126.0.0.0 Safari/537.36"]) {
    const x = await request.post(API_BASE + "/v1/auth/login?modo=token", { data: { email, senha: SENHA }, headers: { "User-Agent": ua } });
    expect(x.ok(), await x.text()).toBeTruthy();
    refreshes.push((await x.json()).refresh_token as string);
  }
  const renova = async (rt: string) => (await request.post(API_BASE + "/v1/auth/refresh?modo=token", { data: { refresh_token: rt } })).status();

  await entrar(page, email, { exato: true, titulo: "Operador" });

  await page.goto("/configuracoes/seguranca?aba=sessoes");
  const linhas = page.getByTestId("sessao-linha");
  await expect(linhas).toHaveCount(4); // cadastro, dois logins pela API e o navegador da tela
  await expect(page.locator('[data-testid="sessao-linha"][data-atual="1"]')).toHaveCount(1);
  await expect(page.locator('[data-testid="sessao-linha"][data-atual="1"]')).toContainText("Este aparelho");
  await expect(page.getByTestId("sessoes-lista")).toContainText("Chrome em Android");
  await expect(page.getByTestId("sessoes-lista")).toContainText("Chrome em Windows");
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true });

  // encerrar uma: pede confirmação; cancelar não encerra
  const outra = page.locator('[data-testid="sessao-linha"][data-atual="0"]').first();
  await outra.getByRole("button", { name: /Encerrar a sessão/ }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Cancelar" }).click();
  await expect(linhas).toHaveCount(4);
  await outra.getByRole("button", { name: /Encerrar a sessão/ }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Encerrar", exact: true }).click();
  await expect(linhas).toHaveCount(3);

  // encerrar as outras: sobra só o navegador da tela
  await page.getByRole("button", { name: "Encerrar as outras" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Encerrar as outras" }).click();
  await expect(linhas).toHaveCount(1);
  await expect(page.locator('[data-testid="sessao-linha"][data-atual="1"]')).toHaveCount(1);
  await expect(page.getByRole("button", { name: "Encerrar as outras" })).toHaveCount(0);
  for (const rt of refreshes) expect(await renova(rt)).toBe(401);

  // a tela continua aberta e sem rolagem lateral
  await page.reload();
  await expect(linhas).toHaveCount(1);
  await semRolagemLateral(page);
});

test("sessões: quem não tem permissão de segurança acha a lista pelo menu da conta e vê só ela", async ({ page, request }, info) => {
  const dono = await empresaPorApi(request, { prefixo: "sessoes-dono", empresa: "Sessões Menu E2E", nome: "Dono Sessões", base: API_BASE }, info);
  const lojas = await dono.get("/lojas");
  const grupo = (await dono.post("/grupos-acesso", { nome: "Só clientes", permissoes: ["cadastros.clientes.ver"] })).id as string;
  const colega = `colega.${dono.email}`;
  await dono.post("/funcionarios", {
    nome: "Colega Comum",
    email: colega,
    lojas: [lojas[0].id],
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: true, grupo_id: grupo, senha: SENHA },
  });
  // outra sessão da mesma pessoa, para encerrar pela tela
  const o = await request.post(API_BASE + "/v1/auth/login?modo=token", { data: { email: colega, senha: SENHA } });
  expect(o.ok(), await o.text()).toBeTruthy();
  const outro = (await o.json()).refresh_token as string;

  await entrar(page, colega, { exato: true });
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

  // toque: pela gaveta; computador: pelo menu da conta
  if (perfil(info).toque) {
    await expect(botaoDoMenu(page)).toBeVisible();
    await abrirContaNoToque(page);
    await page.getByTestId("gaveta-sessoes").click();
  } else {
    await page.getByTestId("menu-conta").click();
    await page.getByTestId("aparelhos-sessoes").click();
  }
  await expect(page).toHaveURL(/aba=sessoes/);
  await expect(page.getByRole("heading", { level: 1, name: "Aparelhos e sessões" })).toBeVisible();
  await expect(page.locator(".seg-abas")).toHaveCount(0); // nenhuma aba de Segurança que responda 403 (a barra das configurações segue com «Aplicativos conectados», aberta a todos)
  const linhas = page.getByTestId("sessao-linha");
  await expect(linhas).toHaveCount(2);
  await page.locator('[data-testid="sessao-linha"][data-atual="0"]').getByRole("button", { name: /Encerrar a sessão/ }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Encerrar", exact: true }).click();
  await expect(linhas).toHaveCount(1);
  expect((await request.post(API_BASE + "/v1/auth/refresh?modo=token", { data: { refresh_token: outro } })).status()).toBe(401);
  await semRolagemLateral(page);
});
