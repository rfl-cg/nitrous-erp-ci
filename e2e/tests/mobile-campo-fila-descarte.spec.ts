import { expect, request as playwrightRequest, test, type APIRequestContext, type BrowserContext, type Page, type Route } from "@playwright/test";
import { respostaProblema } from "./helpers/falhar-rota";
import { aplicarTema, TEMAS, verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { adicionarAoPedido, cartaoRascunho, clienteDoCache, guardado, linhaCat, montarPedido, pagarERevisar } from "./helpers/pedido-passos";
import { emailsUnicos, cadastrarEmpresa, apiLogada, SENHA, entrar } from "./helpers/empresa";
import { abrirPedidoDoCampo } from "./helpers/navegacao";

// O pedido na fila sai só depois de o aparelho sincronizar e conferir. Nesse meio tempo o vendedor pode descartá-lo ou tirá-lo da fila:
// antes do POST nada sai; com o POST já no ar o que sobe fica «No sistema» e o aparelho diz. Cada caso tem um segundo pedido atrás,
// que prova que a rodada passou. A conferência e o POST são segurados aqui. Precisa do BUILD de produção (service worker): E2E_PWA_URL.

const PWA = process.env.E2E_PWA_URL;
const run = Date.now().toString(36);
const CONFERIR = /\/v1\/campo\/conferir$/;
const ORCAMENTOS = /\/v1\/orcamentos$/;

test.describe.serial("Modo vendedor: descartar ou tirar da fila com o envio em curso", () => {
  test.skip(!PWA, "defina E2E_PWA_URL (build de produção servido por vite preview)");
  let ctx: BrowserContext;
  let page: Page;
  let api: APIRequestContext;
  let sessao: Awaited<ReturnType<typeof apiLogada>>;
  let toque = false;
  const item = `Sal Fila ${run}`;
  const alvos = ["Antes", "Recusa", "No Ar", "Correção"].map((n) => `Cliente ${n} ${run}`);
  const atras = ["Um", "Dois", "Três", "Quatro"].map((n) => `Cliente Atrás ${n} ${run}`);
  const lote = ["Primeiro", "Já Saiu", "Espera"].map((n) => `Cliente Lote ${n} ${run}`);
  const ids: Record<string, string> = {};
  /** O `cliente_id` de cada `POST /orcamentos` que o aparelho mandou. */
  const mandados: string[] = [];

  const orcamentosDe = async (nome: string) => ((await sessao.get(`/orcamentos?cliente_id=${ids[nome]}&per_page=50`)) as { items: { total: string }[] }).items;
  const rascunhosNoAparelho = async () => JSON.stringify(await guardado(page, "rascunhos"));
  const folhaSync = () => page.getByTestId("campo-sincronia");
  const nosDoisTemas = async () => {
    if (!toque) return;
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await verificaLayout(page, { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .sheet .btn" });
    }
    await aplicarTema(page, "light");
  };

  /** Segura o primeiro POST de `rota`; `soltar` decide o que ele recebe (sem argumento, segue para o sistema). */
  async function segurar(rota: RegExp) {
    let soltar!: (acao?: (r: Route) => Promise<void>) => void;
    const decisao = new Promise<(r: Route) => Promise<void>>((ok) => (soltar = (acao = (r) => r.fallback()) => ok(acao)));
    let chegou!: () => void;
    const noAr = new Promise<void>((ok) => (chegou = ok));
    let primeiro = true;
    await ctx.route(rota, async (r) => {
      if (r.request().method() !== "POST" || !primeiro) return r.fallback();
      primeiro = false;
      chegou();
      await (await decisao)(r);
    });
    return { noAr, soltar };
  }

  /** Sem sinal, põe na fila o pedido do caso e, atrás dele, o que serve de prova de que a rodada passou. */
  async function doisNaFila(i: number) {
    await page.goto("/campo");
    await expect.poll(async () => JSON.stringify(await guardado(page, "clientes")), { timeout: 30_000 }).toContain(atras[i]!);
    await expect.poll(async () => (await guardado(page, "catalogo")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
    await expect.poll(async () => (await guardado(page, "formas_pagamento")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
    await page.evaluate(() => navigator.serviceWorker.ready.then(() => true));
    await expect.poll(() => page.evaluate(() => !!navigator.serviceWorker.controller)).toBe(true);
    await ctx.setOffline(true);
    await page.reload();
    for (const nome of [alvos[i]!, atras[i]!]) {
      await adicionarAoPedido(page, item);
      await clienteDoCache(page, nome);
      await pagarERevisar(page, nome);
      await page.getByTestId("campo-enviar").click();
      await expect(cartaoRascunho(page, nome).getByTestId("campo-rascunho-estado")).toHaveText("Na fila");
    }
  }

  /** O sinal volta com a rota segurada: ainda não há resultado (a folha «Sincronização» não abre) e o rascunho é aberto. */
  async function sinalVoltaSegurando(rota: RegExp, nome: string) {
    const porta = await segurar(rota);
    await ctx.setOffline(false);
    await porta.noAr;
    await cartaoRascunho(page, nome).getByRole("button", { name: /Abrir rascunho/ }).click();
    return porta;
  }

  async function descartar() {
    await page.getByTestId("campo-folha-descartar").click();
    const pergunta = page.getByRole("dialog", { name: "Descartar o rascunho?" });
    await expect(pergunta).toContainText("Se o envio já começou, ele ainda pode chegar ao sistema");
    await nosDoisTemas();
    await pergunta.getByRole("button", { name: "Descartar" }).click();
    await expect(pergunta).toHaveCount(0);
  }

  /** O pedido de trás entrou no sistema; a folha do resultado abre e é fechada (senão voltaria a abrir no caso seguinte). */
  async function rodadaPassou(i: number) {
    await expect.poll(async () => (await orcamentosDe(atras[i]!)).length, { timeout: 60_000 }).toBe(1);
    expect(mandados).toContain(ids[atras[i]!]); // a contagem dos envios do aparelho está de pé
    await expect(folhaSync()).toBeVisible({ timeout: 30_000 });
    await page.getByTestId("campo-sincronia-fechar").click();
    await expect(folhaSync()).toHaveCount(0);
  }

  test.beforeAll(async ({ browser }, info) => {
    toque = perfil(info).toque;
    const emails = emailsUnicos("descarte", info);
    ctx = await contextoDoPerfil(browser, info, { baseURL: PWA });
    page = await ctx.newPage();
    api = await playwrightRequest.newContext({ baseURL: PWA });
    await cadastrarEmpresa(page, `Descarte ${run} ${info.project.name}`, emails("admin"), { nome: "Admin Descarte" });
    sessao = await apiLogada(api, emails("admin"), { verificarGet: true });
    const loja = (await sessao.get("/lojas"))[0].id;
    const tabela = ((await sessao.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    await sessao.post("/produtos", { nome: item, custo: "3,00", precos: [{ tabela_id: tabela, valor: "5.00" }], lojas: [{ loja_id: loja, atual: "500" }] });
    for (const nome of [...alvos, ...atras, ...lote]) ids[nome] = (await sessao.post("/clientes", { tipo_pessoa: "PF", nome })).id as string;
    const vendedor = ((await sessao.get("/grupos-acesso")) as { id: string; nome: string }[]).find((g) => g.nome === "Vendedor")!.id;
    await sessao.post("/funcionarios", { nome: "Davi Descarte", email: emails("vend"), lojas: [loja], acesso: { permitir: true, grupo_id: vendedor, senha: SENHA } });
    await ctx.clearCookies();
    await entrar(page, emails("vend"), { aguardarSaida: true });
    ctx.on("request", (r) => {
      if (r.method() !== "POST" || !ORCAMENTOS.test(r.url())) return;
      const corpo = r.postDataJSON() as { cliente_id?: string } | null; // o mesmo envio visto pelo service worker vem sem corpo
      if (corpo?.cliente_id) mandados.push(corpo.cliente_id);
    });
  });

  test.afterEach(async () => {
    await ctx?.unroute(CONFERIR);
    await ctx?.unroute(ORCAMENTOS);
  });

  test.afterAll(async () => {
    await ctx?.close();
    await api?.dispose();
  });

  test("descartado enquanto se conferia: o pedido não é mandado e o rascunho não volta", async () => {
    await doisNaFila(0);
    const porta = await sinalVoltaSegurando(CONFERIR, alvos[0]!);
    await descartar();
    porta.soltar();
    await rodadaPassou(0);
    expect(mandados).not.toContain(ids[alvos[0]!]);
    expect(await orcamentosDe(alvos[0]!)).toHaveLength(0);
    expect(await rascunhosNoAparelho()).not.toContain(alvos[0]!);
  });

  test("descartado com o envio no ar e recusado depois: o rascunho não volta", async () => {
    await doisNaFila(1);
    const porta = await sinalVoltaSegurando(ORCAMENTOS, alvos[1]!);
    await descartar();
    porta.soltar((r) => r.fulfill(respostaProblema(422, "Recusado", { detail: "Pedido recusado no teste" })));
    await rodadaPassou(1);
    expect(await orcamentosDe(alvos[1]!)).toHaveLength(0);
    expect(await rascunhosNoAparelho()).not.toContain(alvos[1]!);
    await expect(cartaoRascunho(page, alvos[1]!)).toHaveCount(0);
  });

  test("descartado com o envio no ar que dá certo: fica em «No sistema», com o aviso de que já tinha saído", async () => {
    await doisNaFila(2);
    const porta = await sinalVoltaSegurando(ORCAMENTOS, alvos[2]!);
    await descartar();
    porta.soltar();
    await rodadaPassou(2);
    expect(await orcamentosDe(alvos[2]!)).toHaveLength(1);
    await page.getByRole("tab", { name: /No sistema/ }).click();
    const aviso = page.getByTestId("campo-envio-aviso");
    await expect(aviso).toContainText(alvos[2]!);
    await expect(aviso).toContainText("já estava sendo enviado: está no sistema como orçamento nº");
    await nosDoisTemas();
  });

  test("«Tirar da fila e corrigir» enquanto se conferia: o conteúdo antigo não sai e a correção é a que vai", async () => {
    await doisNaFila(3);
    const porta = await sinalVoltaSegurando(CONFERIR, alvos[3]!);
    await page.getByTestId("campo-folha-continuar").click();
    await expect(page).toHaveURL(/\/campo\/revisar$/);
    porta.soltar();
    await rodadaPassou(3);
    expect(mandados).not.toContain(ids[alvos[3]!]);
    expect(await orcamentosDe(alvos[3]!)).toHaveLength(0);

    // a correção: mais uma unidade (o produto já está no pedido, então a linha tem o contador)
    await page.goto("/campo");
    await page.getByRole("searchbox", { name: "Buscar produto" }).fill(item);
    await linhaCat(page, item).getByRole("button", { name: `Mais ${item}` }).click();
    await expect(linhaCat(page, item).getByRole("group", { name: `Quantidade de ${item}` })).toContainText("2");
    await abrirPedidoDoCampo(page);
    await expect(page.getByTestId("campo-cliente-card")).toContainText(alvos[3]!);
    await pagarERevisar(page, alvos[3]!);
    await page.getByTestId("campo-enviar").click();
    await expect.poll(async () => (await orcamentosDe(alvos[3]!)).map((o) => o.total), { timeout: 30_000 }).toEqual(["10.00"]);
  });

  test("«Enviar N prontos»: o descartado que esperava a vez não sai; o descartado já no ar fica em «No sistema» com o aviso", async () => {
    const [primeiro, jaSaiu, espera] = lote as [string, string, string];
    await page.goto("/campo");
    await expect.poll(async () => JSON.stringify(await guardado(page, "clientes")), { timeout: 30_000 }).toContain(espera);
    for (const nome of lote) {
      await montarPedido(page, nome, item);
      await page.getByTestId("campo-salvar").click();
      await expect(cartaoRascunho(page, nome).getByTestId("campo-rascunho-estado")).toHaveText("Pronto");
    }
    // o último a se registrar pega o primeiro POST: o do primeiro pedido; o do segundo cai na outra trava
    const doSegundo = await segurar(ORCAMENTOS);
    const doPrimeiro = await segurar(ORCAMENTOS);
    await page.getByTestId("campo-enviar-prontos").click();
    await doPrimeiro.noAr;

    const abrir = (nome: string) => cartaoRascunho(page, nome).getByRole("button", { name: /Abrir rascunho/ }).click();
    const pergunta = page.getByRole("dialog", { name: "Descartar o rascunho?" });
    await abrir(espera);
    await page.getByTestId("campo-folha-descartar").click();
    await pergunta.getByRole("button", { name: "Descartar" }).click();
    await expect(cartaoRascunho(page, espera)).toHaveCount(0);

    // a pergunta do segundo fica aberta até o envio dele sair
    await abrir(jaSaiu);
    await page.getByTestId("campo-folha-descartar").click();
    await expect(pergunta).toBeVisible();
    doPrimeiro.soltar((r) => r.continue());
    await doSegundo.noAr;
    await pergunta.getByRole("button", { name: "Descartar" }).click();
    await expect(pergunta).toHaveCount(0);
    doSegundo.soltar();

    await expect.poll(async () => (await orcamentosDe(jaSaiu)).length, { timeout: 30_000 }).toBe(1);
    await page.getByRole("tab", { name: /No sistema/ }).click();
    const aviso = page.getByTestId("campo-envio-aviso");
    await expect(aviso).toContainText(jaSaiu);
    await expect(aviso).toContainText("já estava sendo enviado: está no sistema como orçamento nº");
    await expect(aviso).not.toContainText(primeiro);
    expect(await orcamentosDe(primeiro)).toHaveLength(1);
    expect(mandados).not.toContain(ids[espera]);
    expect(await orcamentosDe(espera)).toHaveLength(0);
    expect(await rascunhosNoAparelho()).not.toContain(espera);
  });
});
