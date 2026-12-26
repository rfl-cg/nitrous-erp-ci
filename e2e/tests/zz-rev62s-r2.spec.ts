// toque:ok sonda de revisão (só local): o automático só existe no computador; o toque é conferido por contexto próprio
import { expect, test, type APIRequestContext, type Browser, type BrowserContext, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { entrar } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { TEMPO } from "./helpers/tempos";

const TELA = { width: 1920, height: 1080 };
const LOCAL = { locale: "pt-BR", timezoneId: "America/Sao_Paulo" };
const zoomDe = (p: Page) => p.evaluate(() => Number(document.documentElement.dataset.zoom || 100));
const uiDe = (p: Page) => p.evaluate(() => document.documentElement.dataset.ui ?? "");
const log = (nome: string, dado: unknown) => console.log(`SONDA ${nome} ${JSON.stringify(dado)}`);

/** Grava, desde o começo do documento, cada valor que data-zoom e data-ui assumem. */
const gravar = () => {
  const w = window as unknown as { __hist: string[] };
  w.__hist = [];
  const ver = () => {
    const r = document.documentElement;
    if (!r) return;
    const s = `${r.dataset.zoom ?? "100"}/${r.dataset.ui ?? "-"}`;
    if (w.__hist[w.__hist.length - 1] !== s) w.__hist.push(s);
  };
  new MutationObserver(ver).observe(document, { subtree: true, attributes: true, attributeFilter: ["data-zoom", "data-ui"] });
};
const hist = (p: Page) => p.evaluate(() => (window as unknown as { __hist: string[] }).__hist);
const zerarHist = (p: Page) => p.evaluate(() => { (window as unknown as { __hist: string[] }).__hist.length = 0; });

async function quieto(p: Page) {
  await semEsqueleto(p);
  await assentar(p);
}

let requisicoes: APIRequestContext;
let api: Awaited<ReturnType<typeof empresaPorApi>>;
let contexto: BrowserContext;
let page: Page;

async function logado(browser: Browser, opcoes: Parameters<Browser["newContext"]>[0]) {
  const c = await browser.newContext({ ...LOCAL, ...opcoes });
  await c.addInitScript(gravar);
  const p = await c.newPage();
  await entrar(p, api.email, { aguardarSaida: true });
  await fazerDepois(p);
  return { c, p };
}

test.beforeAll(async ({ browser, playwright }) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const info = test.info();
  requisicoes = await playwright.request.newContext({ baseURL: info.project.use.baseURL });
  api = await empresaPorApi(requisicoes, { prefixo: "rev62s-r2", empresa: `Sonda R2 ${Date.now().toString(36)}`, nome: "Admin Sonda", base }, info);
  await api.chamar("POST", "/dados-exemplo/carregar", {});
  ({ c: contexto, p: page } = await logado(browser, { viewport: TELA, screen: TELA }));
});
test.afterAll(async () => {
  await contexto?.close();
  await requisicoes?.dispose();
});

test("primeira pintura e módulo concordam na borda, e a janela estreita que maximiza ganha 125%", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const anonimo: Record<number, unknown> = {};
  for (const width of [767, 768, 950, 959, 960, 961]) {
    const c = await browser.newContext({ ...LOCAL, viewport: { width, height: 900 }, screen: TELA });
    await c.addInitScript(gravar);
    const p = await c.newPage();
    await p.goto("/login");
    await expect(p.getByRole("button", { name: /Entrar/ }).first()).toBeVisible();
    await quieto(p);
    const antes = await zoomDe(p);
    // um `resize` sem mudar nada faz o módulo refazer a conta: tem de dar o mesmo que o script do index.html
    await p.evaluate(() => window.dispatchEvent(new Event("resize")));
    anonimo[width] = { hist: await hist(p), antes, depois: await zoomDe(p), ui: await uiDe(p) };
    expect.soft(await zoomDe(p), `${width}: módulo x script`).toBe(antes);
    expect.soft(antes, `${width}`).toBe(width >= 960 ? 125 : 100);
    await c.close();
  }
  log("anonimo", anonimo);
  const { c, p } = await logado(browser, { viewport: { width: 950, height: 900 }, screen: TELA });
  await p.goto("/");
  await expect(p.getByTestId("menu-conta")).toBeVisible();
  await quieto(p);
  const carga = await hist(p);
  log("logado950", { carga, zoom: await zoomDe(p), ui: await uiDe(p) });
  expect.soft(await zoomDe(p)).toBe(100);
  expect.soft(await uiDe(p)).toBe("desktop");
  await zerarHist(p);
  await p.setViewportSize(TELA);
  await expect.soft.poll(() => zoomDe(p)).toBe(125);
  log("logado950-maximiza", await hist(p));
  await c.close();
});

