import { expect, test, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { abrirContaNoToque, abrirMenuNoToque, barraCelular, botaoDoMenu, ehCelular, entrarNoModulo, fecharMenuNoToque, gavetaDoMenu, menuDoToque } from "./helpers/navegacao";
import { verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { arrastar } from "./helpers/toque";
import { cadastrarEmpresa, SENHA, entrar } from "./helpers/empresa";

// M-01 a M-03: detecção do modo (html[data-ui]) e navegação no toque: gaveta no tablet; barra de baixo e «Menu» no celular (CEL-01).
// Roda no desktop (nada de gaveta) e nos perfis de toque (veja playwright.config.ts e e2e/README.md).

const run = Date.now().toString(36);

const modoEsperado = (info: TestInfo) => (!perfil(info).toque ? "desktop" : perfil(info).celular ? "celular" : "tablet");
const modoAtual = (page: Page) => page.evaluate(() => document.documentElement.dataset.ui);

const abrir = abrirMenuNoToque;

test.describe.serial("Navegação por gaveta (toque)", () => {
  let page: Page;
  let ctx: BrowserContext;
  let info: TestInfo;
  const empresa = `Gaveta ${run}`;
  let admin = "";
  let restrito = "";

  test.beforeAll(async ({ browser }, testInfo) => {
    info = testInfo;
    const sufixo = `${testInfo.project.name}.${run}`;
    admin = `gaveta.${sufixo}@nitrous.test`;
    restrito = `gaveta.restrito.${sufixo}@nitrous.test`;
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `${empresa} ${testInfo.project.name}`, admin, { nome: "Admin Gaveta" });

    // usuário só com Vendas e Orçamentos (sem Vale-compras, sem Financeiro, sem Fiscal)
    const r = await page.request.post("/v1/auth/login", { data: { email: admin, senha: SENHA } });
    const h = { Authorization: `Bearer ${(await r.json()).access_token}` };
    const loja = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const grupo = await (await page.request.post("/v1/grupos-acesso", { headers: h, data: { nome: "Só vendas", permissoes: ["vendas.vendas.ver", "vendas.orcamentos.ver"] } })).json();
    const f = await page.request.post("/v1/funcionarios", { headers: h, data: { nome: "Vera Restrita", email: restrito, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
    expect(f.ok(), await f.text()).toBeTruthy();
  });
  test.afterAll(async () => {
    await ctx.close();
  });

  test("o modo da interface sai do perfil (data-ui)", async () => {
    expect(await modoAtual(page)).toBe(modoEsperado(info));
    if (!perfil(info).toque) {
      await expect(page.locator(".dock")).toBeVisible();
      await expect(page.getByTestId("menu-gaveta")).toHaveCount(0);
      await expect(page.locator(".gv-raiz")).toHaveCount(0);
    } else {
      // no toque o dock não é renderizado e a página ocupa a largura toda
      await expect(page.locator(".dock")).toHaveCount(0);
      await expect(botaoDoMenu(page)).toBeVisible();
      await expect(page.getByTestId("menu-gaveta")).toHaveCount((await ehCelular(page)) ? 0 : 1);
      const vp = page.viewportSize()!;
      const caixa = (await page.locator("main.page").boundingBox())!;
      expect(caixa.x).toBeLessThan(30);
      expect(caixa.x + caixa.width).toBeGreaterThan(vp.width - 30);
    }
  });

  test("janela estreita no computador usa o layout de celular", async ({ browser }, testInfo) => {
    test.skip(perfil(testInfo).toque, "só no desktop (mouse)");
    await page.setViewportSize({ width: 600, height: 800 });
    await expect.poll(() => modoAtual(page)).toBe("celular");
    await expect(page.locator(".dock")).toHaveCount(0);
    await expect(barraCelular(page)).toBeVisible();
    await page.setViewportSize({ width: 1920, height: 1080 });
    await expect.poll(() => modoAtual(page)).toBe("desktop");
    await expect(page.locator(".dock")).toBeVisible();
    await expect(page.getByTestId("menu-gaveta")).toHaveCount(0);
    await expect(barraCelular(page)).toHaveCount(0);
    await page.setViewportSize({ width: 1280, height: 720 });
  });

  test("o cabeçalho cabe numa linha e sem rolagem lateral", async () => {
    test.skip(!perfil(info).toque, "só no toque");
    const topo = (await page.locator("header.top").boundingBox())!;
    expect(topo.height).toBeLessThanOrEqual(60);
    // o nome da loja não quebra em várias linhas
    const n = (await page.getByTestId("loja-atual").locator(".n").boundingBox())!;
    expect(n.height).toBeLessThan(24);
    await verificaLayout(page);
  });

  test("o botão abre o menu; submódulos; Vale-compras navega e fecha", async () => {
    test.skip(!perfil(info).toque, "só no toque");
    const noCelular = await ehCelular(page);
    // o módulo atual (Início) vem destacado: na gaveta (tablet) ou na barra de baixo (celular)
    if (noCelular) await expect(barraCelular(page).getByRole("link", { name: "Início" })).toHaveAttribute("aria-current", "page");
    await abrir(page);
    await verificaLayout(page);
    if (!noCelular) {
      await expect(gavetaDoMenu(page).getByRole("link", { name: "Início" })).toHaveAttribute("aria-current", "page");
      await expect(gavetaDoMenu(page).getByRole("button", { name: "Relatórios" })).toBeVisible(); // módulo com submenu: os selos "em breve" ficam nos grupos (veja mobile-relatorios)
      await expect(gavetaDoMenu(page).getByRole("button", { name: "Vendas", exact: true })).toHaveAttribute("aria-expanded", "false");
    } else {
      await expect(page.getByTestId("menu-modulos").getByRole("button", { name: "Relatórios" })).toBeVisible();
    }
    let vendas = await entrarNoModulo(page, "vendas", "Vendas");
    if (!noCelular) await expect(gavetaDoMenu(page).getByRole("button", { name: "Vendas", exact: true })).toHaveAttribute("aria-expanded", "true");
    await verificaLayout(page);
    await vendas.getByRole("link", { name: "Vale-compras" }).tap();
    await expect(page).toHaveURL(/\/vendas\/vale-compras$/);
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Vale-compras");
    await expect(menuDoToque(page)).toBeHidden();
    await expect(botaoDoMenu(page)).toBeFocused();
    // reaberto, o item atual vem destacado (na gaveta o módulo já vem aberto; no celular entra-se nele)
    await abrir(page);
    if (noCelular) vendas = await entrarNoModulo(page, "vendas", "Vendas");
    await expect(vendas.getByRole("link", { name: "Vale-compras" })).toHaveAttribute("aria-current", "page");
    await fecharMenuNoToque(page);
  });

  test("Financeiro e Fiscal são alcançáveis", async () => {
    test.skip(!perfil(info).toque, "só no toque");
    await abrir(page);
    await (await entrarNoModulo(page, "financeiro", "Financeiro")).getByRole("link", { name: "Contas a receber" }).tap();
    await expect(page).toHaveURL(/\/financeiro\/contas-a-receber$/);
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Contas a receber");
    await verificaLayout(page);

    await abrir(page);
    await (await entrarNoModulo(page, "fiscal", "Fiscal")).getByRole("link", { name: "Notas de produtos" }).tap();
    await expect(page).toHaveURL(/\/fiscal\/nfe$/);
    await expect(page.getByRole("heading", { level: 1 })).toContainText("NF-e");
    await verificaLayout(page);
  });

  test("fecha pelo X, tocando fora, com Esc e arrastando para a esquerda (no celular: pelo «Menu», Esc e «voltar»)", async () => {
    test.skip(!perfil(info).toque, "só no toque");
    const vp = page.viewportSize()!;
    if (await ehCelular(page)) {
      // o Menu do celular ocupa a tela: não há fundo para tocar nem painel para arrastar (CEL-01)
      const antes = page.url();
      await abrir(page);
      await botaoDoMenu(page).tap();
      await expect(menuDoToque(page)).toBeHidden();
      await expect(botaoDoMenu(page)).toBeFocused();
      await abrir(page);
      await page.keyboard.press("Escape");
      await expect(menuDoToque(page)).toBeHidden();
      await abrir(page);
      await page.goBack();
      await expect(menuDoToque(page)).toBeHidden();
      expect(page.url()).toBe(antes);
      return;
    }

    await abrir(page);
    await expect(gavetaDoMenu(page).getByRole("button", { name: "Fechar menu" })).toBeFocused();
    await gavetaDoMenu(page).getByRole("button", { name: "Fechar menu" }).tap();
    await expect(gavetaDoMenu(page)).toBeHidden();
    await expect(page.getByTestId("menu-gaveta")).toBeFocused();

    await abrir(page);
    await page.touchscreen.tap(vp.width - 6, Math.round(vp.height / 2));
    await expect(gavetaDoMenu(page)).toBeHidden();

    await abrir(page);
    await page.keyboard.press("Escape");
    await expect(gavetaDoMenu(page)).toBeHidden();

    // arrastar para a esquerda (gesto de toque real, via CDP)
    await abrir(page);
    // a gaveta fica "visível" já no começo da transição de abertura; com a máquina carregada o painel ainda
    // está fora da tela e o toque cairia no fundo, não no painel: espera ele assentar em x = 0.
    await expect.poll(async () => Math.round((await gavetaDoMenu(page).boundingBox())!.x)).toBe(0);
    const caixa = (await gavetaDoMenu(page).boundingBox())!;
    const y = Math.round(vp.height / 2);
    const x0 = Math.round(caixa.width - 30);
    await arrastar(page, { x: x0, y }, [20, 50, 90, 130, 170].map((dx) => ({ x: Math.max(2, x0 - dx), y })));
    await expect(gavetaDoMenu(page)).toBeHidden();
  });

  test("o foco fica preso dentro do menu enquanto aberto", async () => {
    test.skip(!perfil(info).toque, "só no toque");
    const painel = (await ehCelular(page)) ? ".cs-sobre" : "#gaveta";
    await abrir(page);
    for (let i = 0; i < 40; i++) {
      await page.keyboard.press("Tab");
      expect(await page.evaluate((s) => !!document.activeElement?.closest(s), painel)).toBe(true);
    }
    await page.keyboard.press("Escape");
    await expect(gavetaDoMenu(page)).toBeHidden();
  });

  test("a rotação mantém o menu e o layout", async () => {
    test.skip(!perfil(info).toque, "só no toque");
    const vp = page.viewportSize()!;
    if ((await ehCelular(page)) && vp.height >= 768) {
      // deitado, o aparelho passa a ser tablet: troca a casca (o Menu do celular sai) sem perder a tela (CEL-01)
      const antes = page.url();
      await abrir(page);
      await page.setViewportSize({ width: vp.height, height: vp.width });
      await expect.poll(() => modoAtual(page)).toBe("tablet");
      await expect(page.getByTestId("menu-celular")).toHaveCount(0);
      await expect(page.getByTestId("menu-gaveta")).toBeVisible();
      await expect(page.locator(".dock")).toHaveCount(0);
      await verificaLayout(page);
      expect(page.url()).toBe(antes);
      await page.setViewportSize(vp);
      await expect.poll(() => modoAtual(page)).toBe("celular");
      await expect(barraCelular(page)).toBeVisible();
      return;
    }
    await abrir(page);
    await page.setViewportSize({ width: vp.height, height: vp.width });
    await expect.poll(() => modoAtual(page)).toBe(vp.height >= 768 ? "tablet" : "celular");
    await expect(menuDoToque(page)).toBeVisible();
    await verificaLayout(page);
    await page.keyboard.press("Escape");
    await expect(menuDoToque(page)).toBeHidden();
    await expect(page.locator(".dock")).toHaveCount(0);
    await verificaLayout(page);
    await page.setViewportSize(vp);
    await expect.poll(() => modoAtual(page)).toBe(modoEsperado(info));
  });

  test("a permissão esconde itens no menu", async ({ browser }) => {
    test.skip(!perfil(info).toque, "só no toque");
    const c2 = await contextoDoPerfil(browser, info);
    const p2 = await c2.newPage();
    try {
      await entrar(p2, restrito);
      await expect(p2.getByRole("heading", { level: 1 })).toBeVisible();
      await abrir(p2);
      const noCelular = await ehCelular(p2);
      const vendas = await entrarNoModulo(p2, "vendas", "Vendas");
      // os links: a gaveta inteira (tablet) ou a tela do módulo (celular); os módulos: a gaveta ou a grade do Menu
      const lista = noCelular ? vendas : gavetaDoMenu(p2);
      const modulos = noCelular ? p2.getByTestId("menu-modulos") : gavetaDoMenu(p2);
      await expect(lista.getByRole("link", { name: "Orçamentos" })).toBeVisible();
      await expect(lista.getByRole("link", { name: "Vendas", exact: true })).toBeVisible();
      await expect(lista.getByRole("link", { name: "Vale-compras" })).toHaveCount(0);
      await expect(lista.getByRole("link", { name: "Comissões" })).toHaveCount(0);
      // módulos sem nenhum item liberado nem aparecem
      if (noCelular) await p2.getByTestId("modulo-celular").getByRole("button", { name: "Voltar" }).tap();
      await expect(modulos.getByRole("button", { name: "Financeiro" })).toHaveCount(0);
      await expect(modulos.getByRole("button", { name: "Fiscal" })).toHaveCount(0);
      // Estoque: desde o EST-08 a «Lista de espera» vale para quem vende (vendas.vendas.ver); o módulo aparece só com ela
      const estoque = await entrarNoModulo(p2, "estoque", "Estoque");
      const doEstoque = noCelular ? estoque : gavetaDoMenu(p2);
      await expect(doEstoque.getByRole("link", { name: "Lista de espera" })).toBeVisible();
      await expect(doEstoque.getByRole("link", { name: "Movimentações" })).toHaveCount(0);
      await expect(doEstoque.getByRole("link", { name: "Ajustes" })).toHaveCount(0);
    } finally {
      await c2.close();
    }
  });

  test("o rodapé da gaveta troca o tema e sai (no celular: a conta do Menu)", async () => {
    test.skip(!perfil(info).toque, "só no toque");
    if (await ehCelular(page)) {
      await abrirContaNoToque(page);
      // no celular não há «Tamanho da tela» (CEL-01)
      await expect(page.getByTestId("gaveta-tamanho-tela")).toHaveCount(0);
      for (const [nome, tema] of [["Tema escuro", "dark"], ["Tema claro", "light"]] as const) {
        await page.getByTestId("conta-tema").tap();
        await page.getByRole("button", { name: nome }).tap();
        await expect(page.locator("html")).toHaveAttribute("data-theme", tema);
        await verificaLayout(page);
      }
      await page.getByTestId("gaveta-trocar-senha").tap();
      const senha = page.getByRole("dialog", { name: /senha/i }).first();
      await expect(senha).toBeVisible();
      await page.keyboard.press("Escape");
      await expect(senha).toBeHidden();
      // roteiro:totp-sair:ok este teste é o da própria conta (toque no «Sair» dela), não uma saída de preparo
      await page.getByTestId("gaveta-sair").tap();
      await expect(page).toHaveURL(/\/login/);
      return;
    }
    await abrir(page);
    // TAMANHO-62: o seletor largo desce de linha; a linha cresce junto e não cobre «Alterar senha»
    const seletor = (await gavetaDoMenu(page).getByTestId("gaveta-tamanho-tela").boundingBox())!;
    const depois = (await gavetaDoMenu(page).getByTestId("gaveta-trocar-senha").boundingBox())!;
    expect(seletor.y + seletor.height).toBeLessThanOrEqual(depois.y + 1);
    await gavetaDoMenu(page).getByRole("button", { name: "Tema escuro" }).tap();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
    await verificaLayout(page);
    await gavetaDoMenu(page).getByRole("button", { name: "Tema claro" }).tap();
    await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
    await gavetaDoMenu(page).getByTestId("gaveta-trocar-senha").tap();
    await expect(gavetaDoMenu(page)).toBeHidden();
    await expect(page.getByRole("dialog", { name: /senha/i }).first()).toBeVisible();
    await page.keyboard.press("Escape");
    await abrir(page);
    // roteiro:totp-sair:ok este teste é o da própria gaveta (toque no «Sair» dela), não uma saída de preparo
    await gavetaDoMenu(page).getByTestId("gaveta-sair").tap();
    await expect(page).toHaveURL(/\/login/);
  });
});
