import { expect, test, type Browser, type Page, type TestInfo } from "@playwright/test";
import { cadastrarEmpresa, emailsUnicos, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral, TEMAS } from "./helpers/layout";
import { abrirContaNoToque, abrirMenuNoToque, barraCelular, botaoDoMenu, ehCelular, entrarNoModulo } from "./helpers/navegacao";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CEL-01: a casca do celular. A barra de baixo por pessoa, o Menu (os módulos do computador, nada a menos e nada a mais),
// a busca geral, «Criar novo», a conta, o «voltar» do aparelho e o que o celular deixou de ter.
// Roda nos perfis de celular; no computador e no tablet a casca não muda (os outros specs cobrem).

const run = Date.now().toString(36);
const RUN_ID = (info: TestInfo) => `${info.project.name}.${run}`;

const GRUPOS = {
  vendedor: ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "vendas.vendas.criar", "cadastros.clientes.ver", "cadastros.clientes.criar", "itens.produtos.ver", "rotas.visitar"],
  financeiro: ["financeiro.pagar.ver", "financeiro.pagar.criar", "financeiro.receber.ver", "financeiro.receber.criar", "cadastros.clientes.ver"],
  estoque: ["itens.produtos.ver", "estoque.contagens.ver", "estoque.contagens.contar", "estoque.ajustes.criar"],
  entregador: ["vendas.entregas.ver", "vendas.entregas.editar", "agenda.ver", "itens.produtos.ver", "cadastros.clientes.ver"],
  marketing: ["marketing.campanhas.ver"],
} as const;

const BARRAS: Record<"dono" | keyof typeof GRUPOS, string[]> = {
  dono: ["Início", "Vendas", "Novo", "Financeiro", "Menu"],
  vendedor: ["Hoje", "Clientes", "Vender", "Pedidos", "Menu"],
  financeiro: ["Início", "A pagar", "Novo", "A receber", "Menu"],
  estoque: ["Início", "Produtos", "Ler código", "Contagens", "Menu"],
  entregador: ["Hoje", "Entregas", "Ler código", "Clientes", "Menu"],
  marketing: ["Início", "Marketing", "Menu"],
};

const lugares = (p: Page) => barraCelular(p).locator(".cel-lugar-nome");

/** A barra encostada na borda de baixo, na largura toda, com alvos de 44 px. */
async function barraNoLugar(p: Page) {
  await expect
    .poll(() =>
      p.evaluate(() => {
        const nav = document.querySelector(".cs-base .cel-barra")!.getBoundingClientRect();
        const alvos = [...document.querySelectorAll(".cs-base .cel-lugar")].map((e) => e.getBoundingClientRect());
        return {
          embaixo: Math.abs(nav.bottom - window.innerHeight) <= 1,
          largura: Math.abs(nav.left) <= 1 && Math.abs(nav.right - document.documentElement.clientWidth) <= 1,
          alvos: alvos.every((a) => a.width >= 44 && a.height >= 44),
        };
      }),
    )
    .toEqual({ embaixo: true, largura: true, alvos: true });
}

/** Os rótulos da barra que não cabem na caixa deles. */
const rotulosCortados = (p: Page) =>
  p.evaluate(() => [...document.querySelectorAll<HTMLElement>(".cs-base .cel-lugar-nome")].filter((e) => e.scrollWidth > e.clientWidth + 1 || e.scrollHeight > e.clientHeight + 1).map((e) => e.textContent));

/** Texto a 200% na barra: o tamanho calculado, dobrado. */
const textoDobradoNaBarra = (p: Page) =>
  p.evaluate(() => {
    const els = [...document.querySelectorAll<HTMLElement>(".cs-base .cel-barra *")];
    const tamanhos = els.map((e) => parseFloat(getComputedStyle(e).fontSize));
    els.forEach((e, i) => (e.style.fontSize = `${tamanhos[i] * 2}px`));
  });

