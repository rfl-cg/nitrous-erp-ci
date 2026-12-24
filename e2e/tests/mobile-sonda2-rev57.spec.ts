import { expect, request as playwrightRequest, test, type APIRequestContext, type BrowserContext, type Page } from "@playwright/test";
import { contextoDoPerfil } from "./helpers/perfil";
import { adicionarAoPedido, cartaoRascunho, clienteDoCache, guardado, linhaCat, pagarERevisar } from "./helpers/pedido-passos";
import { emailsUnicos, cadastrarEmpresa, apiLogada, SENHA, entrar } from "./helpers/empresa";

// Sonda da revisão (não entra no produto): o servidor salvou e a resposta se perdeu; o envio antigo chega atrasado; descarte no envio em lote.
const PWA = process.env.E2E_PWA_URL;
const run = Date.now().toString(36);
const ORCAMENTOS = /\/v1\/orcamentos$/;
const pausa = (ms: number) => new Promise((ok) => setTimeout(ok, ms));

test.describe("sonda 2 da revisão 57", () => {
  test.skip(!PWA, "defina E2E_PWA_URL");
  let ctx: BrowserContext;
  let page: Page;
  let api: APIRequestContext;
  let sessao: Awaited<ReturnType<typeof apiLogada>>;
  const item = `Sal Sonda ${run}`;
  const nomes = ["Perdida", "Atrasado", "Lote Um", "Lote Dois"].map((n) => `Cliente ${n} ${run}`);
  const ids: Record<string, string> = {};

  const orcamentos = async (nome: string) => ((await sessao.get(`/orcamentos?cliente_id=${ids[nome]}&per_page=50`)) as { items: { total: string }[] }).items.map((o) => o.total);
  const doAparelho = async (nome: string) =>
    ((await guardado(page, "rascunhos")) as { estado?: string; cliente?: { nome: string }; numero?: number; aviso_envio?: string; erros?: string[] }[])
      .filter((r) => r.estado && r.cliente?.nome === nome)
      .map((r) => `${r.estado}:${r.numero ?? ""}:${r.aviso_envio ?? ""}${(r.erros ?? []).join(" ")}`);
  const fila = async () => JSON.stringify(((await guardado(page, "fila")) as { tipo: string; estado: string }[]).map((i) => `${i.tipo}:${i.estado}`));
  const fecharFolha = async () => {
    await pausa(2000);
    const f = page.getByTestId("campo-sincronia-fechar");
    if (await f.isVisible()) await f.click();
  };

  async function pronto() {
    await page.goto("/campo");
    await fecharFolha();
    await expect.poll(async () => JSON.stringify(await guardado(page, "clientes")), { timeout: 30_000 }).toContain(nomes[3]!);
    await expect.poll(async () => (await guardado(page, "catalogo")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
    await expect.poll(async () => (await guardado(page, "formas_pagamento")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
    await page.evaluate(() => navigator.serviceWorker.ready.then(() => true));
    await expect.poll(() => page.evaluate(() => !!navigator.serviceWorker.controller)).toBe(true);
    await ctx.setOffline(true);
    await page.reload();
    await fecharFolha();
  }
  async function montar(nome: string) {
    await adicionarAoPedido(page, item);
    await clienteDoCache(page, nome);
    await pagarERevisar(page, nome);
  }
  async function naFila(nome: string) {
    await montar(nome);
    await page.getByTestId("campo-enviar").click();
    await expect(cartaoRascunho(page, nome).getByTestId("campo-rascunho-estado")).toHaveText("Na fila");
  }
  /** Sem sinal e com a página recarregada: tira da fila, põe mais uma unidade, manda de novo (vai para a fila). */
  async function corrigir(nome: string) {
    await page.reload();
    await fecharFolha();
    await cartaoRascunho(page, nome).getByRole("button", { name: /Abrir rascunho/ }).click();
    await page.getByTestId("campo-folha-continuar").click();
    await expect(page).toHaveURL(/\/campo\/revisar$/);
    await page.goto("/campo");
    await page.getByRole("searchbox", { name: "Buscar produto" }).fill(item);
    await linhaCat(page, item).getByRole("button", { name: `Mais ${item}` }).click();
    await expect(linhaCat(page, item).getByRole("group", { name: `Quantidade de ${item}` })).toContainText("2");
    await page.getByTestId("campo-barra-pedido").click();
    await pagarERevisar(page, nome);
    await page.getByTestId("campo-enviar").click();
    await expect(cartaoRascunho(page, nome).getByTestId("campo-rascunho-estado")).toHaveText("Na fila");
  }

  test.beforeAll(async ({ browser }, info) => {
    const emails = emailsUnicos("sondac", info);
    ctx = await contextoDoPerfil(browser, info, { baseURL: PWA });
    page = await ctx.newPage();
    api = await playwrightRequest.newContext({ baseURL: PWA });
    await cadastrarEmpresa(page, `Sonda C ${run}`, emails("admin"), { nome: "Admin Sonda" });
    sessao = await apiLogada(api, emails("admin"), { verificarGet: true });
    const loja = (await sessao.get("/lojas"))[0].id;
    const tabela = ((await sessao.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    await sessao.post("/produtos", { nome: item, custo: "3,00", precos: [{ tabela_id: tabela, valor: "5.00" }], lojas: [{ loja_id: loja, atual: "500" }] });
    for (const nome of nomes) ids[nome] = (await sessao.post("/clientes", { tipo_pessoa: "PF", nome })).id as string;
    const vendedor = ((await sessao.get("/grupos-acesso")) as { id: string; nome: string }[]).find((g) => g.nome === "Vendedor")!.id;
    await sessao.post("/funcionarios", { nome: "Sol Sonda", email: emails("vend"), lojas: [loja], acesso: { permitir: true, grupo_id: vendedor, senha: SENHA } });
    await ctx.clearCookies();
    await entrar(page, emails("vend"), { aguardarSaida: true });
  });

  test.afterEach(async () => {
    await ctx?.unroute(ORCAMENTOS);
    await ctx?.setOffline(false);
  });
  test.afterAll(async () => {
    await ctx?.close();
    await api?.dispose();
  });

  test("C1: o sistema salvou e a resposta se perdeu; recarrega, corrige e manda de novo", async () => {
    const nome = nomes[0]!;
    await pronto();
    await naFila(nome);
    let feito = () => {};
    const perdido = new Promise<void>((ok) => (feito = ok));
    let primeiro = true;
    await ctx.route(ORCAMENTOS, async (r) => {
      if (r.request().method() !== "POST" || !primeiro) return r.fallback();
      primeiro = false;
      const res = await r.fetch();
      console.log(`SONDA2 C1 o sistema respondeu ${res.status()} e o aparelho não recebe`);
      await r.abort("connectionreset");
      feito();
    });
    await ctx.setOffline(false);
    await perdido;
    await ctx.setOffline(true);
    await corrigir(nome);
    await ctx.setOffline(false);
    await expect.poll(async () => (await doAparelho(nome)).join("|"), { timeout: 60_000 }).toContain("enviado");
    console.log(`SONDA2 C1 orcamentos=${JSON.stringify(await orcamentos(nome))} aparelho=${JSON.stringify(await doAparelho(nome))} fila=${await fila()}`);
    await fecharFolha();
  });

  test("C2: o envio antigo chega ao sistema depois da correção", async () => {
    const nome = nomes[1]!;
    await pronto();
    await naFila(nome);
    let feito = () => {};
    const perdido = new Promise<void>((ok) => (feito = ok));
    let primeiro = true;
    let antigo: { url: string; headers: Record<string, string>; data: string } | undefined;
    await ctx.route(ORCAMENTOS, async (r) => {
      if (r.request().method() !== "POST" || !primeiro) return r.fallback();
      primeiro = false;
      const h = await r.request().allHeaders();
      antigo = { url: r.request().url(), headers: { authorization: h["authorization"]!, "content-type": "application/json", "idempotency-key": h["idempotency-key"]! }, data: r.request().postData()! };
      await r.abort("connectionreset");
      feito();
    });
    await ctx.setOffline(false);
    await perdido;
    await ctx.setOffline(true);
    await corrigir(nome);
    await ctx.setOffline(false);
    await expect.poll(async () => (await orcamentos(nome)).length, { timeout: 60_000 }).toBe(1);
    const tarde = await api.post(antigo!.url, { headers: antigo!.headers, data: antigo!.data });
    console.log(`SONDA2 C2 envio atrasado=${tarde.status()} ${(await tarde.text()).slice(0, 200)}`);
    console.log(`SONDA2 C2 orcamentos=${JSON.stringify(await orcamentos(nome))} aparelho=${JSON.stringify(await doAparelho(nome))} fila=${await fila()}`);
    await fecharFolha();
  });

  test("C3: descartar um pronto enquanto o lote envia o anterior", async () => {
    const [um, dois] = [nomes[2]!, nomes[3]!];
    await pronto();
    for (const nome of [um, dois]) {
      await montar(nome);
      await page.getByTestId("campo-salvar").click();
      await expect(cartaoRascunho(page, nome)).toHaveCount(1);
    }
    let soltar = () => {};
    let chegou = () => {};
    const livre = new Promise<void>((ok) => (soltar = ok));
    const noAr = new Promise<void>((ok) => (chegou = ok));
    let primeiro = true;
    await ctx.route(ORCAMENTOS, async (r) => {
      if (r.request().method() !== "POST" || !primeiro) return r.fallback();
      primeiro = false;
      chegou();
      await livre;
      return r.fallback();
    });
    await ctx.setOffline(false);
    await fecharFolha();
    await page.getByTestId("campo-enviar-prontos").click();
    await noAr;
    await cartaoRascunho(page, dois).getByRole("button", { name: /Abrir rascunho/ }).click();
    await page.getByTestId("campo-folha-descartar").click();
    const pergunta = page.getByRole("dialog", { name: "Descartar o rascunho?" });
    await pergunta.getByRole("button", { name: "Descartar" }).click();
    await expect(pergunta).toHaveCount(0);
    console.log(`SONDA2 C3 depois do descarte: aparelho=${JSON.stringify(await doAparelho(dois))}`);
    soltar();
    await expect.poll(async () => (await orcamentos(um)).length, { timeout: 60_000 }).toBe(1);
    await pausa(8000);
    console.log(`SONDA2 C3 um=${JSON.stringify(await orcamentos(um))} descartado=${JSON.stringify(await orcamentos(dois))} aparelho=${JSON.stringify(await doAparelho(dois))}`);
  });
});
