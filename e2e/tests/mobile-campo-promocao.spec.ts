import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { adicionarAoPedido, cartaoRascunho, folhaCliente, linhaCat, montarPedido, pagarERevisar } from "./helpers/pedido-passos";
import { emailsUnicos, cadastrarEmpresa, apiLogada } from "./helpers/empresa";

// campo-54: o preço de promoção no Modo vendedor. «De/por» no catálogo, na folha do produto, no pedido e na revisão, com o
// mesmo total que o sistema grava; sem a leitura do servidor vale o que o aparelho guardou; promoção que acabou antes do envio
// avisa o vendedor do total novo.

const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cp-add, .cp-cta, .cp-cta-pedido, .cp-acoes3 .btn, .cp-rasc-env, .cp-rasc-corpo" };

test.describe.serial("Modo vendedor: preço de promoção", () => {
  let ctx: BrowserContext;
  let page: Page;
  let toque = false;
  let H: Record<string, string> = {};
  let emails: ReturnType<typeof emailsUnicos>;
  let promocao = "";
  const arroz = `Arroz PROMO ${run}`;
  const cafe = `Café PROMO ${run}`;
  const cA = `Cliente A PROMO ${run}`;
  const cB = `Cliente B PROMO ${run}`;
  const ids: Record<string, string> = {};

  const orcamentos = async (cliente: string) =>
    ((await (await page.request.get(`/v1/orcamentos?cliente_id=${ids[cliente]}`, { headers: H })).json()) as { items: { total: string }[] }).items;

  test.beforeAll(async ({ browser }, testInfo) => {
    toque = perfil(testInfo).toque;
    emails = emailsUnicos("promo", testInfo);
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Promo ${run} ${testInfo.project.name}`, emails("admin"), { nome: "Admin Promo" });
    const { cabecalho: h, post } = await apiLogada(page.request, emails("admin"));
    H = h;
    const lojaId = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const tabelas = (await (await page.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; padrao: boolean }[];
    const tabela = tabelas.find((t) => t.padrao)!.id;
    const produto = async (nome: string, valor: string) => (await post("/produtos", { nome, precos: [{ tabela_id: tabela, valor }], lojas: [{ loja_id: lojaId, atual: "50" }] })).id as string;
    const idArroz = await produto(arroz, "10.00");
    const idCafe = await produto(cafe, "20.00");
    promocao = (await post("/promocoes", { nome: "Semana", tipo: "percentual", escopo: "item", valor: "20", prioridade: 1, alvos: [{ item_id: idArroz }] })).id as string;
    await post("/promocoes", { nome: "Leve3", tipo: "leve_n_pague_m", escopo: "item", leve_n: 3, pague_m: 2, prioridade: 2, alvos: [{ item_id: idCafe }] });
    for (const [nome, documento] of [[cA, "52998224725"], [cB, "12345678909"]]) ids[nome] = (await post("/clientes", { tipo_pessoa: "PF", nome, documento })).id as string;
  });

  test.afterAll(async () => {
    await ctx?.close();
  });

  test("catálogo e folha mostram «de/por»; a condição aparece quando pede quantidade", async () => {
    await page.goto("/campo");
    await page.getByRole("searchbox", { name: "Buscar produto" }).fill("PROMO");
    const l = linhaCat(page, arroz);
    await expect(l.getByTestId("campo-preco-de")).toContainText(/10,00/);
    await expect(l).toContainText(/R\$\s*8,00/);
    await expect(l.getByTestId("campo-promo")).toContainText("Semana · 20%");
    await expect(linhaCat(page, cafe).getByTestId("campo-promo")).toContainText("Leve3 · leve 3 pague 2");
    await expect(linhaCat(page, cafe).getByTestId("campo-preco-de")).toHaveCount(0);
    if (toque) await verificaLayout(page, LAYOUT);

    await l.getByRole("button", { name: `Abrir ${arroz}` }).click();
    const folha = page.getByRole("dialog", { name: arroz });
    await folha.getByRole("button", { name: `Mais ${arroz}` }).click();
    await expect(folha.getByTestId("campo-folha-promo")).toContainText("Promoção Semana · 20%");
    await expect(folha.getByTestId("campo-folha-adicionar")).toContainText(/R\$\s*16,00/);
    await folha.getByTestId("campo-folha-adicionar").click();
    await expect(folha).toHaveCount(0);
  });

  test("pedido e revisão com o total da promoção; o sistema grava o mesmo valor", async () => {
    await page.goto("/campo/pedido");
    await expect(page.getByTestId("campo-linha").getByTestId("campo-promo")).toContainText("Promoção Semana · 20%");
    await expect(page.getByTestId("campo-total")).toHaveText(/R\$\s*16,00/);
    await expect(page.getByTestId("campo-economia")).toContainText(/4,00/);
    await page.getByTestId("campo-cliente-card").click();
    await folhaCliente(page).getByRole("option", { name: new RegExp(cA) }).click();
    await page.getByTestId("campo-cliente-usar").click();
    await pagarERevisar(page, cA);
    await expect(page.getByTestId("campo-revisar-linha").getByTestId("campo-preco-de")).toContainText(/20,00/);
    await expect(page.getByTestId("campo-total")).toHaveText(/R\$\s*16,00/);
    await expect(page.getByTestId("campo-sem-pontos")).toContainText("o sistema aceitaria");
    if (toque) await verificaLayout(page, LAYOUT);
    await page.getByTestId("campo-enviar").click();
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
    await expect.poll(async () => (await orcamentos(cA)).map((o) => o.total)).toEqual(["16.00"]);
  });

  test("sem a leitura do servidor vale a promoção guardada no aparelho", async () => {
    await page.route("**/v1/campo/regras", (r) => r.abort());
    await adicionarAoPedido(page, arroz);
    await page.goto("/campo/pedido");
    await expect(page.getByTestId("campo-total")).toHaveText(/R\$\s*8,00/);
    await page.unroute("**/v1/campo/regras");
    await page.getByRole("button", { name: "Descartar pedido" }).click();
    await page.getByRole("button", { name: "Descartar", exact: true }).click();
    await expect(page.getByTestId("campo-linha")).toHaveCount(0);
  });

  test("a promoção acabou antes do envio: o vendedor é avisado do total novo antes de o pedido subir", async () => {
    await montarPedido(page, cB, arroz);
    await page.getByTestId("campo-salvar").click();
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
    const cartao = cartaoRascunho(page, cB);
    await expect(cartao).toContainText(/R\$\s*8,00/);
    // cópia ao cliente antes de subir, sem sinal: rascunho não confirmado, com o preço «de/por»
    await ctx.setOffline(true);
    await cartao.getByRole("button", { name: new RegExp(cB) }).click();
    await page.getByTestId("campo-folha-copia").click();
    const copia = page.getByRole("dialog", { name: "Imprimir e compartilhar" });
    await expect(copia.getByRole("textbox", { name: "Texto para compartilhar" })).toHaveValue(/Rascunho de pedido, ainda não confirmado[\s\S]*\(de R\$\s*10,00\)[\s\S]*Total: R\$\s*8,00/);
    if (toque) await verificaLayout(page, LAYOUT);
    await copia.getByRole("button", { name: "Fechar", exact: true }).click();
    await page.getByRole("dialog", { name: cB }).getByRole("button", { name: "Fechar", exact: true }).click();
    await ctx.setOffline(false);
    const r = await page.request.delete(`/v1/promocoes/${promocao}`, { headers: H });
    expect(r.ok(), await r.text()).toBeTruthy();
    await cartao.getByTestId("campo-rascunho-enviar").click();
    await expect(cartao).toHaveAttribute("data-estado", "precisa_revisao");
    await expect(cartao).toContainText(/A promoção mudou: o total passou de R\$\s*8,00 para R\$\s*10,00/);
    await expect(cartao).toContainText(/R\$\s*10,00/);
    expect(await orcamentos(cB)).toEqual([]);
    // já avisado, o envio seguinte sobe com o total novo
    await cartao.getByRole("button", { name: new RegExp(cB) }).click();
    await page.getByTestId("campo-folha-enviar").click();
    await expect.poll(async () => (await orcamentos(cB)).map((o) => o.total)).toEqual(["10.00"]);
  });
});
