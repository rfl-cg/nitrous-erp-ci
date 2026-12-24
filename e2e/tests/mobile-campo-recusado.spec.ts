import { expect, request as playwrightRequest, test, type APIRequestContext, type BrowserContext, type Page } from "@playwright/test";
import { passoDoAssistente } from "./helpers/campos";
import { respostaProblema } from "./helpers/falhar-rota";
import { aplicarTema, TEMAS, verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { adicionarAoPedido, cartaoRascunho, clienteNovo, guardado, pagarERevisar } from "./helpers/pedido-passos";
import { emailsUnicos, cadastrarEmpresa, apiLogada, SENHA, entrar } from "./helpers/empresa";
import { hoje } from "./datas";

// Fila sem sinal sem beco sem saída: o que o sistema recusa (cliente novo por um motivo que não é duplicado, check-in por um motivo
// que não é a versão do app) tem «Corrigir»/«Tentar de novo» e «Descartar», como o pedido recusado. Descartar o cadastro diz o que
// acontece com os pedidos que esperam por ele, e nenhum pedido some: vai para «Para conferir», sem cliente.
// A recusa é respondida aqui (o sinal volta e o servidor «recusa»). Precisa do BUILD de produção (service worker): E2E_PWA_URL.

const PWA = process.env.E2E_PWA_URL;
const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cp-strip, .cp-sync-ac .btn, .cp-sync-bt, .cp-sync-recusado .btn, .sheet .btn" };
const BASE = { latitude: -12.9714, longitude: -38.5014, accuracy: 12 };
const CLIENTES = /\/v1\/campo\/clientes$/;
const VISITAS = /\/v1\/campo\/visitas$/;
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");

test.describe.serial("Modo vendedor: envio recusado tem saída", () => {
  test.skip(!PWA, "defina E2E_PWA_URL (build de produção servido por vite preview)");
  let ctx: BrowserContext;
  let page: Page;
  let api: APIRequestContext;
  let sessao: Awaited<ReturnType<typeof apiLogada>>;
  let toque = false;
  const produto = `Café Recusado ${run}`;
  const parada = `Mercearia da Rota ${run}`;
  const cNovo = `Empório Recusado ${run}`;
  const corrigido = `Empório Corrigido ${run}`;
  const cFora = `Quitanda Descartada ${run}`;

  const clientesChamados = async (nome: string) => ((await sessao.get(`/clientes?q=${encodeURIComponent(nome)}&per_page=50`)) as { items: { id: string; nome: string }[] }).items;
  const orcamentosDe = async (clienteId: string) => ((await sessao.get(`/orcamentos?cliente_id=${clienteId}&per_page=50`)) as { items: unknown[] }).items;
  const recusar = (rota: RegExp, detalhe: string) => ctx.route(rota, (r) => (r.request().method() === "POST" ? r.fulfill(respostaProblema(422, "Recusado", { detail: detalhe })) : r.fallback()));
  const nosDoisTemas = async () => {
    if (!toque) return;
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await verificaLayout(page, LAYOUT);
    }
    await aplicarTema(page, "light");
  };
  const linhas = () => page.getByTestId("campo-sincronia").getByTestId("campo-sincronia-na-fila");
  /** Um pedido para um cliente cadastrado sem sinal, posto na fila. */
  const pedidoDeClienteNovo = async (nome: string, cpf: string) => {
    await adicionarAoPedido(page, produto);
    await clienteNovo(page, nome, cpf);
    await pagarERevisar(page, nome);
    await page.getByTestId("campo-enviar").click();
    await expect(cartaoRascunho(page, nome).getByTestId("campo-rascunho-estado")).toHaveText("Na fila");
  };

  test.beforeAll(async ({ browser }, info) => {
    toque = perfil(info).toque;
    const emails = emailsUnicos("recusa", info);
    ctx = await contextoDoPerfil(browser, info, { baseURL: PWA, geolocation: BASE, permissions: ["geolocation"] });
    await ctx.route("**/tile.openstreetmap.org/**", (r) => r.fulfill({ status: 200, contentType: "image/png", body: PNG }));
    page = await ctx.newPage();
    api = await playwrightRequest.newContext({ baseURL: PWA });
    await cadastrarEmpresa(page, `Recusa ${run} ${info.project.name}`, emails("admin"), { nome: "Admin Recusa" });
    sessao = await apiLogada(api, emails("admin"), { verificarGet: true });
    const lojaId = (await sessao.get("/lojas"))[0].id as string;
    const tabela = ((await sessao.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    await sessao.post("/produtos", { nome: produto, custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "500" }] });
    const grupo = await sessao.post("/grupos-acesso", { nome: "Vendedor da rua", permissoes: ["rotas.visitar", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "cadastros.clientes.ver", "cadastros.clientes.criar"] });
    const vendedorId = (await sessao.post("/funcionarios", { nome: "Rui Recusa", email: emails("vend"), lojas: [lojaId], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } })).id as string;
    const clienteId = (await sessao.post("/clientes", { tipo_pessoa: "PF", nome: parada, vendedor_id: vendedorId, enderecos: [{ principal: true, logradouro: "Rua da Recusa", numero: "10", bairro: "Centro", cidade: "Salvador", uf: "BA" }] })).id as string;
    const ancora = await api.put(`/v1/rotas-visita/ancoras/${clienteId}`, { headers: sessao.cabecalho, data: { lat: BASE.latitude, lng: BASE.longitude } });
    expect(ancora.ok(), await ancora.text()).toBeTruthy();
    // data-real: a rota de hoje vem do servidor; o spec usa o mesmo dia no preparo e na asserção
    await sessao.post("/rotas-visita", { vendedor_id: vendedorId, data: hoje(), nome: "Centro", paradas: [{ cliente_id: clienteId }] });
    await ctx.clearCookies();
    await entrar(page, emails("vend"), { aguardarSaida: true });
  });

  test.afterAll(async () => {
    await ctx?.close();
    await api?.dispose();
  });

  test("cliente novo e check-in recusados: cada um tem «Tentar de novo» e «Descartar»; o cadastro também «Corrigir»", async () => {
    await page.goto("/campo");
    await expect.poll(async () => (await guardado(page, "catalogo")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
    await expect.poll(async () => (await guardado(page, "clientes")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
    await expect.poll(async () => (await guardado(page, "formas_pagamento")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(1);
    await page.goto("/campo/rota");
    await expect(page.getByTestId("campo-parada")).toHaveCount(1);
    await recusar(CLIENTES, "Cadastro recusado no teste");
    await recusar(VISITAS, "Check-in recusado no teste");
    await ctx.setOffline(true);

    await pedidoDeClienteNovo(cNovo, "11144477735");
    await page.goto("/campo/rota");
    await page.getByTestId("campo-parada").getByTestId("campo-parada-checkin").click();
    await expect(page.getByTestId("campo-checkin-gps")).toHaveAttribute("data-estado", "dentro");
    await page.getByTestId("campo-checkin-sem-pedido").click();
    await page.getByRole("button", { name: "Estoque cheio" }).click();
    await page.getByTestId("campo-checkin-registrar").click();
    await expect(page.getByTestId("campo-parada")).toContainText("na fila para enviar");

    const recusas = Promise.all([CLIENTES, VISITAS].map((r) => page.waitForResponse((x) => r.test(x.url()) && x.status() === 422, { timeout: 60_000 })));
    await ctx.setOffline(false);
    await recusas;
    // a folha abre sozinha quando há algo para decidir
    const folha = page.getByTestId("campo-sincronia");
    await expect(folha).toBeVisible({ timeout: 30_000 });
    const cadastro = linhas().filter({ hasText: "cliente novo" });
    await expect(cadastro).toContainText("Cadastro recusado no teste");
    await expect(cadastro).not.toContainText("Já existe");
    for (const nome of ["Corrigir", "Tentar de novo", "Descartar"]) await expect(cadastro.getByRole("button", { name: nome })).toBeVisible();
    const checkin = linhas().filter({ hasText: "check-in" });
    await expect(checkin).toContainText("Check-in recusado no teste");
    for (const nome of ["Tentar de novo", "Descartar"]) await expect(checkin.getByRole("button", { name: nome })).toBeVisible();
    await nosDoisTemas();

    // descartar o check-in: diz que a visita não fica registrada
    await checkin.getByRole("button", { name: "Descartar" }).click();
    const pergunta = page.getByRole("dialog", { name: "Descartar o check-in?" });
    await expect(pergunta).toContainText("a visita não fica registrada");
    await pergunta.getByRole("button", { name: "Descartar" }).click();
    await expect(checkin).toHaveCount(0);
    await expect(cadastro).toHaveCount(1);
  });

  test("«Corrigir» abre o cadastro preenchido; ao salvar, o cadastro e o pedido que esperava por ele sobem", async () => {
    await page.goto("/campo/rascunhos");
    await ctx.unroute(CLIENTES);
    await ctx.unroute(VISITAS);
    const folha = page.getByTestId("campo-sincronia");
    await expect(folha).toBeVisible({ timeout: 30_000 }); // a decisão pendente reabre a folha
    await folha.getByTestId("campo-sincronia-fechar").click();
    const faixa = page.getByTestId("campo-faixa-recusado");
    await expect(faixa).toContainText("1 cliente novo foi recusado pelo sistema");
    await nosDoisTemas();
    await faixa.click();
    await linhas().filter({ hasText: "cliente novo" }).getByTestId("campo-sincronia-corrigir").click();
    const passos = page.locator(".asst");
    await expect(passos).toBeVisible();
    await expect(page.getByTestId("etapa-documento")).toHaveValue(/111\.?444\.?777-?35/);
    await expect(passoDoAssistente(page)).toHaveText(/^Etapa 1 de /);
    await page.getByTestId("assistente-proximo").click();
    await expect(page.getByTestId("nome")).toHaveValue(cNovo);
    await page.getByTestId("nome").fill(corrigido);
    for (let i = 0; i < 7 && !(await page.getByTestId("revisao").isVisible()); i++) await page.getByTestId("assistente-proximo").click();
    await expect(page.getByTestId("revisao")).toContainText(corrigido);
    await nosDoisTemas();
    await page.getByTestId("salvar").click();
    await expect(passos).toHaveCount(0);
    await expect.poll(async () => (await clientesChamados(corrigido)).length, { timeout: 30_000 }).toBe(1);
    const id = (await clientesChamados(corrigido))[0]!.id;
    await expect.poll(async () => (await orcamentosDe(id)).length, { timeout: 30_000 }).toBe(1);
    expect(await clientesChamados(cNovo)).toHaveLength(0);
    // fecha o resultado da sincronização: fechado, ele não volta a abrir por cima das telas seguintes
    await expect(folha.getByTestId("campo-sincronia-enviado")).toHaveCount(1, { timeout: 30_000 });
    await folha.getByTestId("campo-sincronia-fechar").click();
    await expect(folha).toHaveCount(0);
  });

  test("descartar o cadastro diz o que acontece com o pedido, e o pedido não some: vai para «Para conferir», sem cliente", async () => {
    await page.goto("/campo");
    await recusar(CLIENTES, "Cadastro recusado no teste");
    await ctx.setOffline(true);
    await pedidoDeClienteNovo(cFora, "52998224725");
    const recusa = page.waitForResponse((r) => CLIENTES.test(r.url()) && r.status() === 422, { timeout: 60_000 });
    await ctx.setOffline(false);
    await recusa;
    const folha = page.getByTestId("campo-sincronia");
    await expect(folha).toBeVisible({ timeout: 30_000 });
    const cadastro = linhas().filter({ hasText: "cliente novo" });
    await cadastro.getByRole("button", { name: "Descartar" }).click();
    const pergunta = page.getByRole("dialog", { name: "Descartar o cadastro?" });
    await expect(pergunta).toContainText("O pedido guardado para este cliente NÃO é apagado");
    await expect(pergunta).toContainText("Para conferir");
    await nosDoisTemas();
    await pergunta.getByRole("button", { name: "Descartar" }).click();
    await expect(cadastro).toHaveCount(0);
    await expect(folha.getByTestId("campo-sincronia-revisao").filter({ hasText: "foi descartado" })).toBeVisible();
    await folha.getByTestId("campo-sincronia-fechar").click();

    await page.goto("/campo/rascunhos");
    const rascunho = page.getByTestId("campo-rascunho");
    await expect(rascunho).toHaveCount(1);
    await expect(rascunho.getByTestId("campo-rascunho-estado")).toHaveText("Para conferir");
    await rascunho.getByRole("button", { name: /Abrir rascunho/ }).click();
    await expect(page.getByTestId("campo-rascunho-erros")).toContainText("Escolha o cliente deste pedido");
    await expect(page.getByTestId("campo-folha-enviar")).toHaveCount(0); // sem cliente não há o que enviar
    await nosDoisTemas();
    expect(await clientesChamados(cFora)).toHaveLength(0);
  });
});
