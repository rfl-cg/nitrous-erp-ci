// toque:ok o automático de 125% só existe no computador com mouse; o toque é coberto pelo unitário apps/web/tests/tamanho-tela.test.mjs
// data-real-arquivo: a agenda abre no dia de hoje do navegador, e o item arrastado e o orçamento do preparo têm de cair nele
import { pathToFileURL } from "node:url";
import { expect, test, type APIRequestContext, type BrowserContext, type Page } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { caminhoDoRepo, lerDoRepo } from "./helpers/arquivos";
import { entrar } from "./helpers/empresa";
import { vigiarErrosDaPagina } from "./helpers/erros-pagina";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { aplicarTema, medirLayout, semRolagemLateral, TEMAS, verificaNaTela } from "./helpers/layout";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { TEMPO } from "./helpers/tempos";

// TAMANHO-62: quem nunca escolheu o tamanho abre em 125% numa tela grande de computador, e nada pode quebrar por isso. A empresa tem os
// dados de exemplo; a tela é de 1920×1080 e ninguém escolhe nada. A lista de rotas vem do router.tsx (o mesmo leitor do mapa de
// cobertura), então rota nova entra sozinha na varredura. Só no desktop: o toque não tem automático (unitário em apps/web/tests).

const run = Date.now().toString(36);
const TELA = { width: 1920, height: 1080 };

const zoomDe = (page: Page) => page.evaluate(() => Number(document.documentElement.dataset.zoom || 100));

/** Rotas sem sessão, de token ou de outro portal: as públicas são conferidas à parte; o Modo vendedor não muda. */
const FORA_DA_CASCA = /^\/(login|cadastro|cancelar-troca-email|confirmar-email|a|esqueci-senha|redefinir-senha|status|oauth|contador|campo|suporte-entrar|imprimir)(\/|$)|\$token|^\/\$$/;

async function rotasDoApp(): Promise<{ caminho: string; redirect: boolean }[]> {
  const leitor = (await import(pathToFileURL(caminhoDoRepo("scripts", "cobertura-rotas.mjs")).href)) as { rotasDoRouter: (src: string) => { caminho: string; redirect: boolean }[] };
  return leitor.rotasDoRouter(lerDoRepo("apps", "web", "src", "router.tsx"));
}

/** Texto de botão ou aba quebrado em duas linhas (o «até as letras quebram»): só o nó de texto que ocupa mais de uma linha. */
const textosQuebrados = (page: Page) =>
  page.evaluate(() => {
    const achados: string[] = [];
    for (const el of document.querySelectorAll<HTMLElement>(".btn, [role=tab], .tabs a, .tabs button, .seg button, .lj-atual")) {
      // a coluna de ação do orçamento quebra o botão de propósito (`white-space: normal`), também a 100%
      if (!el.checkVisibility({ visibilityProperty: true }) || el.closest(".orc-acao")) continue;
      const passo = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
      for (let no = passo.nextNode(); no; no = passo.nextNode()) {
        if (!no.textContent!.trim()) continue;
        const faixa = document.createRange();
        faixa.selectNodeContents(no);
        const linhas = new Set(Array.from(faixa.getClientRects()).filter((r) => r.width > 1).map((r) => Math.round(r.top)));
        if (linhas.size > 1) achados.push(`texto quebrado: <${el.tagName.toLowerCase()}> "${no.textContent!.trim().slice(0, 40)}"`);
      }
    }
    return achados;
  });

/** Barras presas embaixo (passo a passo e salvar) inteiras na janela. */
const rodapesForaDaTela = (page: Page) =>
  page.evaluate(() =>
    [...document.querySelectorAll<HTMLElement>(".asst-ab, .savebar")]
      .filter((el) => el.checkVisibility({ visibilityProperty: true }) && el.getBoundingClientRect().height > 0)
      .filter((el) => el.getBoundingClientRect().bottom > window.innerHeight + 1 && getComputedStyle(el).position !== "static" && !!el.closest(".asst, .savebar"))
      .map((el) => `rodapé abaixo da janela: .${el.className.split(" ")[0]} até ${Math.round(el.getBoundingClientRect().bottom)}`),
  );

