// toque:ok sonda de revisão (não vai para o repositório)
// data-real-arquivo: sonda de revisão
import { expect, test, type Page } from "@playwright/test";
import { hoje } from "./datas";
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

  // 5. impressão: a mesma geometria com 100% e com 125%
  const venda = ((await api.get("/vendas")).items as { id: string }[])[0]!.id;
  const orc = ((await api.chamar("POST", "/orcamentos", { data: hoje(), cliente_id: ((await api.get("/clientes")).items as { id: string }[])[0]!.id, itens: [{ item_id: ((await api.get("/produtos")).items as { id: string }[])[0]!.id, quantidade: "2" }] })) as { id: string }).id;
  const rotas: [string, string][] = [[`/imprimir/venda?ids=${venda}`, ".doc"], [`/imprimir/orcamento?ids=${orc}`, ".doc"], [`/vendas/${venda}`, ".doc, main table"], ["/vendas", "main table"], ["/financeiro/contas-a-receber", "main table"], ["/cadastros/clientes", "main table"], ["/itens/produtos", "main table"]];
  const medir = async (rota: string, pronto: string, pct: number) => {
    await api.chamar("PUT", "/eu/preferencias/tamanho_tela", { percentual: pct });
    // páginas fora da casca (/imprimir) só leem a dica local
    await page.evaluate((v) => localStorage.setItem("nitrous:tamanho-tela", String(v)), pct);
    await page.goto(rota);
    await expect.poll(() => zoomDe(page), { timeout: 20_000 }).toBe(pct);
    await expect(page.locator(pronto).first()).toBeVisible();
    await semEsqueleto(page);
    await assentar(page);
    await page.evaluate(() => window.dispatchEvent(new Event("beforeprint")));
    await page.emulateMedia({ media: "print" });
    await assentar(page);
    const geo = await page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>("body *")]
        .filter((e) => e.checkVisibility() && !e.closest(".toasts, .dock, .sino-selo, [class*=sino]"))
        .map((e) => { const r = e.getBoundingClientRect(); return `${e.tagName}.${typeof e.className === "string" ? e.className : ""} ${Math.round(r.x)},${Math.round(r.y)},${Math.round(r.width)},${Math.round(r.height)} ${getComputedStyle(e).fontSize}`; }));
    const foto = await page.screenshot({ fullPage: true });
    await info.attach(`papel${pct}-${rota.replace(/\W+/g, "-")}.png`, { body: foto, contentType: "image/png" });
    await page.emulateMedia({ media: "screen" });
    await page.evaluate(() => window.dispatchEvent(new Event("afterprint")));
    return { geo, foto };
  };
  const partes = (t: string) => /^(.*) (\S+) (\S+)$/.exec(t)!.slice(1) as [string, string, string];
  const igual = (x?: string, y?: string) => {
    if (!x || !y) return false;
    const [nx, rx, fx] = partes(x);
    const [ny, ry, fy] = partes(y);
    return nx === ny && fx === fy && rx.split(",").every((v, i) => Math.abs(Number(v) - Number(ry.split(",")[i])) <= 2);
  };
  for (const [rota, pronto] of rotas) {
    const a = await medir(rota, pronto, 100);
    const b = await medir(rota, pronto, 125);
    const difs = [];
    for (let i = 0; i < Math.max(a.geo.length, b.geo.length); i++) if (!igual(a.geo[i], b.geo[i])) difs.push([a.geo[i], b.geo[i]]);
    diz(`impressao ${rota}`, { elementos: [a.geo.length, b.geo.length], diferentes: difs.length, fotoIgual: a.foto.equals(b.foto), amostra: difs.slice(0, 10) });
  }

  await ctx.close();
  await req.dispose();
});
