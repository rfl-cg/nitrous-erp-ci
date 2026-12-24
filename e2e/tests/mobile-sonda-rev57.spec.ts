import { expect, request as playwrightRequest, test, type APIRequestContext, type BrowserContext, type Page } from "@playwright/test";
import { respostaProblema } from "./helpers/falhar-rota";
import { contextoDoPerfil } from "./helpers/perfil";
import { adicionarAoPedido, cartaoRascunho, clienteDoCache, guardado, pagarERevisar } from "./helpers/pedido-passos";
import { emailsUnicos, cadastrarEmpresa, apiLogada, SENHA, entrar } from "./helpers/empresa";

// Sonda da revisão (não entra no produto): descarte com envio no ar e outra pessoa entrando em outra aba.
const PWA = process.env.E2E_PWA_URL;
const run = Date.now().toString(36);
const pausa = (ms: number) => new Promise((ok) => setTimeout(ok, ms));
const sub = (auth: string | undefined) => {
  if (!auth) return "-";
  try {
    return (JSON.parse(Buffer.from(auth.split(".")[1]!, "base64url").toString()) as { sub: string }).sub.slice(-6);
  } catch {
    return "?";
  }
};

test.describe("sonda revisão 57", () => {
  test.skip(!PWA, "defina E2E_PWA_URL");
  let ctx: BrowserContext;
  let outro: BrowserContext;
  let page: Page;
  let api: APIRequestContext;
  let sessao: Awaited<ReturnType<typeof apiLogada>>;
  let bloqueada = false;
  let clienteId = "";
  let vendA = "";
  let vendB = "";
  const produto = `Café Sonda ${run}`;
  const parada = `Mercearia Sonda ${run}`;

  const orcamentos = async () => ((await sessao.get(`/orcamentos?cliente_id=${clienteId}&per_page=50`)) as { items: unknown[] }).items.length;
  const rascunhos = async () => ((await guardado(page, "rascunhos")) as { estado?: string; cliente?: { nome: string }; numero?: number }[]).filter((r) => r.estado).map((r) => `${r.estado}:${r.numero ?? ""}`);
  const enfileirar = async () => {
    await adicionarAoPedido(page, produto);
    await clienteDoCache(page, parada);
    await pagarERevisar(page, parada);
    await page.getByTestId("campo-enviar").click();
    await expect(cartaoRascunho(page, parada).filter({ hasText: "Na fila" })).toHaveCount(1);
  };
  /** Segura o primeiro POST de `rota`; devolve quando ele chegou e como soltar. */
  const segurar = async (rota: RegExp, resposta?: "recusa") => {
    let soltar = () => {};
    let chegou = () => {};
    const livre = new Promise<void>((ok) => (soltar = ok));
    const noAr = new Promise<void>((ok) => (chegou = ok));
    let primeiro = true;
    await ctx.route(rota, async (r) => {
      if (r.request().method() !== "POST" || !primeiro) return r.fallback();
      primeiro = false;
      chegou();
      await livre;
      if (resposta === "recusa") return r.fulfill(respostaProblema(422, "Recusado", { detail: "Recusado pela sonda" }));
      return r.fallback();
    });
    return { noAr, soltar };
  };
  const descartarDaLista = async () => {
    // a folha «Sinal de volta» abre por cima quando a rodada começa: fecha, como a pessoa faria
    await pausa(1500);
    const sinc = page.getByRole("dialog", { name: /Sinal de volta|Sincronização/ });
    if (await sinc.isVisible()) await sinc.getByRole("button", { name: "Fechar" }).first().click();
    await page.getByTestId("campo-folha-descartar").click();
    await page.getByRole("button", { name: "Descartar", exact: true }).last().click();
    await expect(cartaoRascunho(page, parada).filter({ hasText: "Na fila" })).toHaveCount(0);
  };

  async function empresa(c: BrowserContext, mail: (s: string) => string, nome: string, vendedor: string) {
    const p = await c.newPage();
    await cadastrarEmpresa(p, `${nome} ${run}`, mail("admin"), { nome: "Admin Sonda" });
    const s = await apiLogada(api, mail("admin"), { verificarGet: true });
    const lojaId = (await s.get("/lojas"))[0].id as string;
    const grupo = await s.post("/grupos-acesso", { nome: "Vendedor da sonda", permissoes: ["rotas.visitar", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "cadastros.clientes.ver", "cadastros.clientes.criar"] });
    const vendedorId = (await s.post("/funcionarios", { nome: vendedor, email: mail("vend"), lojas: [lojaId], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } })).id as string;
    return { p, s, lojaId, vendedorId };
  }

  test.beforeAll(async ({ browser }, info) => {
    const a = emailsUnicos("sondaa", info);
    const b = emailsUnicos("sondab", info);
    ctx = await contextoDoPerfil(browser, info, { baseURL: PWA });
    outro = await contextoDoPerfil(browser, info, { baseURL: PWA });
    api = await playwrightRequest.newContext({ baseURL: PWA });
    const eb = await empresa(outro, b, "Sonda B", "Bruno Outro");
    void eb;
    vendB = b("vend");
    const ea = await empresa(ctx, a, "Sonda A", "Ana Sonda");
    vendA = a("vend");
    page = ea.p;
    sessao = ea.s;
    const tabela = ((await sessao.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    await sessao.post("/produtos", { nome: produto, custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: ea.lojaId, atual: "500" }] });
    clienteId = (await sessao.post("/clientes", { tipo_pessoa: "PF", nome: parada, vendedor_id: ea.vendedorId })).id as string;
    await ctx.route("**/v1/**", (r) => {
      let daAba = false;
      try {
        daAba = r.request().frame().page() === page;
      } catch {
        // pedido do service worker: não é da aba
      }
      return bloqueada && daAba ? r.abort("internetdisconnected") : r.fallback();
    });
    await ctx.clearCookies();
    await entrar(page, vendA, { aguardarSaida: true });
    await page.goto("/campo");
    await expect.poll(async () => (await guardado(page, "catalogo")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
    await expect.poll(async () => (await guardado(page, "clientes")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
    await expect.poll(async () => (await guardado(page, "formas_pagamento")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
  });

  test.afterAll(async () => {
    await ctx?.close();
    await outro?.close();
    await api?.dispose();
  });

  test("A1: descartar enquanto a conferência está no ar (o pedido ainda não saiu)", async () => {
    let posts = 0;
    page.on("request", (r) => {
      if (r.method() === "POST" && /\/v1\/orcamentos$/.test(r.url())) posts++;
    });
    await ctx.setOffline(true);
    await enfileirar();
    await cartaoRascunho(page, parada).getByRole("button", { name: /rascunho de/ }).click();
    const conferir = await segurar(/\/v1\/campo\/conferir$/);
    await ctx.setOffline(false);
    await conferir.noAr;
    const antes = posts;
    await descartarDaLista();
    console.log(`SONDA A1 depois do descarte: posts=${posts} rascunhos=${JSON.stringify(await rascunhos())}`);
    conferir.soltar();
    await pausa(8000);
    console.log(`SONDA A1 solta: posts_antes=${antes} posts_depois=${posts} orcamentos_no_sistema=${await orcamentos()} rascunhos=${JSON.stringify(await rascunhos())}`);
    await ctx.unroute(/\/v1\/campo\/conferir$/);
  });

  test("A2: descartar com o POST do pedido no ar e o sistema recusar depois", async () => {
    const antes = await orcamentos();
    await page.goto("/campo");
    await ctx.setOffline(true);
    const jaHavia = (await rascunhos()).length;
    await enfileirar();
    await cartaoRascunho(page, parada).filter({ hasText: "Na fila" }).getByRole("button", { name: /rascunho de/ }).click();
    const envio = await segurar(/\/v1\/orcamentos$/, "recusa");
    await ctx.setOffline(false);
    await envio.noAr;
    await descartarDaLista();
    console.log(`SONDA A2 depois do descarte: rascunhos=${JSON.stringify(await rascunhos())} (havia ${jaHavia})`);
    envio.soltar();
    await pausa(5000);
    console.log(`SONDA A2 solta: orcamentos=${antes}->${await orcamentos()} rascunhos=${JSON.stringify(await rascunhos())}`);
    await ctx.unroute(/\/v1\/orcamentos$/);
  });

  test("B: aba aberta sem sinal; outra pessoa entra em outra aba", async () => {
    const antes = await orcamentos();
    await page.goto("/campo");
    await ctx.setOffline(true);
    await enfileirar();
    await page.reload();
    await expect(cartaoRascunho(page, parada).filter({ hasText: "Na fila" })).toHaveCount(1);
    bloqueada = true;
    await ctx.setOffline(false);
    const vistos: string[] = [];
    page.on("request", (r) => {
      const u = new URL(r.url());
      if (u.pathname.startsWith("/v1/") && !bloqueada) {
        void r.response().then((x) => vistos.push(`${r.method()} ${u.pathname} sub=${sub(r.headers()["authorization"])} ${x?.status()}`));
      }
    });
    await ctx.clearCookies();
    const aba2 = await ctx.newPage();
    await entrar(aba2, vendB, { aguardarSaida: true });
    await aba2.goto("/campo");
    await expect.poll(async () => JSON.stringify(await guardado(aba2, "meta")), { timeout: 30_000 }).toContain("Bruno Outro");
    // a aba antiga, ainda sem sinal, troca de tela: a rota confere a sessão de novo com o que há no aparelho
    await page.locator('a[href="/campo"]').first().click();
    await pausa(3000);
    await page.locator('a[href="/campo/rascunhos"]').first().click();
    await pausa(3000);
    bloqueada = false;
    await page.evaluate(() => window.dispatchEvent(new Event("online")));
    await pausa(12_000);
    console.log(`SONDA B pedidos da aba antiga:\n${[...new Set(vistos)].map((v) => `SONDA B   ${v}`).join("\n")}`);
    console.log(`SONDA B orcamentos=${antes}->${await orcamentos()} rascunhos=${JSON.stringify(await rascunhos())}`);
    const fila = ((await guardado(page, "fila")) as { tipo: string; estado: string; erro?: string }[]).map((i) => `${i.tipo}:${i.estado}:${i.erro ?? ""}`);
    console.log(`SONDA B fila=${JSON.stringify(fila)}`);
    console.log(`SONDA B tela=${(await page.locator("body").innerText()).replace(/\s+/g, " ").slice(0, 600)}`);
  });
});
