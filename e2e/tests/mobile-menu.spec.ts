import { expect, test, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { cadastrarEmpresa, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, foraDoDock, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { abrirContaNoToque, abrirMenuNoToque, barraCelular, ehCelular, entrarNoModulo, fecharMenuNoToque, gavetaDoMenu } from "./helpers/navegacao";
import { contextoDoPerfil, perfil } from "./helpers/perfil";

// MENU-62: o menu em módulos e subcategorias. No computador (dock): nomes ao lado dos ícones em tela larga, escolha salva na
// conta, submenu por grupos, teclado e Ctrl K pelos nomes antigos. No toque (gaveta): os mesmos grupos.
// No celular (CEL-01): o «Menu» da barra, o módulo em tela própria e a conta. Em todos: um módulo aceso por tela e a permissão escondendo grupos e módulos.

const run = Date.now().toString(36);

/** Tela → módulo aceso: detalhes, rotas de outro prefixo e o parâmetro da aba. */
const TELAS: [string, string, string?][] = [
  ["/itens/produtos/novo", "cadastros", "Produtos"],
  ["/estoque/compras-produtos/novo", "compras", "Compras de produtos"],
  ["/fiscal/notas-compras", "compras", "Notas de compras"],
  ["/relatorios/logs", "config", "Logs do sistema"],
  ["/configuracoes/integracoes", "config", "Integrações"],
  ["/vendas/auxiliares?aba=metas", "vendas", "Metas de vendas"],
  ["/itens/promocoes", "marketing", "Promoções e cupons"],
];

const NOME_DO_MODULO: Record<string, string> = { cadastros: "Cadastros", compras: "Compras", config: "Configurações", vendas: "Vendas", marketing: "Marketing" };

const dock = (page: Page) => page.locator("nav.dock");
const modulo = (page: Page, nome: string) => dock(page).getByRole("button", { name: nome, exact: true });

test.describe.serial("Menu por módulos e grupos (MENU-62)", () => {
  let page: Page;
  let ctx: BrowserContext;
  let info: TestInfo;
  let admin = "";
  let restrito = "";

  test.beforeAll(async ({ browser }, testInfo) => {
    info = testInfo;
    const sufixo = `${testInfo.project.name}.${run}`;
    admin = `menu.${sufixo}@nitrous.test`;
    restrito = `menu.restrito.${sufixo}@nitrous.test`;
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Menu ${testInfo.project.name} ${run}`, admin, { nome: "Admin Menu" });

    const r = await page.request.post("/v1/auth/login", { data: { email: admin, senha: SENHA } });
    const h = { Authorization: `Bearer ${(await r.json()).access_token}` };
    const loja = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const grupo = await (await page.request.post("/v1/grupos-acesso", { headers: h, data: { nome: "Só clientes", permissoes: ["cadastros.clientes.ver"] } })).json();
    const f = await page.request.post("/v1/funcionarios", { headers: h, data: { nome: "Carla Restrita", email: restrito, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
    expect(f.ok(), await f.text()).toBeTruthy();
  });
  test.afterAll(async () => {
    await ctx.close();
  });

  test("cada tela acende um módulo só, e o item certo", async () => {
    const { toque } = perfil(info);
    for (const [rota, mod, item] of TELAS) {
      await page.goto(rota);
      if (!toque) {
        await expect(dock(page).locator(".dock-item.active"), rota).toHaveCount(1);
        await expect(dock(page).locator(".dock-item.active"), rota).toHaveAttribute("data-mod", mod);
      } else if (await ehCelular(page)) {
        await expect(page.getByRole("heading", { level: 1 }), rota).toBeVisible();
        // num formulário a barra dá lugar ao rodapé dele (CEL-01): não há Menu nem lugar aceso para conferir
        if (rota === "/itens/produtos/novo") {
          await expect(barraCelular(page), rota).toBeHidden();
          continue;
        }
        // na barra, no máximo um lugar aceso; no Menu, o item certo no módulo certo
        expect(await barraCelular(page).locator('[aria-current="page"]').count(), rota).toBeLessThanOrEqual(1);
        await abrirMenuNoToque(page);
        const atual = (await entrarNoModulo(page, mod, NOME_DO_MODULO[mod])).locator('[aria-current="page"]');
        await expect(atual, rota).toHaveCount(1);
        await expect(atual, rota).toHaveAccessibleName(item!);
        await fecharMenuNoToque(page);
      } else {
        await page.getByTestId("menu-gaveta").click();
        const atual = gavetaDoMenu(page).locator('[aria-current="page"]');
        await expect(atual, rota).toHaveCount(1);
        await expect(atual, rota).toHaveAccessibleName(item!);
        await expect(gavetaDoMenu(page).locator(".gv-mod > .gv-it.on"), rota).toHaveCount(1);
        await page.keyboard.press("Escape");
        await expect(gavetaDoMenu(page)).toBeHidden();
      }
    }
  });

  test("no computador: nomes a partir de 1440 px, só ícones abaixo, sem rolagem lateral", async () => {
    test.skip(perfil(info).toque, "no toque o menu é a gaveta");
    await page.goto("/");
    await page.setViewportSize({ width: 1920, height: 1080 });
    await expect(page.locator("html")).toHaveAttribute("data-dock-nomes", "");
    await expect(modulo(page, "Financeiro")).toContainText("Financeiro");
    const largo = (await dock(page).boundingBox())!;
    const conteudo = (await page.locator("main.page > *").first().boundingBox())!;
    expect(conteudo.x).toBeGreaterThan(largo.x + largo.width);
    await semRolagemLateral(page);

    await page.setViewportSize({ width: 1366, height: 768 });
    await expect(page.locator("html")).not.toHaveAttribute("data-dock-nomes", "");
    await expect(modulo(page, "Financeiro")).not.toContainText("Financeiro");
    const estreito = (await dock(page).boundingBox())!;
    expect(estreito.width).toBeLessThan(largo.width);
    expect(estreito.y + estreito.height).toBeLessThanOrEqual(768);
    await semRolagemLateral(page);
  });

  test("no computador: a escolha de mostrar os nomes fica salva na conta", async ({ browser }) => {
    test.skip(perfil(info).toque, "no toque o menu é a gaveta");
    await page.setViewportSize({ width: 1366, height: 768 });
    await page.goto("/");
    const salvar = () => page.waitForResponse((r) => r.url().includes("/v1/eu/preferencias/dock") && r.request().method() === "PUT");
    let gravou = salvar();
    await dock(page).getByRole("button", { name: "Expandir o menu" }).click();
    expect((await gravou).ok()).toBeTruthy();
    await expect(page.locator("html")).toHaveAttribute("data-dock-nomes", "");

    // outro navegador, sem nada guardado no aparelho: vem da conta
    const outra = await browser.newPage({ viewport: { width: 1366, height: 768 } });
    await entrar(outra, admin);
    await expect(outra.locator("html")).toHaveAttribute("data-dock-nomes", "");
    await outra.close();

    gravou = salvar();
    await dock(page).getByRole("button", { name: "Recolher o menu" }).click();
    expect((await gravou).ok()).toBeTruthy();
    await page.reload();
    await page.setViewportSize({ width: 1920, height: 1080 });
    await expect(dock(page)).toBeVisible();
    await expect(page.locator("html")).not.toHaveAttribute("data-dock-nomes", ""); // a escolha vale mesmo em tela larga
    await page.setViewportSize({ width: 1366, height: 768 });
  });

  test("no computador: o submenu tem grupos com título e cabe na janela", async () => {
    test.skip(perfil(info).toque, "no toque o menu é a gaveta");
    for (const [width, height] of [[1920, 1080], [1366, 768]]) {
      await page.setViewportSize({ width, height });
      await page.goto("/");
      await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
      for (const tema of ["light", "dark"] as const) {
        await aplicarTema(page, tema);
        await page.mouse.move(width / 2, height / 2);
        await modulo(page, "Financeiro").hover();
        const menu = page.getByRole("menu", { name: "Financeiro" });
        await expect(menu.getByRole("group", { name: "Contas" }).getByRole("menuitem", { name: "Contas a pagar", exact: true })).toBeVisible();
        await expect(menu.getByRole("group", { name: "Contas" }).getByRole("menuitem", { name: "Contas a receber", exact: true })).toHaveText("A receber");
        await expect(menu.getByRole("group", { name: "Boletos" }).getByRole("menuitem", { name: "Boletos emitidos", exact: true })).toBeVisible();
        await menu.evaluate(async (el) => void (await Promise.all(el.getAnimations().map((a) => a.finished))));
        const caixa = (await menu.boundingBox())!;
        expect(caixa.x, `${width} ${tema}`).toBeGreaterThanOrEqual(0);
        expect(caixa.y).toBeGreaterThanOrEqual(0);
        expect(caixa.x + caixa.width).toBeLessThanOrEqual(width);
        expect(caixa.y + caixa.height).toBeLessThanOrEqual(height);
        await test.info().attach(`menu-${width}-${tema}`, { body: await page.screenshot(), contentType: "image/png" });
        await page.keyboard.press("Escape");
        await expect(menu).toBeHidden();
      }
    }
    await aplicarTema(page, "light");
  });

  test("no computador: o submenu abre e anda pelo teclado", async () => {
    test.skip(perfil(info).toque, "no toque o menu é a gaveta");
    await page.goto("/");
    await modulo(page, "Financeiro").focus();
    await page.keyboard.press("ArrowRight");
    const menu = page.getByRole("menu", { name: "Financeiro" });
    const item = (nome: string) => menu.getByRole("menuitem", { name: nome, exact: true });
    await expect(item("Contas a pagar")).toBeFocused();
    await page.keyboard.press("ArrowDown");
    await expect(item("Contas a receber")).toBeFocused();
    await page.keyboard.press("End");
    await expect(item("Contas, plano e categorias")).toBeFocused();
    await page.keyboard.press("Home");
    await expect(item("Contas a pagar")).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(menu).toBeHidden();
    await expect(modulo(page, "Financeiro")).toBeFocused();
    await page.keyboard.press("ArrowDown");
    await expect(modulo(page, "Fiscal")).toBeFocused();
  });

  test("no computador: «Início» fecha o submenu aberto, e o caminho na diagonal até os itens de baixo tem mais tempo", async () => {
    test.skip(perfil(info).toque, "no toque o menu é a gaveta");
    await page.setViewportSize({ width: 1920, height: 1080 });
    await page.goto("/");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await modulo(page, "Financeiro").focus();
    await expect(page.getByRole("menu", { name: "Financeiro" })).toBeVisible();
    await page.keyboard.press("Home");
    await expect(dock(page).getByRole("link", { name: "Início", exact: true })).toBeFocused();
    await expect(page.getByRole("menu")).toHaveCount(0);

    // sai de «Configurações» para baixo e para a direita, rumo ao submenu: fecha só depois da espera maior (limite inferior:
    // o temporizador nunca dispara antes da hora, então não depende da velocidade da máquina)
    const config = modulo(page, "Configurações");
    await config.hover();
    const menu = page.getByRole("menu", { name: "Configurações" });
    await expect(menu).toBeVisible();
    await page.evaluate(() => {
      const w = window as unknown as { saiuEm?: number; fechouDepois?: number };
      w.saiuEm = undefined;
      w.fechouDepois = undefined;
      document.querySelector('[data-mod="config"]')!.addEventListener("mouseleave", () => (w.saiuEm = performance.now()), { once: true });
      new MutationObserver((_, o) => {
        if (w.saiuEm === undefined || document.querySelector(".flyout")) return;
        w.fechouDepois = performance.now() - w.saiuEm;
        o.disconnect();
      }).observe(document.body, { childList: true });
    });
    const c = (await config.boundingBox())!;
    // fica sobre o dock: mais à direita já é a ponte do submenu, que o mantém aberto
    await page.mouse.move(c.x + c.width / 2 + 14, c.y + c.height + 6, { steps: 6 });
    await expect(menu).toBeHidden();
    expect(await page.evaluate(() => (window as unknown as { fechouDepois?: number }).fechouDepois)).toBeGreaterThan(400);
  });

  test("no computador: o dock cabe abaixo do cabeçalho numa janela baixa", async () => {
    test.skip(perfil(info).toque, "no toque o menu é a gaveta");
    for (const height of [720, 650, 600]) {
      await page.setViewportSize({ width: 1366, height });
      await page.goto("/");
      await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
      await expect.poll(() => foraDoDock(page), { message: `altura ${height}` }).toEqual([]);
    }
    await page.setViewportSize({ width: 1366, height: 768 });
  });

  test("no toque: o menu e o rodapé da conta rolam juntos, e nenhum rótulo é cortado", async () => {
    test.skip(!perfil(info).toque, "no computador é o dock");
    const janela = page.viewportSize()!;
    // a do aparelho e um celular deitado, onde o rodapé preso deixava 120 px para o menu
    for (const tamanho of [janela, { width: 844, height: 390 }]) {
      await page.setViewportSize(tamanho);
      await page.goto("/");
      await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
      if (await ehCelular(page)) {
        // o Menu e a conta rolam inteiros, sem rótulo cortado e sem rolagem lateral (CEL-01)
        await abrirMenuNoToque(page);
        const cortados = (testid: string) => page.getByTestId(testid).evaluate((el) => Array.from(el.querySelectorAll<HTMLElement>(".cs-mod span, .cel-linha-titulo")).filter((t) => t.scrollWidth > t.clientWidth + 1).map((t) => t.textContent));
        expect(await cortados("menu-celular")).toEqual([]);
        await abrirContaNoToque(page);
        expect(await cortados("conta-celular")).toEqual([]);
        await semRolagemLateral(page);
        // roteiro:totp-sair:ok só confere que o «Sair» é alcançado pela rolagem; ninguém sai da conta
        await page.getByTestId("gaveta-sair").scrollIntoViewIfNeeded();
        // roteiro:totp-sair:ok só confere que o «Sair» está inteiro à vista
        await expect(page.getByTestId("gaveta-sair")).toBeInViewport({ ratio: 1 });
        await page.keyboard.press("Escape");
        await expect(page.getByTestId("conta-celular")).toHaveCount(0);
        await page.keyboard.press("Escape");
        await expect(page.getByTestId("menu-celular")).toHaveCount(0);
        continue;
      }
      await page.getByTestId("menu-gaveta").click();
      const gaveta = gavetaDoMenu(page);
      await gaveta.getByRole("button", { name: "Financeiro", exact: true }).click();
      const medida = await gaveta.evaluate((el) => {
        const rolo = el.querySelector<HTMLElement>(".gv-rolo")!;
        const sobra = (s: string) => el.querySelector<HTMLElement>(s)!.scrollHeight - el.querySelector<HTMLElement>(s)!.clientHeight;
        return {
          livre: el.getBoundingClientRect().bottom - rolo.getBoundingClientRect().bottom,
          altura: rolo.getBoundingClientRect().height - (el.getBoundingClientRect().height - el.querySelector<HTMLElement>(".gv-h")!.getBoundingClientRect().height),
          rolagemPropria: [sobra(".gv-nav"), sobra(".gv-f")],
          cortados: Array.from(el.querySelectorAll<HTMLElement>(".gv-f .gv-l")).filter((t) => t.scrollWidth > t.clientWidth + 1).map((t) => t.textContent),
        };
      });
      expect(Math.abs(medida.altura), "o rolo ocupa tudo abaixo do topo da gaveta").toBeLessThan(2);
      expect(medida.livre).toBeLessThan(2);
      expect(medida.rolagemPropria, "menu e rodapé sem rolagem própria").toEqual([0, 0]);
      expect(medida.cortados).toEqual([]);
      // roteiro:totp-sair:ok só confere que o «Sair» é alcançado pela rolagem; ninguém sai da conta
      await gaveta.getByTestId("gaveta-sair").scrollIntoViewIfNeeded();
      // roteiro:totp-sair:ok só confere que o «Sair» está inteiro à vista
      await expect(gaveta.getByTestId("gaveta-sair")).toBeInViewport({ ratio: 1 });
      await page.keyboard.press("Escape");
      await expect(gaveta).toBeHidden();
    }
    await page.setViewportSize(janela);
  });

  test("o Ctrl K acha pelos nomes antigos e diz onde a tela fica", async () => {
    await page.goto("/");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await page.getByTestId("busca-global").click();
    const paleta = page.getByRole("dialog", { name: "Paleta de comandos" });
    const campo = paleta.getByRole("textbox", { name: "Busca global" });
    const linha = (nome: string) => paleta.locator(".cmdk-list .it").filter({ hasText: new RegExp(`^${nome}`) }); // a linha é «nome» + «Módulo › Grupo»

    await campo.fill("itens");
    await expect(linha("Produtos")).toContainText("Cadastros › Produtos e serviços");
    await campo.fill("opcoes auxiliares");
    await expect(linha("Contas, plano e categorias")).toContainText("Financeiro › Configurações");
    await expect(linha("Configurações de compras")).toContainText("Compras › Configurações");
    await campo.fill("configurar compras"); // o nome antigo continua achando a tela
    await expect(linha("Configurações de compras")).toContainText("Compras › Configurações");
    await campo.fill("canais de venda");
    await expect(linha("Canais conectados")).toContainText("Vendas online");
    await campo.fill("boletos bancários");
    await linha("Boletos emitidos").click();
    await expect(page).toHaveURL(/\/financeiro\/boletos$/);
  });

  test("no toque: a gaveta tem os grupos com título e alvos de 44 px", async () => {
    test.skip(!perfil(info).toque, "no computador é o dock");
    for (const tema of ["light", "dark"] as const) {
      await page.goto("/");
      await expect(page.getByRole("heading", { level: 1 })).toBeVisible(); // antes disso o app ainda repõe o tema salvo
      await aplicarTema(page, tema);
      const noCelular = await ehCelular(page);
      await abrirMenuNoToque(page);
      const links = await entrarNoModulo(page, "financeiro", "Financeiro");
      const gaveta = noCelular ? links : gavetaDoMenu(page);
      const grupo = noCelular ? "region" : "group";
      const contas = gaveta.getByRole(grupo, { name: "Contas", exact: true });
      await expect(contas.getByRole("link", { name: "Contas a pagar", exact: true })).toBeVisible();
      await expect(contas.getByRole("link", { name: "Contas a receber", exact: true })).toHaveText("A receber");
      await expect(gaveta.getByRole(grupo, { name: "Banco e cartões" })).toBeAttached();
      await verificaLayout(page);
      await test.info().attach(`gaveta-${tema}`, { body: await page.screenshot(), contentType: "image/png" });
      await fecharMenuNoToque(page);
    }
    await aplicarTema(page, "light");
  });

  test("sem permissão, grupos e módulos somem", async ({ browser }) => {
    const c2 = await contextoDoPerfil(browser, info);
    const p2 = await c2.newPage();
    try {
      await entrar(p2, restrito, { titulo: "Carla" });
      if (!perfil(info).toque) {
        await expect(dock(p2).locator("[data-mod=cadastros]")).toBeVisible();
        for (const id of ["vendas", "compras", "financeiro", "fiscal", "relatorios"]) await expect(dock(p2).locator(`[data-mod=${id}]`)).toHaveCount(0);
        await dock(p2).locator("[data-mod=cadastros]").hover();
        const menu = p2.getByRole("menu", { name: "Cadastros" });
        await expect(menu.getByRole("group")).toHaveCount(1);
        await expect(menu.getByRole("menuitem")).toHaveText(["Clientes"]);
      } else if (await ehCelular(p2)) {
        await abrirMenuNoToque(p2);
        const grade = p2.getByTestId("menu-modulos");
        await expect(grade.getByRole("button", { name: "Cadastros", exact: true })).toBeVisible();
        for (const nome of ["Vendas", "Compras", "Financeiro", "Fiscal", "Relatórios"]) await expect(grade.getByRole("button", { name: nome, exact: true })).toHaveCount(0);
        const cadastros = await entrarNoModulo(p2, "cadastros", "Cadastros");
        await expect(cadastros.getByRole("region")).toHaveCount(1);
        await expect(cadastros.getByRole("link")).toHaveText(["Clientes"]);
      } else {
        await p2.getByTestId("menu-gaveta").click();
        const gaveta = gavetaDoMenu(p2);
        await expect(gaveta.getByRole("button", { name: "Cadastros", exact: true })).toBeVisible();
        for (const nome of ["Vendas", "Compras", "Financeiro", "Fiscal", "Relatórios"]) await expect(gaveta.getByRole("button", { name: nome, exact: true })).toHaveCount(0);
        await gaveta.getByRole("button", { name: "Cadastros", exact: true }).click();
        await expect(gaveta.locator("#gv-subs-cadastros").getByRole("group")).toHaveCount(1);
        await expect(gaveta.locator("#gv-subs-cadastros").getByRole("link")).toHaveText(["Clientes"]);
      }
    } finally {
      await c2.close();
    }
  });
});