/** Os endereços que o menu do computador oferece a quem entrou nesta aba. */
async function doComputador(browser: Browser, info: TestInfo, email: string): Promise<string[]> {
  // uma janela de computador de verdade (mouse), fora do perfil de toque em que o teste roda
  const ctx = await browser.newContext({ baseURL: info.project.use.baseURL, viewport: { width: 1920, height: 1080 }, isMobile: false, hasTouch: false, deviceScaleFactor: 1, locale: "pt-BR", timezoneId: "America/Sao_Paulo" });
  const p = await ctx.newPage();
  try {
    await entrar(p, email, { aguardarSaida: true });
    await p.goto("/");
    await expect(p.locator("nav.dock")).toBeVisible();
    const itens = p.locator("nav.dock [data-mod]");
    await expect(itens.first()).toBeVisible();
    const achados = new Set<string>();
    for (let i = 0; i < (await itens.count()); i++) {
      const item = itens.nth(i);
      const href = await item.getAttribute("href");
      if (href) {
        achados.add(href);
        continue;
      }
      await item.hover();
      const id = await item.getAttribute("data-mod");
      await expect(item, `menu do módulo ${id}`).toHaveAttribute("aria-expanded", "true");
      const links = p.locator('.flyout a[role="menuitem"]');
      await expect(links.first()).toBeVisible();
      for (const h of await links.evaluateAll((as) => as.map((a) => a.getAttribute("href")!))) achados.add(h);
    }
    return [...achados].filter((h) => h !== "/").sort();
  } finally {
    await ctx.close();
  }
}

/** Os endereços que o Menu do celular oferece, módulo por módulo. */
async function doCelular(p: Page): Promise<string[]> {
  await p.goto("/");
  await expect(barraCelular(p)).toBeVisible();
  await abrirMenuNoToque(p);
  const grade = p.getByTestId("menu-modulos");
  await expect(grade).toBeVisible();
  const nomes = (await grade.getByRole("button").allTextContents()).map((n) => n.trim()).filter((n) => n !== "Assistente");
  const achados = new Set<string>();
  for (const nome of nomes) {
    const links = (await entrarNoModulo(p, "", nome)).getByRole("link");
    await expect(links.first()).toBeVisible();
    for (const h of await links.evaluateAll((as) => as.map((a) => a.getAttribute("href")!))) achados.add(h);
  }
  return [...achados].filter((h) => h !== "/").sort();
}