test("vai e volta na borda: uma troca por travessia, nenhuma por altura, sem celular", async () => {
  test.setTimeout(TEMPO.fluxoLongo);
  await page.setViewportSize(TELA);
  await page.goto("/");
  await expect(page.getByTestId("menu-conta")).toBeVisible();
  await quieto(page);
  log("barra", await page.evaluate(() => ({ inner: innerWidth, client: document.documentElement.clientWidth })));
  await page.addStyleTag({ content: "html{overflow-y:scroll}::-webkit-scrollbar{width:17px}" });
  log("barra-forcada", await page.evaluate(() => ({ inner: innerWidth, client: document.documentElement.clientWidth })));
  await page.setViewportSize({ width: 960, height: 900 });
  await assentar(page);
  await zerarHist(page);
  for (let i = 0; i < 5; i++) {
    await page.setViewportSize({ width: 959, height: 900 });
    await assentar(page);
    await page.setViewportSize({ width: 960, height: 900 });
    await assentar(page);
  }
  const travessias = await hist(page);
  log("travessias", travessias);
  expect.soft(travessias.length).toBe(10);
  expect.soft(travessias.filter((s) => !s.endsWith("desktop"))).toEqual([]);
  await zerarHist(page);
  for (const height of [500, 1000, 600, 900]) await page.setViewportSize({ width: 960, height });
  await assentar(page);
  expect.soft(await hist(page), "só a altura").toEqual([]);
});

const flutuantes = (p: Page) =>
  p.evaluate(() => {
    const r = (e: Element) => { const b = e.getBoundingClientRect(); return [Math.round(b.left), Math.round(b.top), Math.round(b.right), Math.round(b.bottom)]; };
    const gatilho = document.querySelector('[data-sonda="gatilho"]');
    const abertos = [...document.querySelectorAll<HTMLElement>('.pop.open, [role="menu"], [role="listbox"], [role="dialog"], .cmdk')]
      .filter((e) => e.checkVisibility({ visibilityProperty: true, opacityProperty: true }) && e.getBoundingClientRect().width > 0)
      .map((e) => {
        const b = e.getBoundingClientRect();
        return { cls: e.className.toString().slice(0, 40), ret: r(e), fora: b.right > innerWidth + 1 || b.bottom > innerHeight + 1 || b.left < -1 || b.top < -1 };
      });
    return { gatilho: gatilho ? r(gatilho) : null, abertos, zoom: document.documentElement.dataset.zoom ?? "100", janela: [innerWidth, innerHeight] };
  });

