import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { entrar, emailsUnicos, cadastrarEmpresa, SENHA } from "./helpers/empresa";

// ROB-90: o aparelho que não guarda dados (IndexedDB bloqueado: janela privada antiga, bloqueio do navegador) avisa o vendedor no cabeçalho do
// campo («o pedido só vale com sinal»); com o armazém funcionando o selo não aparece. A fila que lança `ArmazemIndisponivel` e o rascunho que
// não vira «Na fila» são cobertos nos testes de unidade (`offline-fila*.test.mjs`).

const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-strip" };

test.describe.serial("Modo vendedor: aparelho sem armazém (ROB-90)", () => {
  let ctx: BrowserContext;
  let page: Page;
  let toque = false;
  let vendedor = "";

  test.beforeAll(async ({ browser }, testInfo) => {
    toque = perfil(testInfo).toque;
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    const emails = emailsUnicos("semarm", testInfo);
    const emailAdmin = emails("admin");
    vendedor = emails("vend");
    await cadastrarEmpresa(page, `Sem Armazem ${run} ${testInfo.project.name}`, emailAdmin, { nome: "Admin Sem Armazem" });
    const login = await page.request.post("/v1/auth/login", { data: { email: emailAdmin, senha: SENHA } });
    const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
    const loja = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const grupo = await (await page.request.post("/v1/grupos-acesso", { headers: h, data: { nome: "Vendedor sem armazém", permissoes: ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver"] } })).json();
    const f = await page.request.post("/v1/funcionarios", { headers: h, data: { nome: "Vera Sem Armazém", email: vendedor, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
    expect(f.ok(), await f.text()).toBeTruthy();
    await ctx.clearCookies();
    await entrar(page, vendedor, { aguardarSaida: true });
  });
  test.afterAll(async () => {
    await ctx.close();
  });

  test("com o armazém funcionando o selo «sem armazém» não aparece", async () => {
    await page.goto("/campo");
    await expect(page.getByTestId("campo")).toBeVisible();
    await expect(page.getByTestId("campo-sem-armazem")).toHaveCount(0);
  });

  test("com o IndexedDB bloqueado o cabeçalho avisa que o pedido só vale com sinal", async ({ browser }, testInfo) => {
    const bloqueado = await contextoDoPerfil(browser, testInfo);
    // como o navegador que nega o armazenamento: abrir o banco falha e o armazém do campo fica sem onde guardar
    await bloqueado.addInitScript(() => {
      Object.defineProperty(window, "indexedDB", {
        configurable: true,
        get() {
          throw new DOMException("O armazenamento está bloqueado.", "SecurityError");
        },
      });
    });
    const p = await bloqueado.newPage();
    try {
      await entrar(p, vendedor, { aguardarSaida: true });
      await p.goto("/campo");
      const selo = p.getByTestId("campo-sem-armazem");
      await expect(selo).toBeVisible();
      await expect(selo).toContainText("Este aparelho não salva dados: o pedido só é registrado com conexão.");
      if (toque) await verificaLayout(p, LAYOUT);
    } finally {
      await bloqueado.close();
    }
  });
});
