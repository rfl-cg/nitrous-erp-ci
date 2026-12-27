import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { adicionarAoPedido, cartaoRascunho, folhaCliente, linhaCat, montarPedido, pagarERevisar } from "./helpers/pedido-passos";
import { emailsUnicos, cadastrarEmpresa, apiLogada } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { abrirQuadroSemLocalizacao, deixarGuardado, desenharAssinatura } from "./helpers/assinatura-quadro";

// campo-54: o preço de promoção no Modo vendedor. «De/por» no catálogo, na folha do produto, no pedido e na revisão, com o
// mesmo total que o sistema grava; sem a leitura do servidor vale o que o aparelho guardou; promoção que acabou antes do envio
// avisa o vendedor do total novo.

const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-add, .cp-cta, .cp-cta-pedido, .cp-acoes3 .btn, .cp-rasc-env, .cp-rasc-corpo" };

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
  const cC = `Cliente C PROMO ${run}`;
  const cD = `Cliente D PROMO ${run}`;
  const extras = [1, 2, 3, 4, 5, 6].map((n) => `Extra ${n} PROMO ${run}`);
  const ids: Record<string, string> = {};
  let loja = "";
  let tabelaPadrao = "";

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
    for (const nome of extras) await produto(nome, "5.00");
    [loja, tabelaPadrao, ids[cafe]] = [lojaId, tabela, idCafe];
    promocao = (await post("/promocoes", { nome: "Semana", tipo: "percentual", escopo: "item", valor: "20", prioridade: 1, alvos: [{ item_id: idArroz }] })).id as string;
    await post("/promocoes", { nome: "Leve3", tipo: "leve_n_pague_m", escopo: "item", leve_n: 3, pague_m: 2, prioridade: 2, alvos: [{ item_id: idCafe }] });
    for (const [nome, documento] of [[cA, "52998224725"], [cB, "12345678909"], [cC, "11144477735"], [cD, "39053344705"]]) ids[nome] = (await post("/clientes", { tipo_pessoa: "PF", nome, documento })).id as string;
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
    // o «de» é o preço da tabela × quantidade, não o da promoção de novo descontado
    await expect(folha.getByTestId("campo-preco-de")).toContainText(/R\$\s*20,00/);
    await expect(folha.getByTestId("campo-folha-adicionar")).toContainText(/R\$\s*16,00/);
    await folha.getByTestId("campo-folha-adicionar").click();
    await expect(folha).toHaveCount(0);

    await linhaCat(page, cafe).getByRole("button", { name: `Abrir ${cafe}` }).click();
    const folhaCafe = page.getByRole("dialog", { name: cafe });
    const maisCafe = folhaCafe.getByRole("button", { name: `Mais ${cafe}` });
    await maisCafe.click();
    await maisCafe.click();
    await expect(folhaCafe.getByTestId("campo-preco-de")).toContainText(/R\$\s*60,00/);
    await expect(folhaCafe.getByTestId("campo-folha-adicionar")).toContainText(/R\$\s*40,00/);
    await folhaCafe.getByRole("button", { name: "Fechar", exact: true }).click();
    await expect(folhaCafe).toHaveCount(0);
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

  test("Conta da venda abre com o preço da promoção; «Usar» sem mexer não é ajuste à mão", async () => {
    await page.goto("/campo");
    await page.getByRole("searchbox", { name: "Buscar produto" }).fill(arroz);
    await linhaCat(page, arroz).getByRole("button", { name: `Abrir ${arroz}` }).click();
    const folha = page.getByRole("dialog", { name: arroz });
    const conta = page.getByRole("dialog", { name: "Conta da venda" });
    await folha.getByTestId("campo-conta-abrir").click();
    await expect(conta.getByTestId("campo-conta-promo")).toContainText(/10,00[\s\S]*8,00/);
    await expect(conta.getByTestId("campo-conta-vender")).toHaveValue("8,00");
    await expect(conta.getByTestId("campo-conta-acima-promo")).toHaveCount(0);
    await conta.getByTestId("campo-conta-usar-preco").click();
    await expect(conta).toHaveCount(0);
    await expect(folha.getByTestId("campo-preco-negociado")).toHaveCount(0);
    await expect(folha.getByTestId("campo-folha-promo")).toContainText("Promoção Semana · 20%");
    // acima do preço da promoção: avisa antes de usar
    await folha.getByTestId("campo-conta-abrir").click();
    await conta.getByTestId("campo-conta-vender").fill("9,00");
    await expect(conta.getByTestId("campo-conta-acima-promo")).toContainText(/sem a promoção/);
    if (toque) await verificaLayout(page, LAYOUT);
    await conta.getByTestId("campo-conta-usar-preco").click();
    await expect(folha.getByTestId("campo-preco-negociado")).toContainText(/9,00/);
    await expect(folha.getByTestId("campo-folha-promo")).toHaveCount(0);
    await folha.getByRole("button", { name: "Fechar", exact: true }).click();
  });

  test("revisão com vários itens: o rodapé não cobre o último, com e sem promoção", async () => {
    const ultimoLivre = async () => {
      // sem sinal o rodapé é o mais alto (ganha o aviso da fila)
      await ctx.setOffline(true);
      await expect(page.getByTestId("campo-enviar-offline")).toBeVisible();
      const ultimo = page.getByTestId("campo-revisar-linha").last();
      await ultimo.evaluate((el) => {
        for (let p = el.parentElement; p; p = p.parentElement) p.scrollTop = p.scrollHeight;
      });
      await expect.poll(async () => {
        const item = (await ultimo.boundingBox())!;
        return item.y + item.height - (await page.getByTestId("campo-rodape").boundingBox())!.y;
      }).toBeLessThanOrEqual(0);
      await ctx.setOffline(false);
    };
    for (const nome of extras) await adicionarAoPedido(page, nome);
    await page.goto("/campo/pedido");
    await page.getByTestId("campo-cliente-card").click();
    await folhaCliente(page).getByRole("option", { name: new RegExp(cA) }).click();
    await page.getByTestId("campo-cliente-usar").click();
    await pagarERevisar(page, cA);
    await expect(page.getByTestId("campo-economia")).toHaveCount(0);
    await ultimoLivre();
    await adicionarAoPedido(page, arroz);
    await page.goto("/campo/revisar");
    await expect(page.getByTestId("campo-economia")).toBeVisible();
    await ultimoLivre();
    await page.goto("/campo/pedido");
    await page.getByRole("button", { name: "Descartar pedido" }).click();
    await page.getByRole("button", { name: "Descartar", exact: true }).click();
    await expect(page.getByTestId("campo-linha")).toHaveCount(0);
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
    await expect(cartao).toContainText(/A promoção foi alterada: o total passou de R\$\s*8,00 para R\$\s*10,00/);
    await expect(cartao).toContainText(/R\$\s*10,00/);
    expect(await orcamentos(cB)).toEqual([]);
    // já avisado, o envio seguinte sobe com o total novo
    await cartao.getByRole("button", { name: new RegExp(cB) }).click();
    await page.getByTestId("campo-folha-enviar").click();
    await expect.poll(async () => (await orcamentos(cB)).map((o) => o.total)).toEqual(["10.00"]);
  });

  test("o preço da tabela mudou depois do rascunho: o envio não cobra outro total do que o mostrado", async () => {
    // com regra de preço na empresa, o preço antigo contaria como digitado à mão e o sistema tiraria a promoção
    const regra = await page.request.post(`/v1/tabelas-preco/${tabelaPadrao}/regras`, { headers: H, data: { escopo: "geral", qtd_minima: "100", tipo_ajuste: "valor", valor: "1,00" } });
    expect(regra.ok(), await regra.text()).toBeTruthy();
    await adicionarAoPedido(page, cafe);
    await page.goto("/campo/pedido");
    const mais = page.getByTestId("campo-linha").getByRole("button", { name: `Mais ${cafe}` });
    await mais.click();
    await mais.click();
    await expect(page.getByTestId("campo-total")).toHaveText(/R\$\s*40,00/);
    await page.getByTestId("campo-cliente-card").click();
    await folhaCliente(page).getByRole("option", { name: new RegExp(cC) }).click();
    await page.getByTestId("campo-cliente-usar").click();
    await pagarERevisar(page, cC);
    await page.getByTestId("campo-salvar").click();
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
    const r = await page.request.put(`/v1/produtos/${ids[cafe]}`, { headers: H, data: { nome: cafe, precos: [{ tabela_id: tabelaPadrao, valor: "22.00" }], lojas: [{ loja_id: loja, atual: "50" }] } });
    expect(r.ok(), await r.text()).toBeTruthy();
    const cartao = cartaoRascunho(page, cC);
    await cartao.getByTestId("campo-rascunho-enviar").click();
    await expect(cartao).toHaveAttribute("data-estado", "precisa_revisao");
    await expect(cartao).toContainText(/preço alterado de R\$\s*20,00 para R\$\s*22,00/);
    await expect(cartao).toContainText(/O sistema calcula R\$\s*60,00 para este pedido, e ele mostra R\$\s*40,00/);
    expect(await orcamentos(cC)).toEqual([]);
    // «Usar os preços novos»: o total mostrado passa a ser o de hoje (leve 3 pague 2 sobre R$ 22,00) e o envio grava o mesmo
    await cartao.getByRole("button", { name: new RegExp(cC) }).click();
    const folha = page.getByRole("dialog", { name: cC });
    await folha.getByTestId("campo-folha-precos-novos").click();
    await expect(cartao).toContainText(/R\$\s*44,00/);
    await folha.getByTestId("campo-folha-enviar").click();
    await expect.poll(async () => (await orcamentos(cC)).map((o) => o.total)).toEqual(["44.00"]);
  });

  test("sem preço novo para aplicar, com parcelas: o segundo envio confirma o total do sistema", async () => {
    await adicionarAoPedido(page, cafe);
    await page.goto("/campo/pedido");
    const mais = page.getByTestId("campo-linha").getByRole("button", { name: `Mais ${cafe}` });
    await mais.click();
    await mais.click();
    await expect(page.getByTestId("campo-total")).toHaveText(/R\$\s*44,00/);
    await page.getByTestId("campo-cliente-card").click();
    await folhaCliente(page).getByRole("option", { name: new RegExp(cD) }).click();
    await page.getByTestId("campo-cliente-usar").click();
    await pagarERevisar(page, cD);
    // o cliente assina o total que a tela mostra
    await page.getByTestId("campo-assinar").click();
    await abrirQuadroSemLocalizacao(page);
    await desenharAssinatura(page, toque);
    await page.getByTestId("assinatura-confirmar").click();
    await deixarGuardado(page);
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
    const r = await page.request.put(`/v1/produtos/${ids[cafe]}`, { headers: H, data: { nome: cafe, precos: [{ tabela_id: tabelaPadrao, valor: "24.00" }], lojas: [{ loja_id: loja, atual: "50" }] } });
    expect(r.ok(), await r.text()).toBeTruthy();
    // sem o catálogo em dia o aparelho não tem preço novo para oferecer: sobra a diferença do total. Com 500, e não a conexão
    // cortada, o aparelho continua «com sinal»
    await page.route("**/v1/campo/catalogo**", (rota) => rota.fulfill(respostaProblema(500, "Falha")));
    await page.reload();
    const cartao = cartaoRascunho(page, cD);
    await cartao.getByTestId("campo-rascunho-enviar").click();
    await expect(cartao).toHaveAttribute("data-estado", "precisa_revisao");
    await expect(cartao).toContainText(/O sistema calcula R\$\s*66,00 para este pedido, e ele mostra R\$\s*44,00/);
    expect(await orcamentos(cD)).toEqual([]);
    await cartao.getByRole("button", { name: new RegExp(cD) }).click();
    await page.getByTestId("campo-folha-enviar").click();
    await expect.poll(async () => (await orcamentos(cD)).map((o) => o.total)).toEqual(["66.00"]);
    // a assinatura de R$ 44,00 não vai para o orçamento de R$ 66,00: o cliente assina de novo
    await expect(cartao).toHaveCount(0);
    await page.getByRole("tab", { name: /No sistema/ }).click();
    await expect(page.getByTestId("campo-assinaturas-refazer")).toBeVisible();
    await expect(page.getByTestId("campo-envio-aviso")).toHaveCount(0);
    const [{ id }] = (await orcamentos(cD)) as unknown as { id: string }[];
    const orcamento = (await (await page.request.get(`/v1/orcamentos/${id}`, { headers: H })).json()) as { assinatura: { tipo: string } };
    expect(orcamento.assinatura.tipo).toBe("");
    await page.unroute("**/v1/campo/catalogo**");
  });

  test("na revisão, o total do sistema que o vendedor viu é o que o envio confirma", async () => {
    await page.goto("/campo");
    await adicionarAoPedido(page, cafe);
    await page.goto("/campo/pedido");
    const mais = page.getByTestId("campo-linha").getByRole("button", { name: `Mais ${cafe}` });
    await mais.click();
    await mais.click();
    await page.getByTestId("campo-cliente-card").click();
    await folhaCliente(page).getByRole("option", { name: new RegExp(cB) }).click();
    await page.getByTestId("campo-cliente-usar").click();
    await pagarERevisar(page, cB);
    await expect(page.getByTestId("campo-total")).toHaveText(/R\$\s*48,00/);
    const r = await page.request.put(`/v1/produtos/${ids[cafe]}`, { headers: H, data: { nome: cafe, precos: [{ tabela_id: tabelaPadrao, valor: "26.00" }], lojas: [{ loja_id: loja, atual: "50" }] } });
    expect(r.ok(), await r.text()).toBeTruthy();
    await page.route("**/v1/campo/catalogo**", (rota) => rota.fulfill(respostaProblema(500, "Falha")));
    await page.reload();
    // o primeiro toque não grava: diz o total do sistema na própria revisão
    await page.getByTestId("campo-enviar").click();
    await expect(page.getByTestId("campo-pontos")).toContainText(/O sistema calcula R\$\s*72,00 para este pedido, e ele mostra R\$\s*48,00/);
    expect((await orcamentos(cB)).map((o) => o.total)).toEqual(["10.00"]);
    await page.getByTestId("campo-enviar").click();
    await expect(page).toHaveURL(/\/campo\/rascunhos$/);
    await expect.poll(async () => (await orcamentos(cB)).map((o) => o.total).sort()).toEqual(["10.00", "72.00"]);
    await page.unroute("**/v1/campo/catalogo**");
  });
});