test("flutuantes abertos atravessando a borda (automático contra 100% escolhido)", async () => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  for (const escolha of [null, 100] as const) {
    if (escolha) await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: escolha });
    else await api.chamar("DELETE", "/eu/preferencias/tamanho_tela");
    for (const rota of ["/", "/vendas", "/financeiro/contas-a-receber", "/itens/produtos"]) {
      await page.setViewportSize(TELA);
      await page.goto(rota);
      await expect(page.getByTestId("menu-conta")).toBeVisible();
      await quieto(page);
      const total = await page.evaluate(() => {
        let n = 0;
        for (const b of document.querySelectorAll<HTMLElement>('[data-testid="menu-conta"], main [aria-haspopup], main [aria-expanded], main thead button')) {
          if (n < 5 && !b.dataset.sondaN && b.checkVisibility({ visibilityProperty: true })) b.dataset.sondaN = String(n++);
        }
        return n;
      });
      for (let i = 0; i < total; i++) {
        const b = page.locator(`[data-sonda-n="${i}"]`);
        if (!(await b.isVisible())) continue;
        const nome = await b.evaluate((e) => { e.dataset.sonda = "gatilho"; return (e.getAttribute("aria-label") ?? e.textContent ?? "").trim().slice(0, 30); });
        await b.click();
        await assentar(page);
        const em1920 = await flutuantes(page);
        await page.setViewportSize({ width: 950, height: 1000 });
        await assentar(page);
        const em950 = await flutuantes(page);
        await page.setViewportSize(TELA);
        await assentar(page);
        const volta = await flutuantes(page);
        log(`pop ${escolha ?? "auto"} ${rota} «${nome}»`, { em1920, em950, volta });
        await page.keyboard.press("Escape");
        await page.locator('[data-sonda="gatilho"]').evaluateAll((es) => es.forEach((e) => delete (e as HTMLElement).dataset.sonda));
        await assentar(page);
      }
    }
    await page.setViewportSize(TELA);
    await page.goto("/");
    await expect(page.getByTestId("menu-conta")).toBeVisible();
    await quieto(page);
    await page.keyboard.press("Control+k");
    await assentar(page);
    const k1 = await flutuantes(page);
    await page.setViewportSize({ width: 950, height: 1000 });
    await assentar(page);
    log(`paleta ${escolha ?? "auto"}`, { em1920: k1, em950: await flutuantes(page) });
    await page.keyboard.press("Escape");
    await page.setViewportSize(TELA);
  }
  await api.chamar("DELETE", "/eu/preferencias/tamanho_tela");
});

test("gaveta redimensionada no meio da animação termina no lugar", async () => {
  test.setTimeout(TEMPO.fluxoLongo);
  await page.setViewportSize(TELA);
  await page.goto("/configuracoes/integracoes");
  await quieto(page);
  const medir = () =>
    page.evaluate(() => {
      const d = document.querySelector<HTMLElement>(".drawer");
      if (!d) return null;
      const b = d.getBoundingClientRect();
      return { aberta: d.classList.contains("open"), l: Math.round(b.left), t: Math.round(b.top), r: Math.round(b.right), b: Math.round(b.bottom), w: innerWidth, h: innerHeight, z: document.documentElement.dataset.zoom ?? "100" };
    });
  await page.locator('[data-testid^="int-app-"]').first().click();
  await page.setViewportSize({ width: 950, height: 1000 });
  await assentar(page);
  const em950 = await medir();
  await page.setViewportSize(TELA);
  await assentar(page);
  const em1920 = await medir();
  await page.keyboard.press("Escape");
  await page.setViewportSize({ width: 950, height: 1000 });
  await assentar(page);
  const fechada = await medir();
  log("gaveta", { em950, em1920, fechada });
  for (const [d, z] of [[em950, 1], [em1920, 1.25]] as const) {
    expect.soft(d?.aberta).toBe(true);
    expect.soft(Math.abs(d!.w - d!.r - 12 * z)).toBeLessThanOrEqual(2);
    expect.soft(Math.abs(d!.h - d!.b - 12 * z)).toBeLessThanOrEqual(2);
  }
  expect.soft(fechada!.l).toBeGreaterThanOrEqual(fechada!.w);
  await page.setViewportSize(TELA);
});

test("graficos depois de redimensionar ao vivo: o desenho acompanha a largura", async () => {
  test.setTimeout(TEMPO.fluxoLongo);
  const foto = () =>
    page.evaluate(() => ({
      z: document.documentElement.dataset.zoom ?? "100",
      // [largura do viewBox, largura em CSS do svg, quanto passa do pai]: desenho velho aparece como viewBox diferente da largura
      svgs: [...document.querySelectorAll<SVGSVGElement>('svg[role="img"], svg.pn-spark')]
        .filter((s) => s.getBoundingClientRect().width > 40)
        .map((s) => [Math.round(s.viewBox.baseVal.width), Math.round(parseFloat(getComputedStyle(s).width)), Math.round(s.getBoundingClientRect().right - s.parentElement!.getBoundingClientRect().right)]),
    }));
  for (const rota of ["/", "/financeiro/fluxo-de-caixa"]) {
    await page.setViewportSize(TELA);
    await page.goto(rota);
    await quieto(page);
    await expect.soft(page.locator('svg[role="img"], svg.pn-spark').first()).toBeVisible({ timeout: 20_000 });
    await quieto(page);
    const inicio = await foto();
    await page.setViewportSize({ width: 950, height: 1080 });
    await quieto(page);
    const vivo950 = await foto();
    await page.reload();
    await quieto(page);
    await expect.soft(page.locator('svg[role="img"], svg.pn-spark').first()).toBeVisible({ timeout: 20_000 });
    await quieto(page);
    const novo950 = await foto();
    await page.setViewportSize(TELA);
    await quieto(page);
    const volta = await foto();
    log(`graficos ${rota}`, { inicio, vivo950, novo950, volta });
  }
});

