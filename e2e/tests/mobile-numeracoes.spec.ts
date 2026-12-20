import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";

// CF-06: tela única de numerações. Roda no desktop e nos perfis de toque (nome mobile-*.spec.ts, veja playwright.config.ts).

const run = Date.now().toString(36);

test.describe.serial("Numerações em uma tela", () => {
  let page: Page;
  let ctx: BrowserContext;
  let h: { Authorization: string };
  const campo = (nome: string) => page.getByLabel(`Último número de ${nome}`);
  // alvos de 44 px e rolagem lateral só valem no toque; no desktop mede só a rolagem lateral
  const layout = () => (test.info().project.use.hasTouch ? verificaLayout(page) : verificaLayout(page, { navegacao: ".nunca" }));
  const clicar = (alvo: ReturnType<Page["locator"]>) => (test.info().project.use.hasTouch ? alvo.tap() : alvo.click());

  test.beforeAll(async ({ browser }, testInfo) => {
    const email = emailUnico("numeracoes", testInfo);
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Numeracoes ${testInfo.project.name} ${run}`, email, { nome: "Admin Numeracoes" });
    const r = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
    h = { Authorization: `Bearer ${(await r.json()).access_token}` };
  });
  test.afterAll(async () => {
    await ctx.close();
  });

  test("mostra os modos e os registros, e ajusta o último número", async () => {
    await page.goto("/configuracoes/numeracoes");
    await expect(page.getByRole("heading", { level: 1, name: "Numerações" })).toBeVisible();
    await expect(page.getByRole("radio")).toHaveCount(3);
    await expect(page.getByRole("radio", { name: /Por loja/ })).toHaveAttribute("aria-checked", "true");
    await expect(campo("clientes")).toHaveValue("0");
    await expect(page.getByText("Próximo · 1").first()).toBeVisible();
    await layout();

    await campo("clientes").fill("50");
    await expect(page.getByText("Próximo · 51")).toBeVisible();
    await clicar(page.getByRole("button", { name: "Salvar configurações" }));
    await expect(page.getByText("Numerações salvas")).toBeVisible();
    await page.reload();
    await expect(campo("clientes")).toHaveValue("50");
  });

  test("recusa um último número menor que o já usado", async () => {
    const c = await page.request.post("/v1/clientes", { headers: h, data: { tipo_pessoa: "PF", nome: "Cliente E2E" } });
    expect(c.ok(), await c.text()).toBeTruthy();
    await page.reload();
    await expect(campo("clientes")).toHaveValue("51");
    await campo("clientes").fill("10");
    await clicar(page.getByRole("button", { name: "Salvar configurações" }));
    await expect(page.getByText(/Já existe o nº 51/).first()).toBeVisible();
  });

  test("troca o modo antes do primeiro documento e trava depois", async () => {
    await page.goto("/configuracoes/numeracoes");
    await clicar(page.getByRole("radio", { name: /Uma sequência só/ }));
    await clicar(page.getByRole("button", { name: "Trocar", exact: true }));
    await expect(page.getByRole("radio", { name: /Uma sequência só/ })).toHaveAttribute("aria-checked", "true");

    // a tela antiga de Vendas grava o mesmo contador: o modo trava
    const r = await page.request.put("/v1/vendas-numeracao", { headers: h, data: { orcamentos: 5, vendas: 0 } });
    expect(r.ok(), await r.text()).toBeTruthy();
    await page.reload();
    await expect(campo("orçamentos")).toHaveValue("5");
    await expect(page.getByText(/Já existem documentos numerados/)).toBeVisible();
    await expect(page.getByRole("radio", { name: /Por CNPJ/ })).toBeDisabled();
    await expect(page.getByRole("radio", { name: /Uma sequência só/ })).toHaveAttribute("aria-checked", "true");
    await layout();
  });
});
