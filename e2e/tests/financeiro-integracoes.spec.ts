import { hoje } from "./datas";
import { expect, test, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { formaDePagamento } from "./helpers/financeiro-api";
import { abrirPaginaVigiada } from "./helpers/erros-pagina";

// Etapa 4 (F-04) — integrações do Financeiro: venda gera contas a receber,
// "Ver no financeiro" abre a lista filtrada pela origem e o cliente tem situação e limite de crédito reais.

const run = Date.now().toString(36);
const EMAIL = `fin.integra.${run}@nitrous.test`;

test.describe.serial("Financeiro: integrações", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let loja = "";
  let arroz = "";
  let cliente = "";
  let boleto = "";
  let concretizada = "";
  let venda1 = "";
  let erros: string[];
  const vender = (valor: string, vencimento: string, situacao = concretizada) => ({
    cliente_id: cliente,
    data: hoje(),
    situacao_id: situacao,
    itens: [{ item_id: arroz, quantidade: "1", valor_unit: valor }],
    parcelas: [{ vencimento, valor, forma_id: boleto }],
  });
  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => page.close());

  test("prepara a empresa, o cliente e o produto", async () => {
    await cadastrarEmpresa(page, `Mercado Integra ${run}`, EMAIL, { nome: "Admin Integra" });
    api = await apiLogada(page.request, EMAIL);
    loja = (await api.chamar("GET", "/lojas"))[0].id;
    arroz = (await api.chamar("POST", "/produtos", { nome: "Arroz 5 kg", custo: "10,00", lojas: [{ loja_id: loja, atual: "50" }] })).id;
    cliente = (await api.chamar("POST", "/clientes", { nome: "Mercado Serra", tipo_pessoa: "PF" })).id;
    boleto = await formaDePagamento(api, "boleto", "/formas-pagamento");
    concretizada = (await api.chamar("GET", "/situacoes-pedido")).find((s: { nome: string; etapa: string }) => s.nome === "Concretizada" && s.etapa !== "orcamento").id;
  });

  test("venda concretizada gera contas a receber e abre pelo Ver no financeiro", async () => {
    const v = await api.chamar("POST", "/vendas", {
      ...vender("30,00", "2099-01-10"),
      condicao: "parcelado",
      parcelas: [
        { vencimento: "2099-01-10", valor: "15,00", forma_id: boleto },
        { vencimento: "2099-02-10", valor: "15,00", forma_id: boleto },
      ],
    });
    venda1 = v.id;
    await page.goto(`/vendas/${venda1}`);
    await page.getByTestId("acoes-pedido").click();
    await page.getByTestId("ver-no-financeiro").click();
    await expect(page).toHaveURL(/\/financeiro\/contas-a-receber\?origem=venda&origem_id=/);
    await expect(page.getByTestId("filtro-origem")).toContainText("da venda");
    await expect(page.getByTestId("linha-lancamento")).toHaveCount(2);
    await expect(page.getByTestId("linha-lancamento").first()).toContainText("Em aberto");
    // limpar o filtro volta ao mês atual (as contas de 2099 saem da lista)
    await page.getByTestId("filtro-origem").click();
    await expect(page.getByTestId("filtro-origem")).toHaveCount(0);
    await expect(page.getByTestId("linha-lancamento")).toHaveCount(0);
  });

  test("devolver venda a prazo abate a conta a receber", async () => {
    const v = await api.chamar("POST", "/vendas", { ...vender("40,00", "2099-01-10"), itens: [{ item_id: arroz, quantidade: "2", valor_unit: "20,00" }] });
    const d = await api.chamar("POST", "/devolucoes", { pedido_id: v.id, tipo: "devolucao", destino: "vale", itens: [{ ordem: 1, quantidade: "1" }] });
    expect(d.abatido).toBe("20.00");
    expect(d.vale_id).toBeNull();
    await page.goto(`/financeiro/contas-a-receber?origem=venda&origem_id=${v.id}`);
    await expect(page.getByTestId("linha-lancamento")).toHaveCount(1);
    await expect(page.getByTestId("linha-lancamento")).toContainText("20,00");
    await api.chamar("POST", "/devolucoes", { pedido_id: v.id, tipo: "devolucao", destino: "vale", itens: [{ ordem: 1, quantidade: "1" }] });
  });

  test("a conta recebida bloqueia mudar a situação da venda", async () => {
    const contas = (await api.chamar("GET", `/financeiro/contas-a-receber?origem=venda&origem_id=${venda1}`)).items;
    await api.chamar("POST", `/financeiro/contas-a-receber/${contas[0].id}/baixas`, {});
    const sits = await api.chamar("GET", "/situacoes-pedido");
    const outra = sits.find((s: { nome: string; etapa: string }) => s.nome === "Cancelada" && s.etapa !== "orcamento").id;
    const r = await page.request.fetch(`/v1/vendas/${venda1}/situacao`, { method: "PUT", headers: api.cabecalho, data: { situacao_id: outra } });
    expect(r.status()).toBe(409);
    expect(await r.text()).toContain("já baixado no financeiro");
    await api.chamar("POST", `/financeiro/contas-a-receber/${contas[0].id}/cancelar-confirmacao`, {});
  });

  test("cliente: situação financeira, limite de crédito e barra da ficha", async () => {
    await page.goto(`/cadastros/clientes/${cliente}`);
    await expect(page.getByTestId("em-aberto")).toHaveText(/30,00/);
    await expect(page.locator(".status").first()).toContainText("A vencer");
    // atrasa uma venda e limita o crédito: 30 + 20 em uso, limite de 60 sem exceder
    await api.chamar("POST", "/vendas", vender("20,00", "2020-01-10"));
    const c = await api.chamar("GET", `/clientes/${cliente}`);
    for (const k of ["id", "codigo", "papel", "criado_em", "criado_por", "atualizado_em", "documento_formatado", "situacao", "limite_em_uso", "em_aberto", "comprado_12_meses", "limite_comprometido"]) delete c[k];
    await api.chamar("PUT", `/clientes/${cliente}`, { ...c, limite_credito: "60.00", permite_exceder_limite: false });
    await page.reload();
    await expect(page.locator(".status").first()).toContainText("Atrasado");
    await expect(page.getByTestId("em-aberto")).toHaveText(/50,00/);
    await expect(page.getByTestId("barra-limite")).toBeVisible();
    await expect(page.getByText(/Em uso R\$\s*50,00 de R\$\s*60,00/)).toBeVisible();
    // passar do limite barra a venda, com a mensagem do limite
    const barrada = await api.chamar("POST", "/vendas", vender("15,00", "2099-03-10"), { status: 409 });
    expect(barrada.detail).toContain("passa do limite de crédito");
    // com a permissão de exceder, a venda passa e a resposta traz o aviso
    await api.chamar("PUT", `/clientes/${cliente}`, { ...c, limite_credito: "60.00", permite_exceder_limite: true });
    const aviso = await api.chamar("POST", "/vendas", vender("15,00", "2099-03-10"), { status: 201 });
    expect(aviso.aviso_limite).toContain("passa do limite de crédito");
  });

  test("compra confirmada leva ao Ver no financeiro das contas a pagar", async () => {
    const forn = (await api.chamar("POST", "/fornecedores", { nome: "Espumil", tipo_pessoa: "PF" })).id;
    const sits = await api.chamar("GET", "/situacoes-compra");
    const lanca = sits.find((s: { lancamento: string }) => s.lancamento === "estoque_financeiro");
    const compra = await api.chamar("POST", "/compras-produtos", {
      fornecedor_id: forn,
      data_emissao: hoje(),
      situacao_id: lanca.id,
      itens: [{ item_id: arroz, quantidade: "10", custo_unit: "5,00" }],
      forma_pagamento: "avista",
      parcelas: [{ vencimento: "2099-05-05", valor: "50", forma: "pix" }],
    });
    await page.goto("/estoque/compras-produtos");
    await page.getByText(new RegExp(`Espumil`)).first().click();
    await page.getByTestId("ver-no-financeiro").click();
    await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\?origem=compra&origem_id=/);
    await expect(page.getByTestId("filtro-origem")).toContainText("da compra");
    await expect(page.getByTestId("linha-lancamento")).toHaveCount(1);
    expect(compra.id).toBeTruthy();
  });

  test("sem erros de JavaScript", async () => {
    expect(erros).toEqual([]);
  });
});