test("rolagem até o campo dentro de uma caixa, a 125% e a 100%", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  // só o servidor de desenvolvimento deixa importar o módulo
  const c = await browser.newContext({ ...LOCAL, viewport: TELA, screen: TELA });
  const p = await c.newPage();
  await p.goto(`${process.env.E2E_DEV_URL}/login`);
  await expect(p.getByRole("button", { name: /Entrar/ }).first()).toBeVisible();
  await quieto(p);
  const rodar = () =>
    p.evaluate(async () => {
      const m = (await import(/* @vite-ignore */ "/src/ui/viewport-formulario.ts" as string)) as { rolarAteCampo: (c: HTMLElement, b: ScrollBehavior) => unknown };
      const saida: Record<string, unknown> = {};
      for (const papel of ["dialog", "group"]) {
        for (const alvo of [8, 20, 30]) {
          const caixa = document.createElement("div");
          caixa.setAttribute("role", papel);
          caixa.style.cssText = "position:fixed;left:40px;top:100px;width:320px;height:360px;overflow:auto;z-index:999;background:#fff";
          for (let i = 0; i < 40; i++) {
            const d = document.createElement("div");
            d.style.cssText = "height:60px";
            d.innerHTML = "<input style='height:32px'>";
            caixa.append(d);
          }
          document.body.append(caixa);
          caixa.scrollTop = alvo === 8 ? caixa.scrollHeight : 0;
          const campo = caixa.querySelectorAll("input")[alvo]!;
          m.rolarAteCampo(campo, "instant");
          const a = campo.getBoundingClientRect(), b = caixa.getBoundingClientRect();
          saida[`${papel} campo ${alvo}`] = { desvio: Math.round((a.top + a.bottom) / 2 - (b.top + b.bottom) / 2), dentro: a.top >= b.top && a.bottom <= b.bottom };
          caixa.remove();
        }
      }
      return { z: document.documentElement.dataset.zoom ?? "100", saida };
    });
  const a125 = await rodar();
  await p.setViewportSize({ width: 950, height: 1080 });
  await expect.poll(() => zoomDe(p)).toBe(100);
  const a100 = await rodar();
  log("rolagem", { a125, a100 });
  await c.close();
  for (const r of [a125, a100]) {
    for (const [nome, v] of Object.entries(r.saida as Record<string, { desvio: number; dentro: boolean }>)) {
      expect.soft(v.dentro, `${r.z} ${nome}`).toBe(true);
      expect.soft(Math.abs(v.desvio), `${r.z} ${nome}`).toBeLessThanOrEqual(3);
    }
  }
});

test("toque fica em 100% numa tela de 1920, também ao redimensionar", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { c, p } = await logado(browser, { viewport: { width: 1180, height: 820 }, screen: TELA, hasTouch: true, isMobile: true });
  await p.goto("/");
  await quieto(p);
  const vistos: unknown[] = [];
  for (const [width, height] of [[1180, 820], [820, 1180], [1024, 768], [1366, 1024], [1920, 1080]]) {
    await p.setViewportSize({ width: width!, height: height! });
    await assentar(p);
    vistos.push({ width, zoom: await zoomDe(p), ui: await uiDe(p) });
    expect.soft(await zoomDe(p), `${width}`).toBe(100);
  }
  await p.reload();
  await quieto(p);
  log("toque", { vistos, carga: await hist(p) });
  expect.soft(await zoomDe(p)).toBe(100);
  await c.close();
});