async function conferirRota(page: Page, rota: string, zoom: number): Promise<string[]> {
  await page.goto(rota);
  await expect(page.locator("main, .asst, .cfg").first(), `${rota}: tela montada`).toBeVisible();
  await semEsqueleto(page);
  await assentar(page);
  const problemas: string[] = [];
  const z = await zoomDe(page);
  if (z !== zoom) problemas.push(`zoom ${z}, esperado ${zoom}`);
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    // `minimo: 0`: o alvo de 44 px é regra de toque; no computador com mouse o cabeçalho tem 34 px (42,5 a 125%) de propósito
    problemas.push(...(await medirLayout(page, { minimo: 0 })).map((p) => `${tema}: ${p}`));
  }
  await aplicarTema(page, "light");
  problemas.push(...(await textosQuebrados(page)), ...(await rodapesForaDaTela(page)));
  return problemas.map((p) => `${rota}: ${p}`);
}

// sem `serial`: uma falha não pode esconder o resultado das outras (a próxima ganha empresa nova)
test.describe("Tamanho da tela automático em 1920×1080 (computador)", () => {
  let contexto: BrowserContext;
  let page: Page;
  let email: string;
  let requisicoes: APIRequestContext;
  let api: Awaited<ReturnType<typeof empresaPorApi>>;
  const ids: Record<string, string | undefined> = {};
  let erros: string[] = [];

  test.beforeAll(async ({ browser, playwright }) => {
    test.setTimeout(TEMPO.fluxoMuitoLongo);
    const info = test.info();
    // o `request` do beforeAll não vale dentro dos testes: um contexto próprio, que também não divide os cookies com a página
    requisicoes = await playwright.request.newContext({ baseURL: info.project.use.baseURL });
    api = await empresaPorApi(requisicoes, { prefixo: "tamanho-rotas", empresa: `Tamanho rotas ${run}`, nome: "Admin Tamanho", base }, info);
    email = api.email;
    await api.chamar("POST", "/dados-exemplo/carregar", {});
    const primeiro = async (caminho: string) => {
      const r = await api.get(caminho);
      return ((r.items ?? r) as { id: string }[])[0]?.id;
    };
    const lojaId = await primeiro("/lojas");
    ids.cliente = await primeiro("/clientes");
    ids.fornecedor = await primeiro("/fornecedores");
    ids.funcionario = await primeiro("/funcionarios");
    ids.produto = await primeiro("/produtos");
    ids.venda = await primeiro("/vendas");
    ids.pagar = await primeiro("/financeiro/contas-a-pagar");
    ids.receber = await primeiro("/financeiro/contas-a-receber");
    ids.transportadora = (await api.chamar("POST", "/transportadoras", { tipo_pessoa: "PJ", nome: `Transportadora ${run}` })).id;
    ids.servico = (await api.chamar("POST", "/servicos", { nome: `Serviço de instalação e manutenção ${run}`, valor_venda: "50", lojas: [{ loja_id: lojaId }] })).id;
    ids.orcamento = (await api.chamar("POST", "/orcamentos", { cliente_id: ids.cliente, data: hoje(), itens: [{ item_id: ids.produto, quantidade: "2" }] })).id;
    ids.compra = (await api.chamar("POST", "/compras-produtos", { fornecedor_id: ids.fornecedor, data_emissao: hoje(), itens: [{ item_id: ids.produto, quantidade: "1", custo_unit: "10" }] })).id;
    ids.cotacao = (await api.chamar("POST", "/cotacoes", { data: hoje(), fornecedores: [{ fornecedor_id: ids.fornecedor, email: "fornecedor@nitrous.test" }], itens: [{ item_id: ids.produto, quantidade: "2" }] })).id;
    ids.contagem = (await api.chamar("POST", "/contagens", { nome: `Contagem ${run}` })).id;
    ids.condicao = await primeiro("/financeiro/condicoes-pagamento");

    contexto = await browser.newContext({ viewport: TELA, locale: "pt-BR", timezoneId: "America/Sao_Paulo" });
    page = await contexto.newPage();
    ({ erros } = vigiarErrosDaPagina(page));
    await entrar(page, email, { aguardarSaida: true });
    await fazerDepois(page);
  });
  test.afterAll(async () => {
    await contexto?.close();
    await requisicoes?.dispose();
  });

  const prefTamanho = async () => (await api.get("/eu/preferencias")).tamanho_tela?.percentual ?? null;
  const escolher = async (valor: number) => {
    await page.getByTestId("menu-conta").click();
    await page.getByTestId("tamanho-tela").selectOption(String(valor));
    await page.keyboard.press("Escape");
  };

  test("sem escolha abre em 125% sem gravar; 100% escolhido é gravado e respeitado; Alt 0 volta ao automático", async ({ browser }) => {
    await page.goto("/");
    await expect(page.getByTestId("menu-conta")).toBeVisible();
    expect(await zoomDe(page)).toBe(125);
    await expect(page.locator("html")).toHaveAttribute("data-ui", "desktop");
    await page.getByTestId("menu-conta").click();
    const sel = page.getByTestId("tamanho-tela");
    await expect(sel).toHaveValue("0");
    await expect(sel.locator("option:checked")).toHaveText("Automático (125% nesta tela)");
    await verificaNaTela(page.locator(".pop.open"), "menu da conta", { inteiro: true });
    await sel.selectOption("100");
    await expect.poll(() => zoomDe(page)).toBe(100);
    await page.keyboard.press("Escape");
    await expect.poll(prefTamanho, { timeout: 15_000 }).toBe(100);
    await page.reload();
    await expect(page.getByTestId("menu-conta")).toBeVisible();
    expect(await zoomDe(page), "100% escolhido vale na tela grande, já na primeira pintura").toBe(100);
    // outro aparelho, sem nada guardado: a conta manda
    const outro = await browser.newPage({ viewport: TELA });
    await entrar(outro, email);
    await expect.poll(() => zoomDe(outro), { timeout: 20_000 }).toBe(100);
    await outro.close();

    await page.keyboard.press("Alt+0");
    await expect.poll(() => zoomDe(page)).toBe(125);
    await expect(page.getByText("Tamanho da tela: automático (125%)")).toBeVisible();
    await expect.poll(prefTamanho, { timeout: 15_000 }).toBeNull();
    await escolher(150);
    await expect.poll(() => zoomDe(page)).toBe(150);
    await escolher(0);
    await expect.poll(() => zoomDe(page)).toBe(125);
    await expect.poll(prefTamanho, { timeout: 15_000 }).toBeNull();
  });

  test("notebook fica em 100%, e o Modo vendedor não ganha o automático", async ({ browser }) => {
    for (const viewport of [{ width: 1366, height: 768 }, { width: 1536, height: 864 }]) {
      const p = await browser.newPage({ viewport });
      await p.goto("/login");
      expect(await zoomDe(p), `${viewport.width}px`).toBe(100);
      await p.close();
    }
    // vindo do ERP (125%), o Modo vendedor volta a 100%; de volta ao ERP, 125%
    await page.goto("/");
    await expect(page.getByTestId("menu-conta")).toBeVisible();
    await page.evaluate(() => { history.pushState({}, "", "/campo"); window.dispatchEvent(new PopStateEvent("popstate")); });
    await expect(page.locator(".campo").first()).toBeVisible();
    await expect.poll(() => zoomDe(page)).toBe(100);
    await page.goto("/campo");
    await expect(page.locator(".campo").first()).toBeVisible();
    expect(await zoomDe(page), "direto no Modo vendedor").toBe(100);
    await page.goto("/");
    await expect.poll(() => zoomDe(page)).toBe(125);
  });

  test("meia janela num monitor de 1920: a 950 px fica a 100% e de computador, e Imprimir imprime de verdade", async ({ browser }) => {
    test.setTimeout(TEMPO.fluxoLongo);
    await api.chamar("DELETE", "/eu/preferencias/tamanho_tela");
    const contexto = await browser.newContext({ viewport: { width: 950, height: 1000 }, screen: TELA, locale: "pt-BR", timezoneId: "America/Sao_Paulo" });
    await contexto.addInitScript(() => {
      const w = window as unknown as { __impressoes: number };
      w.__impressoes = 0;
      window.print = () => { w.__impressoes++; };
    });
    const p = await contexto.newPage();
    const impressoes = () => p.evaluate(() => (window as unknown as { __impressoes: number }).__impressoes);
    await entrar(p, email, { aguardarSaida: true });
    await fazerDepois(p);
    await expect(p.getByTestId("menu-conta")).toBeVisible();
    expect(await zoomDe(p)).toBe(100);
    await expect(p.locator("html")).toHaveAttribute("data-ui", "desktop");
    await p.goto(`/imprimir/venda?ids=${ids.venda}`);
    await expect.poll(impressoes, { message: "a aba de impressão imprime sozinha" }).toBe(1);
    await p.getByRole("button", { name: "Imprimir", exact: true }).click();
    await expect.poll(impressoes, { message: "o botão imprime, sem a folha de compartilhar" }).toBe(2);
    await expect(p.locator(".documento-acoes")).toHaveCount(0);
    await contexto.close();
  });

  test("redimensionar pela borda dos 960 px não mostra o celular nem apaga o que foi digitado; a escolha manda", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    await api.chamar("DELETE", "/eu/preferencias/tamanho_tela");
    await page.setViewportSize(TELA);
    await page.goto("/cadastros/clientes/novo");
    await expect.poll(() => zoomDe(page), { timeout: 20_000 }).toBe(125);
    // o cadastro é um passo a passo: ir ao passo dos dados também prova que o passo atual sobrevive ao redimensionar
    await page.getByRole("button", { name: "Continuar sem documento" }).click();
    await page.getByRole("radio", { name: /Pessoa física/ }).click();
    await page.getByTestId("assistente-proximo").click();
    const campo = page.getByTestId("nome");
    await campo.fill("Rascunho que não pode sumir");
    await campo.evaluate((el) => {
      el.dataset.marca = "mesmo";
      const w = window as unknown as { __modos: string[] };
      w.__modos = [];
      new MutationObserver(() => w.__modos.push(document.documentElement.dataset.ui ?? "")).observe(document.documentElement, { attributes: true, attributeFilter: ["data-ui"] });
    });
    for (const [width, zoom] of [[950, 100], [960, 125], [959, 100], [1920, 125]] as const) {
      await page.setViewportSize({ width, height: 1080 });
      await expect.poll(() => zoomDe(page), { message: `${width}px` }).toBe(zoom);
      await expect(page.locator("html"), `${width}px`).toHaveAttribute("data-ui", "desktop");
      await expect(campo, `${width}px`).toHaveValue("Rascunho que não pode sumir");
      await expect(campo, `${width}px`).toHaveAttribute("data-marca", "mesmo");
      await expect(campo, `${width}px`).toBeFocused();
    }
    const modos = await page.evaluate(() => (window as unknown as { __modos: string[] }).__modos);
    expect(modos.filter((m) => m !== "desktop"), "nenhum instante de celular").toEqual([]);

    // 125% escolhido vale como foi escolhido, mesmo na janela estreita (que aí é de celular)
    await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: 125 });
    await page.reload();
    await expect.poll(() => zoomDe(page), { timeout: 20_000 }).toBe(125);
    await page.setViewportSize({ width: 950, height: 1080 });
    await expect(page.locator("html")).toHaveAttribute("data-ui", "celular");
    expect(await zoomDe(page)).toBe(125);
    await page.setViewportSize(TELA);
    await api.chamar("DELETE", "/eu/preferencias/tamanho_tela");
  });

  test("entrada e páginas públicas saem em 125% já na primeira pintura, sem corte", async ({ browser }) => {
    test.setTimeout(TEMPO.fluxoLongo);
    const anonimo = await browser.newContext({ viewport: TELA, locale: "pt-BR" });
    const p = await anonimo.newPage();
    await p.addInitScript(() => document.addEventListener("DOMContentLoaded", () => ((window as unknown as { __pintura: number }).__pintura = Number(document.documentElement.dataset.zoom || 100))));
    const problemas: string[] = [];
    for (const rota of ["/login", "/cadastro", "/esqueci-senha", "/redefinir-senha", "/confirmar-email", "/status", "/contador/entrar", "/portal/token-invalido", "/catalogo/token-invalido", "/p/token-invalido"]) {
      await p.goto(rota);
      await assentar(p);
      expect(await p.evaluate(() => (window as unknown as { __pintura: number }).__pintura), `${rota}: primeira pintura`).toBe(125);
      for (const tema of TEMAS) {
        await aplicarTema(p, tema);
        problemas.push(...(await medirLayout(p)).map((x) => `${rota} ${tema}: ${x}`));
      }
    }
    // sem sessão a janela também é reavaliada ao redimensionar
    await p.goto("/login");
    await p.setViewportSize({ width: 950, height: 1000 });
    await expect.poll(() => zoomDe(p)).toBe(100);
    await p.setViewportSize(TELA);
    await expect.poll(() => zoomDe(p)).toBe(125);
    await anonimo.close();
    expect(problemas).toEqual([]);
  });

  test("todas as rotas do app a 125%: sem rolagem lateral, corte, texto quebrado em botão ou rodapé fora da janela", async () => {
    test.setTimeout(TEMPO.outro(1_500_000));
    const porParametro: [RegExp, string | undefined][] = [
      [/^\/cadastros\/clientes\//, ids.cliente],
      [/^\/cadastros\/fornecedores\//, ids.fornecedor],
      [/^\/cadastros\/transportadoras\//, ids.transportadora],
      [/^\/cadastros\/funcionarios\//, ids.funcionario],
      [/^\/itens\/produtos\//, ids.produto],
      [/^\/itens\/servicos\//, ids.servico],
      [/^\/vendas\/\$id/, ids.venda],
      [/^\/orcamentos\/\$id/, ids.orcamento],
      [/^\/financeiro\/contas-a-pagar\//, ids.pagar],
      [/^\/financeiro\/contas-a-receber\//, ids.receber],
      [/^\/estoque\/compras-produtos\//, ids.compra],
      [/^\/estoque\/cotacoes\//, ids.cotacao],
      [/^\/estoque\/contagens\//, ids.contagem],
      [/^\/configuracoes\/condicoes-pagamento\//, ids.condicao],
    ];
    const rotas: string[] = [];
    const semDado: string[] = [];
    for (const { caminho, redirect } of await rotasDoApp()) {
      if (redirect || FORA_DA_CASCA.test(caminho)) continue;
      if (!caminho.includes("$")) rotas.push(caminho);
      else {
        const id = porParametro.find(([re]) => re.test(caminho))?.[1];
        if (id) rotas.push(caminho.replace(/\$id\b/, id));
        else semDado.push(caminho);
      }
    }
    expect(rotas.length, "o leitor do router achou as rotas").toBeGreaterThan(130);
    // os relatórios têm rota por parâmetro: o catálogo diz quais existem (grupos e telas)
    const catalogo = (await api.get("/relatorios")) as { id: string; grupo: string }[];
    expect(catalogo.length, "catálogo de relatórios").toBeGreaterThan(20);
    for (const grupo of new Set(catalogo.map((r) => r.grupo))) rotas.push(`/relatorios/${grupo}`);
    for (const r of catalogo) rotas.push(`/relatorios/${r.grupo}/${r.id}`);
    console.log(`varredura: ${rotas.length} rotas; sem dado para o parâmetro: ${semDado.join(" ")}`);
    erros.length = 0;
    const problemas: string[] = [];
    for (let i = 0; i < rotas.length; i++) {
      const rota = rotas[i]!;
      try {
        problemas.push(...(await conferirRota(page, rota, 125)));
      } catch (e) {
        problemas.push(`${rota}: não conferida: ${String(e).split("\n")[0]}`);
      }
      if (problemas.some((p) => p.startsWith(`${rota}:`))) await page.screenshot({ path: test.info().outputPath(`rota-${i}.png`) });
    }
    console.log(`varredura: ${rotas.length} telas conferidas, ${catalogo.length} delas relatórios`);
    expect(problemas, problemas.join("\n")).toEqual([]);
    expect(erros, "erros de página").toEqual([]);
  });

  /** SELETOR-63: com uma loja só o nome no topo não abre menu nem tem seta; os dois testes do menu precisam de duas. */
  const duasLojas = async () => {
    if (((await api.get("/lojas")) as unknown[]).length < 2) await api.chamar("POST", "/lojas", { nome: `Filial ${run}` });
  };

  test("camadas a 125%: submenus do dock, menus do cabeçalho, paleta, ajuda, assistente e janela", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    await duasLojas();
    await page.goto("/");
    await expect(page.getByTestId("menu-conta")).toBeVisible();
    for (const posicao of ["esquerda", "embaixo", "direita"]) {
      await api.chamar("PUT", "/eu/preferencias/dock", { modo: "fixo", posicao });
      await page.reload();
      await expect(page.locator(`.dock[data-lado="${posicao}"]`)).toBeVisible();
      await verificaNaTela(page.locator(".dock"), `dock ${posicao}`, { inteiro: true });
      const itens = page.locator('.dock-item[aria-haspopup="menu"]');
      for (let i = 0; i < (await itens.count()); i++) {
        await itens.nth(i).hover();
        const fly = page.locator(".flyout");
        await expect(fly).toBeVisible();
        await assentar(page);
        await verificaNaTela(fly, `submenu ${await itens.nth(i).getAttribute("aria-label")} (${posicao})`, { inteiro: true });
      }
      await page.mouse.move(960, 200); // fora de qualquer submenu (MENU-62: até 3 colunas, o de baixo chega a 500 px de altura)
      await expect(page.locator(".flyout")).toHaveCount(0);
    }
    await api.chamar("PUT", "/eu/preferencias/dock", { modo: "fixo", posicao: "esquerda" });
    await page.reload();

    const conferir = async (abrir: () => Promise<unknown>, camada: string, nome: string) => {
      await abrir();
      const alvo = page.locator(camada).first();
      await expect(alvo, nome).toBeVisible();
      await assentar(page);
      await verificaNaTela(alvo, nome, { inteiro: true });
      await semRolagemLateral(page, { mensagem: nome });
      await page.keyboard.press("Escape");
    };
    await expect(page.getByTestId("menu-conta")).toBeVisible();
    await conferir(() => page.getByTestId("loja-atual").click(), ".pop.open", "menu das lojas");
    await conferir(() => page.getByTestId("sino").click(), "[data-testid=sino-painel]", "notificações");
    await conferir(() => page.keyboard.press("Control+k"), '[role=dialog][aria-label="Paleta de comandos"]', "paleta");
    await conferir(() => page.getByRole("button", { name: "Ajuda", exact: true }).click(), '.drawer.open[aria-label="Ajuda"]', "ajuda");
    await conferir(() => page.keyboard.press("Control+j"), '.drawer.open[aria-label="Assistente"]', "assistente");
    await page.goto("/agenda");
    await conferir(() => page.getByTestId("agenda-novo").click(), ".modal:has(.ag-form)", "janela de novo item");
  });

  test("arrastar a 125%: na agenda o item cai na hora solta, e o cartão do quadro acompanha o ponteiro", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    const titulo = `Reunião arrastada ${run}`;
    const item = await api.chamar("POST", "/agenda/itens", { tipo: "compromisso", titulo, inicio: `${hoje()}T09:00:00-03:00` });
    await page.goto("/agenda");
    const chip = page.getByTestId("agenda-item").filter({ hasText: titulo }).first();
    await expect(chip).toBeVisible();
    await chip.evaluate((el) => el.scrollIntoView({ block: "center" }));
    await assentar(page);
    const a = (await chip.boundingBox())!;
    // duas horas abaixo: 2 × 52 px de grade × 1,25 de zoom
    await page.mouse.move(a.x + a.width / 2, a.y + 6);
    await page.mouse.down();
    await page.mouse.move(a.x + a.width / 2, a.y + 6 + 130, { steps: 12 });
    await expect(page.locator(".ag-dica")).toContainText("11:00");
    await verificaNaTela(page.locator(".ag-dica"), "dica do arraste", { inteiro: true });
    await page.mouse.up();
    await expect(page.getByText(/Reagendado para/)).toBeVisible();
    await expect
      .poll(async () => {
        const itens = (await api.get(`/agenda?de=${hoje()}&ate=${hoje()}&camadas=meus`)).itens as { id: string; inicio: string }[];
        return Date.parse(itens.find((i) => i.id === item.id)?.inicio ?? "");
      })
      .toBe(Date.parse(`${hoje()}T11:00:00-03:00`));

    await api.chamar("PUT", "/eu/preferencias/visao_pedidos", { vendas: "quadro", orcamentos: "lista" });
    await page.goto("/vendas");
    const cartao = page.locator(".kc.arrastavel").first();
    await expect(cartao).toBeVisible();
    await assentar(page);
    const c = (await cartao.boundingBox())!;
    // pelo meio do cartão: em cima de um link ou botão dele o arraste não começa
    await page.mouse.move(c.x + c.width / 2, c.y + 30);
    await page.mouse.down();
    await page.mouse.move(c.x + c.width / 2 + 120, c.y + 110, { steps: 10 });
    const voo = page.locator(".kc.voando");
    await expect(voo).toBeVisible();
    const v = (await voo.boundingBox())!;
    expect(Math.abs(v.x - (c.x + 120)), "o cartão acompanha o ponteiro na horizontal").toBeLessThan(16);
    expect(Math.abs(v.y - (c.y + 80)), "o cartão acompanha o ponteiro na vertical").toBeLessThan(16);
    await page.keyboard.press("Escape");
    await page.mouse.up();
  });

  test("125% escolhido num notebook de 1366: telas principais inteiras", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: 125 });
    await page.setViewportSize({ width: 1366, height: 768 });
    const problemas: string[] = [];
    await page.goto("/");
    await expect.poll(() => zoomDe(page), { timeout: 20_000 }).toBe(125);
    for (const rota of ["/", "/vendas", "/vendas/novo", "/orcamentos", "/financeiro/contas-a-pagar", "/cadastros/clientes", "/cadastros/clientes/novo", "/itens/produtos", "/estoque/compras-produtos", "/agenda", "/configuracoes", "/relatorios"]) {
      problemas.push(...(await conferirRota(page, rota, 125)));
    }
    expect(problemas, problemas.join("\n")).toEqual([]);
  });

  test("a 100%, nome comprido de loja não atropela a seta e título de cartão não corta", async () => {
    await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: 100 });
    await duasLojas();
    for (const [width, height] of [[1366, 768], [1920, 1080]] as const) {
      await page.setViewportSize({ width, height });
      await page.goto("/");
      await expect.poll(() => zoomDe(page), { timeout: 20_000 }).toBe(100);
      await expect(page.locator(".pn-titulo").first()).toBeVisible();
      await semEsqueleto(page);
      await assentar(page);
      const cortados = await page.locator(".pn-titulo").evaluateAll((ts) => ts.filter((t) => t.scrollHeight > t.clientHeight + 1 || t.scrollWidth > t.clientWidth + 1).map((t) => t.textContent));
      expect(cortados, `títulos cortados em ${width}`).toEqual([]);
      const folga = await page.getByTestId("loja-atual").evaluate((botao) => {
        const nome = botao.querySelector<HTMLElement>(".n")!;
        nome.textContent = "Comércio de Materiais de Construção e Ferragens do Bairro Novo";
        const seta = botao.querySelector(":scope > svg:last-child")!.getBoundingClientRect();
        const faixa = document.createRange();
        faixa.selectNodeContents(nome);
        // o que se vê do nome é o texto cortado pela caixa dele; a caixa não pode passar da seta
        const fim = Math.min(faixa.getBoundingClientRect().right, nome.getBoundingClientRect().right || Infinity);
        return seta.left - fim;
      });
      expect(folga, `nome da loja sobre a seta em ${width}`).toBeGreaterThanOrEqual(0);
    }
    await page.setViewportSize(TELA);
  });

  test("a impressão não segue o zoom", async () => {
    // o teste anterior deixa 100% gravado; este precisa do zoom ligado
    await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: 125 });
    await page.goto("/vendas");
    await expect.poll(() => zoomDe(page), { timeout: 20_000 }).toBe(125);
    const limites = () =>
      page.evaluate(() => {
        const achados: string[] = [];
        for (const s of Array.from(document.styleSheets)) for (const r of Array.from(s.cssRules)) if (r instanceof CSSMediaRule && /max-width/.test(r.media.mediaText)) achados.push(r.media.mediaText);
        return achados.join("|");
      });
    const ampliado = await limites();
    // duas vezes seguidas antes do `afterprint` não pode fazer o zoom ser esquecido
    await page.evaluate(() => { window.dispatchEvent(new Event("beforeprint")); window.dispatchEvent(new Event("beforeprint")); });
    const noPapel = await limites();
    expect(noPapel).not.toBe(ampliado);
    await page.emulateMedia({ media: "print" });
    expect(await page.evaluate(() => getComputedStyle(document.documentElement).zoom)).toBe("1");
    await page.emulateMedia({ media: "screen" });
    await page.evaluate(() => window.dispatchEvent(new Event("afterprint")));
    expect(await limites()).toBe(ampliado);
  });
});
