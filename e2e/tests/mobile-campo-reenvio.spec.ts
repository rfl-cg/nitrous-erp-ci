import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { assinarDaRevisao, cartaoRascunho, escolherClienteCelular, folhaCliente, montarPedido, noCelular, pagarERevisar, salvarDaRevisao } from "./helpers/pedido-passos";
import { emailsUnicos, cadastrarEmpresa, apiLogada } from "./helpers/empresa";
import { perderPrimeiraResposta } from "./helpers/falhar-rota";
import { abrirQuadroSemLocalizacao, deixarGuardado, desenharAssinatura } from "./helpers/assinatura-quadro";

// campo-54: a resposta do envio que se perde. O rascunho fica no aparelho e o envio seguinte não cria outro pedido; se o vendedor
// mexeu nele, a tela avisa e não põe a assinatura de um cliente no orçamento de outro; o pedido excluído no sistema não para a fila;
// e só o catálogo falhando não deixa o app caindo e voltando.

const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-rasc-env, .cp-rasc-corpo" };

test.describe.serial("Modo vendedor: reenvio do rascunho", () => {
  let ctx: BrowserContext;
  let page: Page;
  let toque = false;
  let H: Record<string, string> = {};
  let emails: ReturnType<typeof emailsUnicos>;
  const feijao = `Feijão REENVIO ${run}`;
  const cA = `Cliente A REENVIO ${run}`;
  const cB = `Cliente B REENVIO ${run}`;
  const cC = `Cliente C REENVIO ${run}`;
  const ids: Record<string, string> = {};

  const orcamentos = async (cliente: string) =>
    ((await (await page.request.get(`/v1/orcamentos?cliente_id=${ids[cliente]}`, { headers: H })).json()) as { items: { id: string }[] }).items;

  const salvar = async (cliente: string) => {
    await montarPedido(page, cliente, feijao);
    await salvarDaRevisao(page);
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
  };
  const assinarESalvar = async () => {
    await assinarDaRevisao(page);
    await abrirQuadroSemLocalizacao(page);
    await desenharAssinatura(page, toque);
    await page.getByTestId("assinatura-confirmar").click();
    await deixarGuardado(page);
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
  };
  /** O primeiro envio chega ao sistema e a resposta se perde: o rascunho continua «Pronto» no aparelho. */
  const enviarSemResposta = async (cliente: string) => {
    const chaves = await perderPrimeiraResposta(page, "/v1/orcamentos");
    const antes = (await orcamentos(cliente)).length;
    await cartaoRascunho(page, cliente).getByTestId("campo-rascunho-enviar").click();
    await expect(page.getByText("Sem conexão com o sistema. Os pedidos permanecem salvos.").first()).toBeVisible();
    await expect(cartaoRascunho(page, cliente)).toHaveAttribute("data-estado", "pronto");
    expect((await orcamentos(cliente)).length).toBe(antes + 1);
    await page.unrouteAll({ behavior: "wait" });
    return chaves;
  };

  test.beforeAll(async ({ browser }, testInfo) => {
    toque = perfil(testInfo).toque;
    emails = emailsUnicos("reenvio", testInfo);
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Reenvio ${run} ${testInfo.project.name}`, emails("admin"), { nome: "Admin Reenvio" });
    const { cabecalho: h, post } = await apiLogada(page.request, emails("admin"));
    H = h;
    const lojaId = (await (await page.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const tabela = ((await (await page.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    await post("/produtos", { nome: feijao, precos: [{ tabela_id: tabela, valor: "9.00" }], lojas: [{ loja_id: lojaId, atual: "50" }] });
    for (const [nome, documento] of [[cA, "52998224725"], [cB, "12345678909"], [cC, "11144477735"]]) ids[nome] = (await post("/clientes", { tipo_pessoa: "PF", nome, documento })).id as string;
  });

  test.afterAll(async () => {
    await ctx?.close();
  });

  test("sem mudança no rascunho, o envio seguinte dá o pedido por enviado, sem aviso e sem outro pedido", async () => {
    await salvar(cA);
    const chaves = await enviarSemResposta(cA);
    await cartaoRascunho(page, cA).getByTestId("campo-rascunho-enviar").click();
    await expect(cartaoRascunho(page, cA)).toHaveCount(0);
    expect(await orcamentos(cA)).toHaveLength(1);
    expect(chaves).toHaveLength(1);
    await page.getByRole("tab", { name: /No sistema/ }).click();
    await expect(page.getByTestId("campo-no-sistema").first()).toBeVisible();
    await expect(page.getByTestId("campo-envio-aviso")).toHaveCount(0);
  });

  test("cliente trocado depois do envio: aviso que fica na tela e nenhuma assinatura no orçamento do outro", async () => {
    await montarPedido(page, cB, feijao);
    await assinarESalvar();
    await enviarSemResposta(cB);
    // o vendedor reaproveita a cesta para outro cliente, que assina
    await cartaoRascunho(page, cB).getByRole("button", { name: new RegExp(cB) }).click();
    await page.getByTestId("campo-folha-continuar").click();
    await expect(page).toHaveURL(/\/campo\/revisar$/);
    await page.getByRole("link", { name: "Alterar o cliente" }).click();
    if (noCelular(page)) await escolherClienteCelular(page, cC);
    else {
      await page.getByTestId("campo-cliente-card").click();
      await folhaCliente(page).getByRole("option", { name: new RegExp(cC) }).click();
      await page.getByTestId("campo-cliente-usar").click();
    }
    await pagarERevisar(page, cC);
    await assinarESalvar();
    await cartaoRascunho(page, cC).getByTestId("campo-rascunho-enviar").click();
    await expect(cartaoRascunho(page, cC)).toHaveCount(0);
    expect(await orcamentos(cC)).toEqual([]);
    const doB = await orcamentos(cB);
    expect(doB).toHaveLength(1);
    const orcamento = (await (await page.request.get(`/v1/orcamentos/${doB[0]!.id}`, { headers: H })).json()) as { assinatura: { tipo: string } };
    expect(orcamento.assinatura.tipo).toBe("");

    await page.reload();
    await page.getByRole("tab", { name: /No sistema/ }).click();
    const aviso = page.getByTestId("campo-envio-aviso");
    await expect(aviso).toContainText(/já havia sido enviado como orçamento nº \d+/);
    // assinar de novo é do cliente do orçamento, não do que está no rascunho
    await expect(page.getByTestId("campo-assinaturas-refazer")).not.toContainText(cC);
    if (toque) await verificaLayout(page, LAYOUT);
    await aviso.getByRole("button", { name: "Entendi" }).click();
    await expect(aviso).toHaveCount(0);
  });

  test("pedido excluído no sistema: a fila avisa e segue com os outros", async () => {
    await salvar(cA);
    await enviarSemResposta(cA);
    const doA = (await orcamentos(cA)).map((o) => o.id);
    const excluir = await page.request.post("/v1/orcamentos/excluir", { headers: H, data: { ids: doA } });
    expect(excluir.ok(), await excluir.text()).toBeTruthy();
    await salvar(cB);
    const antes = (await orcamentos(cB)).length;
    await ctx.setOffline(true);
    // o excluído entra primeiro na fila
    for (const cliente of [cA, cB]) {
      await cartaoRascunho(page, cliente).getByRole("button", { name: new RegExp(cliente) }).click();
      await page.getByTestId("campo-folha-fila").click();
      await expect(cartaoRascunho(page, cliente)).toHaveAttribute("data-estado", "na_fila");
    }
    await ctx.setOffline(false);
    await expect.poll(async () => (await orcamentos(cB)).length).toBe(antes + 1);
    await expect(cartaoRascunho(page, cA)).toHaveAttribute("data-estado", "precisa_revisao");
    await expect(cartaoRascunho(page, cA)).toContainText("excluído no sistema");
    expect(await orcamentos(cA)).toEqual([]);
    // a folha «Sinal de volta» abre sozinha e os resultados ficam até fechá-la: fecha para não cobrir o teste seguinte
    await page.getByTestId("campo-sincronia-fechar").click();
  });

  test("só o catálogo falhando: o app segue com sinal, sem girar, e o «Enviar» responde", async () => {
    await salvar(cC);
    let pedidos = 0;
    await page.route("**/v1/campo/catalogo**", (rota) => (pedidos++, rota.abort("internetdisconnected")));
    await page.reload();
    await expect(cartaoRascunho(page, cC)).toBeVisible();
    await expect.poll(() => pedidos).toBeGreaterThan(0);
    // a janela em que antes saíam dezenas de tentativas por segundo
    await page.waitForTimeout(4_000);
    expect(pedidos).toBeLessThan(6);
    await expect(page.getByTestId("campo-sem-sinal")).toHaveCount(0);
    await cartaoRascunho(page, cC).getByTestId("campo-rascunho-enviar").click();
    await expect.poll(async () => (await orcamentos(cC)).length).toBe(1);
    await page.unroute("**/v1/campo/catalogo**");
  });
});
