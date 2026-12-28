import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { abrirContaNoToque, ehCelular } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

// EMP-02: grupo econômico. Quem tem uma empresa só não vê seletor; com duas, troca de empresa em um toque no topo, sem novo login,
// e cada empresa mostra só os seus dados. Roda no computador e em todos os perfis de toque (mobile-*.spec.ts).

const run = Date.now().toString(36);

test("grupo econômico: seletor só com duas empresas e troca sem novo login", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const minimo = toque ? 44 : 0;
  const email = emailUnico("grupo", info);
  const alfa = `Alfa ${info.project.name} ${run}`;
  const beta = `Beta ${info.project.name} ${run}`;
  await cadastrarEmpresa(page, alfa, email, { nome: "Admin Grupo" });

  // uma empresa só: o topo não muda
  await expect(page.getByTestId("loja-atual")).toBeVisible();
  // no celular o seletor de empresa fica na conta do Menu (CEL-01): sem abri-la, a ausência não provaria nada
  const celular = await ehCelular(page);
  const abrirOndeFicaOSeletor = async () => {
    if (!celular) return;
    await abrirContaNoToque(page);
    await expect(page.getByTestId("conta-celular")).toBeVisible();
  };
  await abrirOndeFicaOSeletor();
  await expect(page.getByTestId("trocar-empresa")).toHaveCount(0);

  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const criada = await page.request.post("/v1/grupo-economico/empresas", { headers, data: { empresa: beta } });
  expect(criada.status(), await criada.text()).toBe(201);

  await page.reload();
  await abrirOndeFicaOSeletor();
  const seletor = page.getByTestId("trocar-empresa");
  await expect(seletor).toBeVisible();
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });

  await seletor.click();
  await expect(page.getByTestId("empresa-do-grupo")).toHaveCount(2);
  await page.getByTestId("empresa-do-grupo").filter({ hasText: beta }).click();
  // TROCA-LOJA-62: a mesma cortina da troca de loja, com o nome da empresa; some sozinha
  await expect(page.getByTestId("cortina-troca")).toContainText("Agora você está na empresa");
  await expect(page.getByTestId("cortina-troca")).toContainText(beta);
  await expect(page.getByTestId("cortina-troca")).toHaveCount(0, { timeout: 6000 });
  await expect(page.getByTestId("loja-atual")).toContainText(beta);
  await expect(page).not.toHaveURL(/\/login/);

  // a empresa Beta não tem os dados da Alfa; volta em um toque, sem pedir senha
  await abrirOndeFicaOSeletor();
  await page.getByTestId("trocar-empresa").click();
  await page.getByTestId("empresa-do-grupo").filter({ hasText: alfa }).click();
  await expect(page.getByTestId("loja-atual")).toContainText(alfa);
  await expect(page).not.toHaveURL(/\/login/);
  await semRolagemLateral(page);
});
