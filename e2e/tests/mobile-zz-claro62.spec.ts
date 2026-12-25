import { expect, test, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { assentar } from "./helpers/esperas";
import { TEMPO } from "./helpers/tempos";
import { entrar, emailsUnicos } from "./helpers/empresa";
import { criarPedidoPublico } from "./helpers/pedido-publico";

// DESCARTÁVEL (não vai no pacote): fotografa telas e reprova no fim para o espelho guardar o relatório.
const falhas: string[] = [];
const run = Date.now().toString(36);

async function quieta(page: Page) {
  // descartável: dá um tempo às consultas antes de fotografar
  await page.evaluate(() => new Promise((r) => window.setTimeout(r, 1500)));
  await expect(page.locator(".skeleton, .skeleton-row, .pn-skel")).toHaveCount(0, { timeout: 8_000 }).catch(() => {});
  await assentar(page, 5_000).catch(() => {});
}

test.describe.serial("fotos do tema claro", () => {
  test.setTimeout(TEMPO.outro(900_000));
  let ids: Record<string, string> = {};
  let link = "";
  let portal = "";
  let emails: ReturnType<typeof emailsUnicos>;

  async function preparar(page: Page, info: TestInfo) {
    emails ??= emailsUnicos("claro", info);
    if (link) return;
    const { api, cliente, pedido } = await criarPedidoPublico(page.request, `Loja Claro ${run} ${info.project.name}`, emails("admin"));
    link = `/p/${pedido.token}`;
    await api.post("/dados-exemplo/carregar", {}).catch((e) => falhas.push("exemplo " + e));
    const p = await api.post(`/clientes/${cliente.id}/portal`, {}).catch(() => null);
    portal = p?.token ? `/portal/${p.token}` : ((p?.url as string | undefined)?.replace(/^https?:\/\/[^/]+/, "") ?? "");
    const um = async (rota: string) => { const r = await api.get(rota).catch(() => null); const l = (r?.items ?? r?.itens ?? r?.data ?? r) as { id: string }[] | undefined; return Array.isArray(l) && l[0] ? l[0].id : ""; };
    ids = { venda: await um("/vendas"), cliente: cliente.id, produto: await um("/produtos"), func: await um("/funcionarios") };
  }

  async function sessao(browser: import("@playwright/test").Browser, info: TestInfo, tema: "light" | "dark"): Promise<[BrowserContext, Page]> {
    const u = info.project.use;
    const ctx = await browser.newContext({ baseURL: u.baseURL, viewport: u.hasTouch ? u.viewport : { width: 1366, height: 860 }, hasTouch: u.hasTouch, isMobile: u.isMobile, deviceScaleFactor: u.hasTouch ? 2 : 1, locale: "pt-BR", timezoneId: "America/Sao_Paulo" });
    await ctx.addInitScript((t) => { const k = "nitrous:prefs"; let p: Record<string, unknown> = {}; try { p = JSON.parse(localStorage.getItem(k) ?? "{}"); } catch { /* vazio */ } localStorage.setItem(k, JSON.stringify({ ...p, theme: t })); }, tema);
    const page = await ctx.newPage();
    await preparar(page, info);
    await entrar(page, emails("admin"), { aguardarSaida: true });
    return [ctx, page];
  }

  function fotografo(page: Page, info: TestInfo, tema: string) {
    return async (nome: string, caminho: string | null, acao?: () => Promise<unknown>) => {
      try {
        if (caminho !== null) { await page.goto(caminho); await quieta(page); }
        if (acao) { await acao(); await quieta(page); }
        await info.attach(`${info.project.name}-${tema}-${nome}`, { body: await page.screenshot({ type: "png" }), contentType: "image/png" });
      } catch (e) { falhas.push(`${tema} ${nome}: ${String(e).split("\n")[0]}`); }
      finally { await page.keyboard.press("Escape").catch(() => {}); }
    };
  }

  test("chave", async ({ browser }, info) => {
    const [ctx, page] = await sessao(browser, info, "light");
    const foto = fotografo(page, info, "claro");
    const toque = !!info.project.use.hasTouch;
    const chave: [string, string][] = [["painel", "/"], ["vendas", "/vendas"], ["venda-form", "/vendas/novo"], ["produto-form", "/itens/produtos/novo"], ["financeiro", "/financeiro"], ["estoque", "/estoque"], ["configuracoes", "/configuracoes"]];
    for (const [n, c] of chave) if (!toque) await foto(n, c);
    if (toque) {
      await foto("campo", "/campo");
      await foto("painel", "/");
      await info.attach(`${info.project.name}-claro-painel-inteiro`, { body: await page.screenshot({ type: "png", fullPage: true }), contentType: "image/png" });
    }
    await ctx.close();
  });

  test("fim", async ({}, info) => {
    await info.attach("falhas", { body: falhas.join("\n") || "nenhuma", contentType: "text/plain" });
    throw new Error("fotos prontas; falhas: " + falhas.join(" | "));
  });
});
