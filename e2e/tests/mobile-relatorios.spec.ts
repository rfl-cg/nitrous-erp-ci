import { expect, test, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { gavetaDoMenu } from "./helpers/navegacao";
import { mkdirSync } from "node:fs";
import { conferirAlturaDeToque, LIMITE_INFERIOR_TOQUE, verificaLayout, semRolagemLateral } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { cadastrarEmpresa, SENHA, entrar } from "./helpers/empresa";

// Regra 12: Relatórios no celular (390), no tablet em pé (820) e deitado (1180), com toque.
// O acesso é pela gaveta (M-03). Roda nos perfis de toque (veja playwright.config.ts); no desktop o relatorios.spec.ts cobre.

const run = Date.now().toString(36);
const SAIDA = process.env.E2E_CAPTURAS ?? "test-results/capturas";
const NAV = ".top, .gv, .toolbar, .rel-busca, .pager";

const abrir = async (page: Page) => {
  await page.getByTestId("menu-gaveta").tap();
  await expect(gavetaDoMenu(page)).toBeVisible();
};

test.describe.serial("Relatórios no toque", () => {
  let ctx: BrowserContext;
  let page: Page;
  let info: TestInfo;
  let restrito = "";
  const celular = () => perfil(info).celular;

  test.beforeAll(async ({ browser }, testInfo) => {
    info = testInfo;
    if (!perfil(testInfo).toque) return;
    mkdirSync(SAIDA, { recursive: true });
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    const sufixo = `${testInfo.project.name}.${run}`;
    const admin = `relm.${sufixo}@nitrous.test`;
    restrito = `relm.restrito.${sufixo}@nitrous.test`;
    await cadastrarEmpresa(page, `Relatorios Toque ${sufixo}`, admin, { nome: "Admin Toque" });
    const r = await page.request.post("/v1/auth/login", { data: { email: admin, senha: SENHA } });
    const h = { Authorization: `Bearer ${(await r.json()).access_token}` };
    for (const [i, doc] of ["52998224725", "11144477735", "12345678909"].entries()) {
      const c = await page.request.post("/v1/clientes", {
        headers: h,
        data: { tipo_pessoa: "PF", nome: `Cliente Responsivo ${i + 1} com um nome bem comprido`, documento: doc, email: `resp${i}.${sufixo}@nitrous.test`, celular: "(75) 99104-9960", enderecos: [{ cep: "44001000", logradouro: "Rua das Flores", numero: "10", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }] },
      });
      expect(c.ok(), await c.text()).toBeTruthy();
    }
    // usuário que só tem relatorios.cadastros.ver (e o dado de origem)
    const loja = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const grupo = await (await page.request.post("/v1/grupos-acesso", { headers: h, data: { nome: "Só relatório de cadastros", permissoes: ["relatorios.cadastros.ver", "cadastros.clientes.ver"] } })).json();
    const f = await page.request.post("/v1/funcionarios", { headers: h, data: { nome: "Rita Restrita", email: restrito, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
    expect(f.ok(), await f.text()).toBeTruthy();
  });
  test.afterAll(async () => {
    await ctx?.close();
  });
  test.beforeEach(() => {
    test.skip(!perfil(info).toque, "só no toque");
  });

  test("a gaveta leva ao relatório de Clientes e o item atual é só o de prefixo mais longo", async () => {
    await abrir(page);
    const relatorios = gavetaDoMenu(page).getByRole("button", { name: "Relatórios" });
    await relatorios.tap();
    await expect(relatorios).toHaveAttribute("aria-expanded", "true");
    for (const s of ["Todos os relatórios", "Cadastros", "Vendas", "Estoque", "Financeiro", "Fiscal"]) {
      await expect(gavetaDoMenu(page).locator("#gv-subs-relatorios").getByRole("link", { name: s })).toBeVisible();
    }
    const vendas = gavetaDoMenu(page).locator("#gv-subs-relatorios").getByRole("link", { name: "Relatórios de vendas", exact: true });
    await expect(vendas).toHaveAttribute("href", "/relatorios/vendas");
    await expect(vendas).not.toHaveAttribute("aria-disabled", "true");
    await expect(vendas).not.toContainText("em breve");
    await expect(gavetaDoMenu(page).locator("#gv-subs-relatorios").getByRole("link", { name: /estoque/i })).not.toContainText("em breve");
    await expect(gavetaDoMenu(page).locator("#gv-subs-relatorios").getByRole("link", { name: /fiscal/i })).not.toContainText("em breve");
    await verificaLayout(page);
    // MENU-62: os logs saíram de Relatórios e ficam em Configurações (abrir um módulo fecha o outro)
    await gavetaDoMenu(page).getByRole("button", { name: "Configurações", exact: true }).tap();
    await expect(gavetaDoMenu(page).locator("#gv-subs-config").getByRole("link", { name: "Logs do sistema" })).toBeVisible();
    await relatorios.tap();
    await gavetaDoMenu(page).locator("#gv-subs-relatorios").getByRole("link", { name: "Cadastros" }).tap();
    await expect(page).toHaveURL(/\/relatorios\/cadastros$/);
    await expect(gavetaDoMenu(page)).toBeHidden();
    await abrir(page);
    const subs = gavetaDoMenu(page).locator("#gv-subs-relatorios");
    await expect(subs.getByRole("link", { name: "Cadastros" })).toHaveAttribute("aria-current", "page");
    await expect(subs.getByRole("link", { name: "Todos os relatórios" })).not.toHaveAttribute("aria-current", "page");
    await page.keyboard.press("Escape");
    await expect(gavetaDoMenu(page)).toBeHidden();
    await page.getByTestId("relatorio-clientes").tap();
    await expect(page).toHaveURL(/\/relatorios\/cadastros\/clientes$/);
  });

  test("o relatório cabe na tela, com alvos de 44 px e sem depender do mouse", async () => {
    await expect(page.getByTestId("rel-total")).toContainText("3 resultados");
    await verificaLayout(page, { navegacao: NAV });
    // as opções da lista (ordenar, ordem, por página) cabem na tela e têm alvo de toque, inclusive o botão ↑/↓
    await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
    const opcoes = await page.evaluate((limite) => {
      const ruins: string[] = [];
      for (const el of document.querySelectorAll<HTMLElement>(".rel-opcoes select, .rel-opcoes .btn, .page-head .eyebrow a")) {
        const b = el.getBoundingClientRect();
        if (!b.width) continue;
        const nome = el.getAttribute("aria-label") || el.textContent?.trim() || el.tagName;
        if (b.right > window.innerWidth + 1 || b.left < -1) ruins.push(`fora da tela: ${nome}`);
        if (b.height <= limite) ruins.push(`alvo ${Math.round(b.height)}px: ${nome}`);
      }
      return ruins;
    }, LIMITE_INFERIOR_TOQUE);
    expect(opcoes, opcoes.join(" | ")).toEqual([]);
    await page.screenshot({ path: `${SAIDA}/relatorio-${info.project.name}.png` });

    await page.getByTestId("rel-busca").tap();
    await expect(page.getByTestId("rel-busca-painel")).toBeVisible();
    for (const id of ["rel-colunas", "rel-imprimir", "rel-exportar", "rel-busca", "rel-gerar", "rel-limpar"]) {
      const caixa = (await page.getByTestId(id).boundingBox())!;
      conferirAlturaDeToque(caixa.height, id);
    }
    if (celular()) {
      const xs = await page.getByTestId("rel-busca-painel").locator("input, select").evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().left)));
      expect(new Set(xs).size, "filtros em 1 coluna").toBe(1);
      await expect(page.getByTestId("rel-tabela").locator("thead")).toBeHidden(); // a tabela virou lista de cartões
    }
    await verificaLayout(page, { navegacao: NAV });
    await page.screenshot({ path: `${SAIDA}/relatorio-${info.project.name}-busca.png`, fullPage: true });
    await page.getByTestId("rel-busca").tap();

    await page.getByTestId("rel-colunas").tap();
    const painel = page.getByTestId("rel-colunas-painel");
    await expect(painel).toBeVisible();
    const c = (await painel.boundingBox())!;
    expect(c.x).toBeGreaterThanOrEqual(0);
    expect(c.x + c.width, "painel de colunas fora da tela").toBeLessThanOrEqual(page.viewportSize()!.width + 1);
    await page.screenshot({ path: `${SAIDA}/relatorio-${info.project.name}-colunas.png` });
    await page.keyboard.press("Escape");

    await page.getByTestId("rel-exportar").tap();
    await expect(page.getByTestId("rel-exportar-csv")).toBeVisible();
    await page.keyboard.press("Escape");
  });

  test("G-01: os cartões do hub de relatórios não são sublinhados como link padrão", async () => {
    await page.goto("/relatorios");
    const cartao = page.locator(".rel-card").first();
    await expect(cartao).toBeVisible();
    expect(await cartao.evaluate((el) => [el, ...el.querySelectorAll("b, p")].map((e) => getComputedStyle(e).textDecorationLine))).toEqual(expect.not.arrayContaining(["underline"]));
    await verificaLayout(page, { navegacao: NAV });
  });

  test("quem só tem relatorios.cadastros.ver vê Todos os relatórios e Cadastros na gaveta", async ({ browser }) => {
    const outro = await contextoDoPerfil(browser, info);
    const p = await outro.newPage();
    try {
      await entrar(p, restrito, { titulo: "Rita" });
      await abrir(p);
      await gavetaDoMenu(p).getByRole("button", { name: "Relatórios" }).tap();
      const subs = gavetaDoMenu(p).locator("#gv-subs-relatorios");
      await expect(subs.getByRole("link", { name: "Todos os relatórios" })).toBeVisible();
      await expect(subs.getByRole("link", { name: "Cadastros" })).toBeVisible();
      await expect(subs.getByRole("link", { name: "Vendas" })).toHaveCount(0);
      await subs.getByRole("link", { name: "Todos os relatórios" }).tap();
      await expect(p).toHaveURL(/\/relatorios$/);
      await expect(p.getByTestId("relatorio-clientes")).toBeVisible();
    } finally {
      await outro.close();
    }
  });
});
