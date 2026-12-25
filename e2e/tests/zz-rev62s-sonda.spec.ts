// toque:ok sonda de revisão (não vai para o repositório)
// data-real-arquivo: sonda de revisão
import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { entrar } from "./helpers/empresa";
import { assentar, semEsqueleto } from "./helpers/esperas";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { TEMPO } from "./helpers/tempos";

const TELA = { width: 1920, height: 1080 };
const diz = (nome: string, v: unknown) => console.log(`SONDA ${nome}: ${JSON.stringify(v)}`);
const zoomDe = (p: Page) => p.evaluate(() => Number(document.documentElement.dataset.zoom || 100));

test("sondas do tamanho automático", async ({ browser, playwright }, info) => {
  test.setTimeout(TEMPO.outro(900_000));
  const req = await playwright.request.newContext({ baseURL: info.project.use.baseURL });
  const api = await empresaPorApi(req, { prefixo: "rev62s", empresa: "Sonda revisão", nome: "Admin Sonda", base }, info);
  await api.chamar("POST", "/dados-exemplo/carregar", {});
  const ctx = await browser.newContext({ viewport: TELA, locale: "pt-BR", timezoneId: "America/Sao_Paulo" });
  await ctx.addInitScript(() => { window.print = () => {}; });
  const page = await ctx.newPage();
  await entrar(page, api.email, { aguardarSaida: true });
  await fazerDepois(page);
  await expect(page.getByTestId("menu-conta")).toBeVisible();
  diz("zoom inicial", await zoomDe(page));

  // 1. unidades de rolagem e de janela com zoom no <html> (rolarAteCampo, Popover)
  diz("unidades", await page.evaluate(async () => {
    const caixa = document.createElement("div");
    caixa.style.cssText = "position:fixed;left:0;top:0;width:200px;height:200px;overflow:auto;z-index:99999";
    caixa.innerHTML = '<div style="height:2000px"><i style="display:block;height:10px"></i></div>';
    document.body.appendChild(caixa);
    const i = caixa.querySelector("i")!;
    const a = i.getBoundingClientRect().top;
    caixa.scrollBy({ top: 100 });
    const porCaixa = a - i.getBoundingClientRect().top;
    caixa.remove();
    const alto = document.createElement("div");
    alto.style.cssText = "height:4000px";
    document.body.appendChild(alto);
    const b = alto.getBoundingClientRect().top;
    window.scrollBy(0, 100);
    const porJanela = b - alto.getBoundingClientRect().top;
    const sy = window.scrollY;
    window.scrollTo(0, 0);
    alto.remove();
    return { porCaixa, porJanela, scrollY: sy, clientWidth: document.documentElement.clientWidth, innerWidth, innerHeight };
  }));

  // 2. menus (Popover) depois de rolar a página, nas listas
  await page.setViewportSize({ width: 1920, height: 560 });
  for (const rota of ["/vendas", "/itens/produtos", "/cadastros/clientes", "/financeiro/contas-a-receber", "/orcamentos"]) {
    await page.goto(rota);
    await expect(page.locator("main")).toBeVisible();
    await semEsqueleto(page);
    await assentar(page);
    await page.evaluate(() => window.scrollTo(0, 100000));
    await assentar(page);
    const achado = await page.evaluate(() => {
      const bts = [...document.querySelectorAll<HTMLElement>("main button[aria-expanded], main table button")].filter((b) => {
        const r = b.getBoundingClientRect();
        return b.checkVisibility() && r.top > 90 && r.bottom < innerHeight - 20;
      });
      const b = bts.at(-1);
      if (!b) return false;
      b.setAttribute("data-sonda", "1");
      return true;
    });
    if (!achado) { diz(`menu ${rota}`, "sem botão"); continue; }
    const bt = page.locator("[data-sonda]");
    await bt.click();
    const pop = page.locator(".pop.open").first();
    if (!(await pop.isVisible().catch(() => false))) { diz(`menu ${rota}`, `sem .pop: ${await bt.getAttribute("aria-label")}`); continue; }
    await assentar(page);
    const [p, b] = [(await pop.boundingBox())!, (await bt.boundingBox())!];
    diz(`menu ${rota}`, { rolagem: await page.evaluate(() => scrollY), botao: b, pop: p, folgaAbaixo: p.y - (b.y + b.height), direita: p.x + p.width - (b.x + b.width), esquerda: p.x - b.x });
    await page.screenshot({ path: info.outputPath(`menu${rota.replaceAll("/", "-")}.png`) });
    await page.keyboard.press("Escape");
  }
  await page.setViewportSize(TELA);

  // 3. dica dos gráficos do Painel
  await page.goto("/");
  await semEsqueleto(page);
  await assentar(page);
  const alvos = page.locator(".pn-w .pn-hit, .pn-w svg path[class], .pn-w svg rect[class]");
  const n = await alvos.count();
  let vistos = 0;
  for (let i = 0; i < n && vistos < 4; i += Math.max(1, Math.floor(n / 8))) {
    const el = alvos.nth(i);
    await el.scrollIntoViewIfNeeded().catch(() => {});
    const c = await el.boundingBox();
    if (!c || c.width < 2) continue;
    const m = { x: c.x + c.width / 2, y: c.y + c.height / 2 };
    await page.mouse.move(m.x, m.y);
    const d = page.locator(".pn-dica.on");
    if (!(await d.isVisible().catch(() => false))) continue;
    await assentar(page);
    const b = (await d.boundingBox())!;
    vistos++;
    diz("dica", { mouse: m, dica: b, dx: b.x - m.x, dy: b.y - m.y });
    await page.mouse.move(5, 5);
  }
  diz("dicas vistas", vistos);

  // 4. janela de meia tela num monitor de 1920 (screen 1920, janela estreita)
  for (const width of [950, 960, 1024]) {
    const c2 = await browser.newContext({ viewport: { width, height: 1000 }, screen: { width: 1920, height: 1080 }, locale: "pt-BR" });
    const p2 = await c2.newPage();
    await entrar(p2, api.email, { aguardarSaida: true });
    await p2.goto("/vendas");
    await expect(p2.locator("main")).toBeVisible();
    await semEsqueleto(p2);
    diz(`meia tela ${width}`, { zoom: await zoomDe(p2), ui: await p2.evaluate(() => document.documentElement.dataset.ui) });
    await p2.screenshot({ path: info.outputPath(`meia-${width}.png`) });
    await c2.close();
  }

  // 5. impressão: a mesma geometria com 100% e com 125%
  const venda = ((await api.get("/vendas")).items as { id: string }[])[0]!.id;
  const rel = ((await api.get("/relatorios")) as { id: string; grupo: string }[])[0]!;
  const rotas = [`/imprimir/venda?ids=${venda}`, `/imprimir/cupom?id=${venda}`, `/vendas/${venda}`, `/relatorios/${rel.grupo}/${rel.id}`, "/vendas", "/financeiro/contas-a-receber"];
  const medir = async (rota: string, pct: number) => {
    await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: pct });
    await page.setViewportSize(TELA);
    await page.goto(rota);
    await expect.poll(() => zoomDe(page), { timeout: 20_000 }).toBe(pct);
    await semEsqueleto(page);
    await assentar(page);
    await page.waitForTimeout(800);
    // o papel: largura de uma A4 em px de CSS
    await page.setViewportSize({ width: 794, height: 1123 });
    await expect.poll(() => zoomDe(page)).toBe(pct);
    await page.evaluate(() => window.dispatchEvent(new Event("beforeprint")));
    await page.emulateMedia({ media: "print" });
    await page.waitForTimeout(500);
    const geo = await page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>("body *")]
        .filter((e) => e.checkVisibility() && !e.closest(".toasts"))
        .map((e) => { const r = e.getBoundingClientRect(); return `${e.tagName}.${typeof e.className === "string" ? e.className : ""} ${Math.round(r.x)},${Math.round(r.y)},${Math.round(r.width)},${Math.round(r.height)} ${getComputedStyle(e).fontSize}`; }));
    const foto = await page.screenshot({ fullPage: true });
    await info.attach(`papel${pct}-${rota.replace(/\W+/g, "-")}.png`, { body: foto, contentType: "image/png" });
    await page.emulateMedia({ media: "screen" });
    await page.evaluate(() => window.dispatchEvent(new Event("afterprint")));
    return { geo, foto };
  };
  for (const rota of rotas) {
    const a = await medir(rota, 100);
    const b = await medir(rota, 125);
    const difs = [];
    for (let i = 0; i < Math.max(a.geo.length, b.geo.length); i++) if (a.geo[i] !== b.geo[i]) difs.push([a.geo[i], b.geo[i]]);
    diz(`impressao ${rota}`, { elementos: [a.geo.length, b.geo.length], diferentes: difs.length, fotoIgual: a.foto.equals(b.foto), amostra: difs.slice(0, 8) });
  }

  // 6. beforeprint duas vezes antes do afterprint
  await page.setViewportSize(TELA);
  await page.goto("/vendas");
  await expect.poll(() => zoomDe(page), { timeout: 20_000 }).toBe(125);
  await semEsqueleto(page);
  const limites = () => page.evaluate(() => [...document.styleSheets].flatMap((s) => [...s.cssRules]).filter((r): r is CSSMediaRule => r instanceof CSSMediaRule && /max-width/.test(r.media.mediaText)).slice(0, 3).map((r) => r.media.mediaText));
  const antes = await limites();
  await page.evaluate(() => { for (const t of ["beforeprint", "beforeprint", "afterprint"]) window.dispatchEvent(new Event(t)); });
  diz("duplo beforeprint", { antes, depois: await limites() });

  // 7. aparelho novo com a conta em 150%: sequência de zoom na carga
  await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: 150 });
  const c3 = await browser.newContext({ viewport: TELA, locale: "pt-BR" });
  await c3.addInitScript(() => {
    const w = window as unknown as { __z: string[] };
    w.__z = [];
    new MutationObserver(() => { const z = document.documentElement?.dataset.zoom ?? "100"; if (w.__z.at(-1) !== z) w.__z.push(z); }).observe(document, { subtree: true, attributes: true, attributeFilter: ["data-zoom"], childList: true });
  });
  const p3 = await c3.newPage();
  await entrar(p3, api.email, { aguardarSaida: true });
  await expect.poll(() => zoomDe(p3), { timeout: 20_000 }).toBe(150);
  diz("aparelho novo", await p3.evaluate(() => (window as unknown as { __z: string[] }).__z));
  await c3.close();

  await ctx.close();
  await req.dispose();
});
