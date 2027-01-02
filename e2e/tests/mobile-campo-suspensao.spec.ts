import { expect, test, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { capturar } from "./helpers/capturas";
import { verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { assinarDaRevisao, cartaoRascunho, guardado, montarPedido, salvarDaRevisao } from "./helpers/pedido-passos";
import { entrar, emailsUnicos, cadastrarEmpresa, apiLogada, SENHA } from "./helpers/empresa";
import { abrirQuadroSemLocalizacao, deixarGuardado, desenharAssinatura } from "./helpers/assinatura-quadro";
import { respostaProblema } from "./helpers/falhar-rota";
import { TEMPO } from "./helpers/tempos";

// SEG-77: somente leitura de emergência, plano vencido e endereço bloqueado. As recusas do servidor são simuladas na rota (a trava de
// verdade é geral e derrubaria os outros specs; ela é testada no Go). O que está no aparelho não se perde, não vai para «Para conferir»
// e sobe sozinho quando a recusa acaba.

const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-strip .btn, .cp-rasc-env, .cp-rasc-corpo" };
const MSG = "O envio está suspenso no momento.";
const TODAS = "**/v1/**";

/** Recusa como o servidor: no bloqueio de endereço, toda chamada; nas demais, só as gravações (a sessão continua renovando). */
const recusar = (ctx: BrowserContext, status: number, codigo: string) =>
  ctx.route(TODAS, (r) => {
    const passa = codigo !== "endereco-bloqueado" && (r.request().method() === "GET" || r.request().url().includes("/v1/auth/"));
    return passa ? r.continue() : r.fulfill(respostaProblema(status, "Recusado", { type: `/problemas/${codigo}`, detail: "Recusa simulada." }));
  });

test.describe.serial("Modo vendedor: envio suspenso pelo sistema (SEG-77)", () => {
  let ctx: BrowserContext;
  let page: Page;
  let toque = false;
  let projeto = "";
  let info: TestInfo;
  let H: Record<string, string> = {};
  let emails: ReturnType<typeof emailsUnicos>;
  const produto = `Arroz SEG77 ${run}`;
  const cA = `Cliente A SEG77 ${run}`;
  const cB = `Cliente B SEG77 ${run}`;
  const cC = `Cliente C SEG77 ${run}`;
  const ids: Record<string, string> = {};
  const s = expect.configure({ soft: true });

  /** Fora da página: as rotas simuladas não alcançam esta conferência. */
  const orcamentoDe = async (clienteId: string) => {
    const r = await page.request.get(`/v1/orcamentos?cliente_id=${clienteId}&per_page=10`, { headers: H });
    expect(r.ok(), await r.text()).toBeTruthy();
    const itens = ((await r.json()) as { items: { id: string }[] }).items;
    if (!itens.length) return null;
    const d = await page.request.get(`/v1/orcamentos/${itens[0]!.id}`, { headers: H });
    return { total: itens.length, assinatura: ((await d.json()) as { assinatura: { estado: string; tem_imagem: boolean } }).assinatura };
  };

  const prontoNoAparelho = async (cliente: string) => {
    await montarPedido(page, cliente, produto);
    await salvarDaRevisao(page);
    // o app leva à lista depois de limpar o pedido em andamento; recarregar antes disso traria o item de volta
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
    await expect(cartaoRascunho(page, cliente)).toHaveCount(1);
  };

  test.beforeAll(async ({ browser }, testInfo) => {
    info = testInfo;
    toque = perfil(testInfo).toque;
    projeto = testInfo.project.name;
    emails = emailsUnicos("susp", testInfo);
    // sem service worker: as rotas simuladas precisam ver toda chamada da API
    ctx = await contextoDoPerfil(browser, testInfo, { serviceWorkers: "block" });
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Suspensao ${run} ${projeto}`, emails("admin"), { nome: "Admin Suspensao" });

    const { cabecalho, post } = await apiLogada(page.request, emails("admin"));
    H = cabecalho;
    const lojaId = (await (await page.request.get("/v1/lojas", { headers: H })).json())[0].id;
    const tabelas = (await (await page.request.get("/v1/tabelas-preco", { headers: H })).json()) as { id: string; padrao: boolean }[];
    await post("/produtos", { nome: produto, custo: "6,00", precos: [{ tabela_id: tabelas.find((t) => t.padrao)!.id, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "500" }] });
    for (const [i, nome] of [cA, cB, cC].entries()) ids[nome] = (await post("/clientes", { tipo_pessoa: "PF", nome, documento: ["52998224725", "12345678909", "11144477735"][i] })).id;
    const grupos = (await (await page.request.get("/v1/grupos-acesso", { headers: H })).json()) as { id: string; nome: string }[];
    await post("/funcionarios", { nome: "Paulo Suspensao", email: emails("vend"), lojas: [lojaId], acesso: { permitir: true, grupo_id: grupos.find((g) => g.nome === "Vendedor")!.id, senha: SENHA } });
    await ctx.clearCookies();
    await entrar(page, emails("vend"), { aguardarSaida: true });
  });

  test.afterAll(async () => {
    await ctx?.close();
  });

  test("somente leitura no meio do envio: a assinatura fica no aparelho e sobe sozinha depois", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    await montarPedido(page, cA, produto);
    await assinarDaRevisao(page);
    await page.getByTestId("assinatura-permitir").or(page.getByTestId("assinatura-canvas")).first().waitFor();
    await abrirQuadroSemLocalizacao(page);
    await desenharAssinatura(page, toque);
    await page.getByTestId("assinatura-confirmar").click();
    await deixarGuardado(page);

    const rota = "**/v1/orcamentos/*/assinatura-presencial";
    const corpo = respostaProblema(409, "Conflict", { type: "/problemas/somente-leitura-emergencia", detail: "Recusa simulada." });
    await ctx.route(rota, (r) => r.fulfill(corpo));
    await cartaoRascunho(page, cA).getByTestId("campo-rascunho-enviar").click();
    await expect.poll(async () => (await orcamentoDe(ids[cA]!))?.total ?? 0, { timeout: 30_000 }).toBe(1);
    await s(page.getByTestId("campo-envio-suspenso")).toContainText(MSG);
    await ctx.unroute(rota);

    // ninguém toca em nada
    await s.poll(async () => (await orcamentoDe(ids[cA]!))!.assinatura.estado, { timeout: 60_000, message: "a assinatura sobe sozinha" }).toBe("assinado");
    await s(page.getByTestId("campo-envio-suspenso")).toHaveCount(0);
  });

  test("somente leitura: o pedido entra na fila, não vai para «Para conferir» e sobe sozinho", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    await prontoNoAparelho(cB);
    await recusar(ctx, 409, "somente-leitura-emergencia");
    await cartaoRascunho(page, cB).getByTestId("campo-rascunho-enviar").click();
    await s(cartaoRascunho(page, cB).getByTestId("campo-rascunho-estado")).toHaveText("Na fila");
    await s(page.getByTestId("campo-envio-suspenso")).toContainText(MSG);
    await capturar(page, info, "seg77", "campo-suspenso");
    if (toque) await verificaLayout(page, LAYOUT);
    await ctx.unroute(TODAS);
    await s.poll(async () => (await orcamentoDe(ids[cB]!))?.total ?? 0, { timeout: 60_000, message: "o pedido sobe sozinho" }).toBe(1);
    // a subida automática mostra o resultado na janela «Sincronização»; o vendedor a fecha antes de seguir
    await page.getByTestId("campo-sincronia-fechar").click();
    await expect(page.getByTestId("campo-sincronia")).toHaveCount(0);
  });

  test("endereço bloqueado: a sessão não acaba, o aparelho guarda tudo e o pedido sobe depois do desbloqueio", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    await page.goto("/campo");
    await expect.poll(async () => (await guardado(page, "catalogo")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
    await prontoNoAparelho(cC);
    await recusar(ctx, 403, "endereco-bloqueado");
    await cartaoRascunho(page, cC).getByTestId("campo-rascunho-enviar").click();
    await s(cartaoRascunho(page, cC).getByTestId("campo-rascunho-estado")).toHaveText("Na fila");

    // abrir de novo: a renovação da sessão também é recusada
    await page.reload();
    await s(cartaoRascunho(page, cC).getByTestId("campo-rascunho-estado")).toHaveText("Na fila", { timeout: 30_000 });
    await s(page.getByTestId("campo-envio-suspenso")).toContainText(MSG);
    await s(page.getByTestId("campo-sessao-encerrada")).toHaveCount(0);
    s((await guardado(page, "catalogo")).length, "o catálogo continua no aparelho").toBeGreaterThanOrEqual(1);
    s((await guardado(page, "clientes")).length, "a carteira continua no aparelho").toBeGreaterThanOrEqual(1);
    await ctx.unroute(TODAS);
    await s.poll(async () => (await orcamentoDe(ids[cC]!))?.total ?? 0, { timeout: 90_000, message: "o pedido sobe sozinho" }).toBe(1);
  });
});