test.describe.serial("Casca do celular (CEL-01)", () => {
  let admin = "";
  const emails = {} as Record<keyof typeof GRUPOS, string>;
  const cliente = `Cliente da Casca ${run}`;
  let clienteId = "";

  test.beforeAll(async ({ browser }, testInfo) => {
    if (!perfil(testInfo).celular) return;
    const gerar = emailsUnicos("casca", testInfo);
    admin = gerar("admin");
    const ctx = await contextoDoPerfil(browser, testInfo);
    const page = await ctx.newPage();
    await cadastrarEmpresa(page, `Casca do Celular ${RUN_ID(testInfo)}`, admin, { nome: "Admin Casca" });
    const login = await page.request.post("/v1/auth/login", { data: { email: admin, senha: SENHA } });
    const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
    const loja = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    for (const [id, permissoes] of Object.entries(GRUPOS)) {
      const chave = id as keyof typeof GRUPOS;
      emails[chave] = gerar(id);
      const grupo = await (await page.request.post("/v1/grupos-acesso", { headers: h, data: { nome: `Casca ${id}`, permissoes } })).json();
      const f = await page.request.post("/v1/funcionarios", { headers: h, data: { nome: `Pessoa ${id}`, email: emails[chave], lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
      expect(f.ok(), `${id}: ${await f.text()}`).toBeTruthy();
    }
    const c = await page.request.post("/v1/clientes", { headers: h, data: { tipo_pessoa: "PF", nome: cliente } });
    expect(c.ok(), await c.text()).toBeTruthy();
    clienteId = (await c.json()).id;
    await ctx.close();
  });

  test.beforeEach(({}, info) => {
    test.skip(!perfil(info).celular, "só no celular: no computador e no tablet a casca não muda");
  });

  for (const quem of ["dono", "vendedor", "financeiro", "estoque", "entregador", "marketing"] as const) {
    test(`a barra de quem é ${quem}: até cinco lugares, encostada na borda`, async ({ browser }, info) => {
      test.setTimeout(TEMPO.fluxoLongo);
      const ctx = await contextoDoPerfil(browser, info);
      const p = await ctx.newPage();
      try {
        await entrar(p, quem === "dono" ? admin : emails[quem], { aguardarSaida: true });
        await expect(lugares(p)).toHaveText(BARRAS[quem]);
        await expect(barraCelular(p)).toHaveCount(1);
        await barraNoLugar(p);
        await semRolagemLateral(p);
        // o que o celular deixou de ter
        await abrirContaNoToque(p);
        const conta = p.getByTestId("conta-celular");
        await expect(conta).toBeVisible();
        for (const texto of ["Modo vendedor", "Voltar ao ERP", "Abrir o ERP completo", "Tamanho da tela"]) await expect(p.getByText(texto)).toHaveCount(0);
        // roteiro:totp-sair:ok só confere que o «Sair» está na conta; ninguém sai
        await expect(conta.getByTestId("gaveta-sair")).toBeVisible();
        // nenhum rótulo da barra é cortado, nem com o texto a 200%
        await p.goBack();
        await p.goBack();
        await expect(conta).toHaveCount(0);
        await expect(p.getByTestId("menu-celular")).toHaveCount(0);
        expect(await rotulosCortados(p), "texto a 100%").toEqual([]);
        await textoDobradoNaBarra(p);
        await expect.poll(() => rotulosCortados(p), { message: "texto a 200%" }).toEqual([]);
        await semRolagemLateral(p);
      } finally {
        await ctx.close();
      }
    });
  }

  test("o botão do meio cria o que está na tela; no Início abre «Criar novo»; numa tarefa a barra sai", async ({ page }) => {
    test.setTimeout(TEMPO.fluxoLongo);
    await entrar(page, admin, { aguardarSaida: true });
    await page.goto("/vendas");
    await barraCelular(page).getByRole("link", { name: "Nova venda" }).tap();
    await expect(page).toHaveURL(/\/campo$/); // CEL-05: no celular «Nova venda» abre o fluxo do pedido pelo catálogo

    await page.goto("/");
    await barraCelular(page).getByRole("button", { name: "Novo" }).tap();
    const folha = page.getByTestId("criar-novo");
    await expect(folha).toBeVisible();
    for (const id of ["venda", "orcamento", "cliente", "produto", "conta-pagar", "conta-receber", "compra", "nota", "tarefa"]) await expect(folha.getByTestId(`criar-${id}`)).toBeVisible();
    // as ações em grade, sem uma sobre a outra e com alvo de 44 px; a seta de «Ler documento» dentro do cartão dela
    await expect(page.getByTestId("criar-ler-documento")).toBeVisible();
    await expect
      .poll(() =>
        page.evaluate(() => {
          const caixas = [...document.querySelectorAll('[data-testid="criar-novo"] a')].map((e) => e.getBoundingClientRect());
          const cartao = document.querySelector('[data-testid="criar-ler-documento"]')!.getBoundingClientRect();
          const seta = document.querySelector('[data-testid="criar-ler-documento"] .cel-seta')!.getBoundingClientRect();
          return {
            alvos: caixas.every((c) => c.width >= 44 && c.height >= 44),
            separadas: caixas.every((a, i) => caixas.every((b, j) => i === j || a.right <= b.left + 1 || b.right <= a.left + 1 || a.bottom <= b.top + 1 || b.bottom <= a.top + 1)),
            seta: seta.left >= cartao.left && seta.right <= cartao.right && seta.top >= cartao.top && seta.bottom <= cartao.bottom,
          };
        }),
      )
      .toEqual({ alvos: true, separadas: true, seta: true });
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page, { mensagem: `Criar novo ${tema}` });
    }
    await aplicarTema(page, "light");
    // o «voltar» do aparelho fecha a folha e não sai da tela
    await page.goBack();
    await expect(folha).toHaveCount(0);
    await expect(page).toHaveURL(/\/$/);
    await barraCelular(page).getByRole("button", { name: "Novo" }).tap();
    await folha.getByTestId("criar-cliente").tap();
    await expect(page).toHaveURL(/\/cadastros\/clientes\/novo$/);
    // dentro da tarefa o rodapé do cadastro por etapas toma o lugar da barra
    await expect(page.getByTestId("rodape-tarefa")).toBeVisible();
    await expect(barraCelular(page)).toBeHidden();
    // o «voltar» não joga fora o que foi digitado sem perguntar
    const nome = page.getByTestId("etapa-documento");
    await nome.fill("11144477735");
    await page.goBack();
    await expect(page.getByRole("dialog").filter({ hasText: "Sair sem salvar?" })).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(nome).toHaveValue("111.444.777-35");
    await expect(page).toHaveURL(/\/cadastros\/clientes\/novo$/);
  });

  test("Menu: módulos, telas recentes, subcategorias, assistente e o «voltar» camada por camada", async ({ page }) => {
    test.setTimeout(TEMPO.fluxoLongo);
    await entrar(page, admin, { aguardarSaida: true });
    await page.goto("/financeiro/dre");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("DRE");
    await abrirMenuNoToque(page);
    const menu = page.getByTestId("menu-celular");
    await expect(menu.getByRole("link", { name: "DRE gerencial" })).toBeVisible(); // tela recente
    await expect(menu.getByTestId("menu-busca")).toBeVisible();
    await expect(menu.getByTestId("menu-assistente")).toBeVisible();
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page, { mensagem: `Menu ${tema}` });
    }
    await aplicarTema(page, "light");
    const links = await entrarNoModulo(page, "financeiro", "Financeiro");
    await expect(links.getByRole("link", { name: "Contas a pagar", exact: true })).toBeVisible();
    await page.getByTestId("modulo-celular").getByRole("button", { name: "Voltar" }).tap();
    await expect(page.getByTestId("modulo-celular")).toHaveCount(0);
    await menu.getByTestId("menu-conta").tap();
    await expect(page.getByTestId("conta-celular")).toBeVisible();
    await page.goBack();
    await expect(page.getByTestId("conta-celular")).toHaveCount(0);
    await expect(menu).toBeVisible();
    await page.goBack();
    await expect(menu).toHaveCount(0);
    await expect(page).toHaveURL(/\/financeiro\/dre$/);
    await expect(botaoDoMenu(page)).toBeFocused();
  });

  test("busca geral: tela e cadastro, com «Voltar»", async ({ page }) => {
    test.setTimeout(TEMPO.fluxoLongo);
    await entrar(page, admin, { aguardarSaida: true });
    await page.goto("/");
    await page.getByTestId("busca-global").tap();
    const busca = page.getByRole("dialog", { name: "Paleta de comandos" });
    await expect(busca.getByRole("textbox", { name: "Busca global" })).toBeFocused();
    await busca.getByRole("button", { name: "Voltar" }).tap();
    await expect(busca).toHaveCount(0);
    await abrirMenuNoToque(page);
    await page.getByTestId("menu-busca").tap();
    await busca.getByRole("textbox", { name: "Busca global" }).fill(cliente);
    await busca.locator(".cmdk-list .it").filter({ has: page.locator(".sug") }).filter({ hasText: cliente }).first().tap();
    await expect(page).toHaveURL(new RegExp(`/cadastros/clientes/${clienteId}`));
    // CEL-04: a ficha do cliente tem o próprio topo; o «Voltar» devolve à tela onde a busca geral está
    await page.getByRole("button", { name: "Voltar" }).tap();
    await page.getByTestId("busca-global").tap();
    await busca.getByRole("textbox", { name: "Busca global" }).fill("contas a pagar");
    await busca.locator(".cmdk-list .it").filter({ hasText: /^Contas a pagar/ }).first().tap();
    await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar$/);
  });

  test("sem sinal, a barra continua na tela e o Menu abre", async ({ page, context }) => {
    test.setTimeout(TEMPO.fluxoLongo);
    await entrar(page, emails.vendedor, { aguardarSaida: true });
    await expect(page).toHaveURL(/\/campo/);
    await abrirMenuNoToque(page);
    await page.keyboard.press("Escape");
    await context.setOffline(true);
    await expect(barraCelular(page)).toHaveCount(1);
    await barraNoLugar(page);
    await abrirMenuNoToque(page);
    await expect(page.getByTestId("menu-celular")).toBeVisible();
    // uma tela do ERP aberta pelo Menu não está no aparelho: o toque avisa e nada sai do lugar
    await entrarNoModulo(page, "vendas", "Vendas");
    await page.getByTestId("modulo-celular").getByRole("link").first().tap();
    await expect(page.getByText("Sem conexão. Esta tela exige internet.")).toBeVisible();
    await expect(page).toHaveURL(/\/campo/);
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    await expect(page.getByTestId("menu-celular")).toHaveCount(0);
    // o mesmo em «Clientes», na barra do vendedor
    await barraCelular(page).getByRole("link", { name: "Clientes" }).tap();
    await expect(page.getByText("Sem conexão. A lista de clientes exige internet.")).toBeVisible();
    await expect(page).toHaveURL(/\/campo/);
    await barraNoLugar(page);
    await expect(page.getByText("Erro nesta tela")).toHaveCount(0);
    await context.setOffline(false);
  });

  for (const quem of ["dono", "financeiro"] as const) {
    test(`o Menu do celular tem as mesmas telas do computador para quem é ${quem}`, async ({ browser }, info) => {
      test.setTimeout(TEMPO.fluxoMuitoLongo);
      const email = quem === "dono" ? admin : emails[quem];
      const ctx = await contextoDoPerfil(browser, info);
      const p = await ctx.newPage();
      try {
        await entrar(p, email, { aguardarSaida: true });
        const celular = await doCelular(p);
        const computador = await doComputador(browser, info, email);
        expect(celular).toEqual(computador);
        if (quem === "dono") expect(celular.length).toBeGreaterThan(90);
        else expect(celular.length).toBeLessThan(40);
      } finally {
        await ctx.close();
      }
    });
  }

  test("toda tela do menu abre dentro da casca do celular", async ({ page }) => {
    test.setTimeout(TEMPO.outro(900_000));
    await entrar(page, admin, { aguardarSaida: true });
    const telas = await doCelular(page);
    const ruins: string[] = [];
    for (const rota of telas) {
      await page.goto(rota);
      // a Prospecção já abria com o título em h2, também no computador; o que se prova aqui é que a tela montou
      const ok = await expect(page.getByRole("heading", { level: 1 }).or(page.locator("main h2")).first())
        .toBeVisible({ timeout: 20_000 })
        .then(() => true)
        .catch(() => false);
      if (!ok) ruins.push(`${rota}: sem título`);
      else if (await page.getByText("Erro nesta tela").count()) ruins.push(`${rota}: erro na tela`);
      else if (!(await page.locator(".cs-base .cel-barra").count())) ruins.push(`${rota}: sem a barra`);
      else if (!(await ehCelular(page))) ruins.push(`${rota}: saiu do celular`);
    }
    expect(ruins).toEqual([]);
  });
});
