import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { cadastrarEmpresa, apiLogada } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { abrirPaginaVigiada } from "./helpers/erros-pagina";

// Etapa 4 (F-05) — DRE gerencial e fluxo de caixa de ponta a ponta. Os dados ficam em março e abril de 2020 (sem depender do relógio):
//   receber: R1 1.000 (paga), R2 500 (baixa com juros 10, multa 5, desconto 3, tarifa 2), R4 215 (aberta), R5 80 (vence em 2099)
//   pagar:   P1 300 (baixa com juros 2, desconto 5, tarifa 1,50), P2 200 (aberta), P3 100,01 (rateada, paga)
//   transferência de 50 entre contas.

const run = Date.now().toString(36);
const EMAIL = `dre.${run}@nitrous.test`;

/** Dados de preparo pela API (mesma empresa, token próprio), como em vendas.spec.ts. */
async function preparar(request: APIRequestContext) {
  const api = await apiLogada(request, EMAIL);
  const { get, post } = api;
  const conta1 = await contaBancaria(api);
  const conta2 = (await post("/financeiro/contas-bancarias", { nome: "Banco Teste PJ", saldo_inicial: "1000,00" })).id as string;
  const boleto = await formaDePagamento(api, "boleto");
  const dinheiro = await formaDePagamento(api, "dinheiro");
  const receita = await planoDeContas(api, "receita");
  const despesa = await planoDeContas(api, "despesa");
  const plano = (await get("/financeiro/plano-contas")) as { id: string; codigo: string }[];
  const p = (codigo: string) => plano.find((x) => x.codigo === codigo)!.id; // roteiro:financeiro-base:ok «1.1.4» (a conta do rateio) não é uma das três do plano padrão
  const centro = (await post("/centros-custo", { nome: "Loja principal" })).id as string;
  const base = { forma_pagamento_id: boleto, conta_bancaria_id: conta1 };
  const receber = (extra: object) => post("/financeiro/contas-a-receber", { ...base, plano_conta_id: receita, ...extra });
  const pagar = (extra: object) => post("/financeiro/contas-a-pagar", { ...base, plano_conta_id: despesa, ...extra });

  await receber({ descricao: "R1", valor: "1.000,00", competencia: "2020-03-10", vencimento: "2020-03-15", pago: true, data_pagamento: "2020-03-20" });
  const r2 = await receber({ descricao: "R2", valor: "500,00", competencia: "2020-03-25", vencimento: "2020-04-10" });
  await post(`/financeiro/contas-a-receber/${r2.id}/baixas`, { data: "2020-04-12", juros: "10,00", multa: "5,00", desconto: "3,00", tarifa: "2,00" });
  await receber({ descricao: "R4", valor: "200,00", juros: "20,00", desconto: "5,00", competencia: "2020-04-02", vencimento: "2020-04-20" });
  await receber({ descricao: "R5", valor: "80,00", competencia: "2020-04-03", vencimento: "2099-01-01" }); // a vencer: só aparece na DRE por competência
  const p1 = await pagar({ descricao: "P1", valor: "300,00", competencia: "2020-03-01", vencimento: "2020-03-05" });
  await post(`/financeiro/contas-a-pagar/${p1.id}/baixas`, { data: "2020-04-02", juros: "2,00", desconto: "5,00", tarifa: "1,50" });
  await pagar({ descricao: "P2", valor: "200,00", competencia: "2020-04-05", vencimento: "2020-04-30" });
  await pagar({
    descricao: "P3",
    valor: "100,01",
    competencia: "2020-04-20",
    vencimento: "2020-04-20",
    pago: true,
    data_pagamento: "2020-04-20",
    plano_conta_id: null,
    rateio: [
      { plano_conta_id: despesa, percentual: "50" },
      { plano_conta_id: p("1.1.4"), centro_custo_id: centro, percentual: "50" },
    ],
  });
  await post("/financeiro/transferencias", { conta_origem_id: conta2, conta_destino_id: conta1, valor: "50,00", forma_pagamento_id: dinheiro, vencimento: "2020-03-18", competencia: "2020-03-18" });
}

async function periodoDre(page: Page, de: [number, number], ate: [number, number]) {
  await page.getByLabel("Período inicial: mês").selectOption(String(de[0]));
  await page.getByLabel("Período inicial: ano").selectOption(String(de[1]));
  await page.getByLabel("Período final: mês").selectOption(String(ate[0]));
  await page.getByLabel("Período final: ano").selectOption(String(ate[1]));
  await page.getByTestId("dre-buscar").click();
}

test.describe.serial("DRE gerencial e fluxo de caixa", () => {
  let page: Page;
  let erros: string[];
  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => page.close());

  test("prepara a empresa e os lançamentos", async () => {
    await cadastrarEmpresa(page, `Mercado DRE ${run}`, EMAIL);
    await preparar(page.request);
  });

  test("o dock leva à DRE (já não é 'em breve') e ela abre vazia no período padrão", async () => {
    await page.getByRole("button", { name: "Financeiro", exact: true }).hover();
    const menu = page.getByRole("menu", { name: "Financeiro" });
    await menu.getByRole("menuitem", { name: "DRE gerencial" }).click();
    await expect(page).toHaveURL(/\/financeiro\/dre$/);
    await expect(page.getByRole("heading", { level: 1, name: "DRE gerencial" })).toBeVisible();
    const tabela = page.getByTestId("dre-tabela");
    await expect(tabela.getByRole("columnheader")).toHaveCount(5); // Categoria, três meses e Total
    await expect(page.getByTestId("dre-grupo-Lucro/prejuízo")).toContainText("0,00");
  });

  test("DRE por data de movimentação: grupos, linhas padrão, totalizadores e sinais", async () => {
    await page.getByTestId("dre-busca").click();
    await periodoDre(page, [3, 2020], [4, 2020]);
    const tabela = page.getByTestId("dre-tabela");
    await expect(tabela.getByRole("columnheader", { name: "Mar/2020" })).toBeVisible();
    await expect(tabela.getByRole("columnheader", { name: "Abr/2020" })).toBeVisible();
    await expect(page.getByTestId("dre-grupo-Receita bruta")).toContainText("1.500,00");
    await expect(page.getByTestId("dre-grupo-Receita líquida")).toContainText("1.500,00");
    await expect(page.getByTestId("dre-grupo-Lucro operacional")).toContainText("1.099,99");
    await expect(page.getByTestId("dre-grupo-Lucro/prejuízo")).toContainText("1.111,49");
    await expect(page.getByTestId("dre-grupo-Despesas operacionais")).toContainText("−400,01"); // despesa aparece negativa
    await expect(page.getByTestId("dre-grupo-Despesas financeiras")).toContainText("−8,50");

    // grupos recolhidos até abrir: o botão [+] mostra as linhas, a categoria padrão traz a etiqueta
    await expect(page.getByRole("row", { name: /Juros\/multas recebidos/ })).toHaveCount(0);
    await page.getByTestId("dre-expandir").click();
    const juros = page.getByRole("row", { name: /Juros\/multas recebidos/ });
    await expect(juros).toContainText("Padrão");
    await expect(juros).toContainText("15,00");
    await expect(page.getByRole("row", { name: /Taxas\/tarifas bancárias/ })).toContainText("−3,50");
    await page.getByRole("button", { name: "Recolher Receitas financeiras" }).click();
    await expect(juros).toHaveCount(0);
    await page.getByTestId("dre-expandir").click(); // abre tudo de novo
    await expect(juros).toContainText("15,00");
    await page.getByTestId("dre-expandir").click(); // "Recolher tudo"
    await expect(page.getByRole("row", { name: /Descontos recebidos/ })).toHaveCount(0);
  });

  test("DRE por competência, sem transferências e filtro de situação", async () => {
    await page.getByLabel("Buscar por").selectOption("competencia");
    await page.getByTestId("dre-buscar").click();
    await expect(page.getByTestId("dre-grupo-Lucro/prejuízo")).toContainText("1.206,49");
    await expect(page.getByTestId("dre-grupo-Receita bruta")).toContainText("1.795,00"); // 1.500 + 215 + 80

    await page.getByLabel("Situação").selectOption("em_atraso");
    await page.getByTestId("dre-buscar").click();
    await expect(page.getByTestId("dre-grupo-Receita bruta")).toContainText("215,00");

    await page.getByLabel("Situação").selectOption("");
    await page.getByLabel("Buscar por").selectOption("movimentacao");
    await page.getByTestId("dre-buscar").click();
    await expect(page.getByTestId("dre-grupo-Outras receitas")).toContainText("50,00");
    await page.getByLabel("Exibir transferências").uncheck();
    await page.getByTestId("dre-buscar").click();
    await expect(page.getByTestId("dre-grupo-Outras receitas")).toContainText("0,00");
    await expect(page.getByTestId("dre-grupo-Outras receitas")).not.toContainText("50,00");
    await expect(page.getByTestId("dre-grupo-Lucro/prejuízo")).toContainText("1.111,49"); // a transferência se anula
  });

  test("LX-14a: o valor da DRE abre os lançamentos que o formam, com a mesma soma", async () => {
    await page.getByTestId("dre-grupo-Receita bruta").getByRole("button", { name: "500,00", exact: true }).click(); // abril
    const dialogo = page.getByRole("dialog", { name: "Receita bruta · Abr/2020" });
    await expect(dialogo.getByTestId("linha-dre-lancamento")).toHaveCount(1);
    await expect(dialogo.getByTestId("linha-dre-lancamento")).toContainText("R2");
    await expect(dialogo.getByTestId("dre-lancamentos-soma")).toHaveText("500,00");
    await expect(dialogo.getByRole("link", { name: /R2/ })).toHaveAttribute("href", /\/contas-a-receber\/[0-9a-f-]{36}$/); // sem sair: a tela guarda o período escolhido
    await page.keyboard.press("Escape");
    await expect(dialogo).toHaveCount(0);
  });

  test("exporta a DRE e abre 'Configurar DRE'", async () => {
    await page.getByRole("button", { name: "Mais ações" }).click();
    const [download] = await Promise.all([page.waitForEvent("download"), page.getByTestId("dre-exportar").click()]);
    expect(download.suggestedFilename()).toBe("dre-gerencial-2020-03-a-2020-04.csv");
    const stream = await download.createReadStream();
    let texto = "";
    for await (const parte of stream) texto += parte.toString();
    expect(texto).toContain("Lucro/prejuízo");
    expect(texto).toContain("1111,49");

    await page.getByTestId("configurar-dre").click();
    await expect(page).toHaveURL(/\/financeiro\/auxiliares\?aba=dre/);
    await expect(page.getByRole("heading", { level: 2, name: "Categorias DRE" })).toBeVisible();
  });

  test("fluxo de caixa: cartões, saldo anterior e abas Saldo e Resumo", async () => {
    await page.getByRole("button", { name: "Financeiro", exact: true }).hover();
    await page.getByRole("menu", { name: "Financeiro" }).getByRole("menuitem", { name: "Fluxo de caixa" }).click();
    await expect(page).toHaveURL(/\/financeiro\/fluxo-de-caixa/);
    await expect(page.getByRole("heading", { level: 1, name: "Fluxo de caixa" })).toBeVisible();
    await expect(page.getByTestId("cartao-saldo-previsto")).toContainText("0,00"); // mês atual: sem lançamentos

    await page.getByTestId("periodo").click();
    await page.getByLabel("De", { exact: true }).fill("2020-03-01");
    await page.getByLabel("Até", { exact: true }).fill("2020-04-30");
    await page.getByRole("button", { name: "Aplicar" }).click();

    await expect(page.getByTestId("cartao-recebimentos")).toContainText("1.765,00");
    await expect(page.getByTestId("cartao-recebimentos")).toContainText("R$ 1.550,00 já recebidos");
    await expect(page.getByTestId("cartao-pagamentos")).toContainText("650,01");
    await expect(page.getByTestId("cartao-pagamentos")).toContainText("R$ 450,01 já pagos");
    await expect(page.getByTestId("cartao-saldo")).toContainText("1.099,99");
    await expect(page.getByTestId("cartao-saldo-previsto")).toContainText("1.114,99");
    await expect(page.getByTestId("cartao-saldo-anterior")).toContainText("clique para incluir no saldo");

    await page.getByTestId("cartao-saldo-anterior").click();
    await expect(page.getByTestId("cartao-saldo-anterior")).toContainText("1.000,00");
    await expect(page.getByTestId("cartao-saldo")).toContainText("2.099,99");
    await expect(page.getByTestId("cartao-saldo-previsto")).toContainText("2.114,99");
    await page.getByTestId("cartao-saldo-anterior").click();
    await expect(page.getByTestId("cartao-saldo")).toContainText("1.099,99");

    // aba Saldo: os dois blocos com o total na última linha
    await expect(page.getByTestId("fluxo-recebimentos").getByTestId("fluxo-linha")).toHaveCount(4);
    await expect(page.getByTestId("fluxo-pagamentos").getByTestId("fluxo-linha")).toHaveCount(4);
    await expect(page.getByTestId("fluxo-recebimentos")).toContainText("Total de recebimentos");
    await expect(page.getByTestId("fluxo-recebimentos").locator("tr.tot")).toContainText("1.765,00");
    await expect(page.getByTestId("fluxo-pagamentos").locator("tr.tot")).toContainText("−650,01");

    await page.getByTestId("fluxo-aba-resumo").click();
    const quad = page.getByTestId("fluxo-quad");
    await expect(quad).toContainText("Recebido");
    await expect(quad).toContainText("1.550,00");
    await expect(quad).toContainText("215,00"); // a receber
    await expect(quad).toContainText("450,01");
    await expect(quad).toContainText("200,00"); // a pagar
    await expect(page.getByTestId("fluxo-extrato").getByTestId("fluxo-linha")).toHaveCount(8);
  });

  test("fluxo de caixa: abas Diário, Estatísticas e Demonstrativo", async () => {
    await page.getByTestId("fluxo-aba-diario").click();
    await expect(page.getByTestId("fluxo-grafico-diario")).toBeVisible();
    await expect(page.getByTestId("fluxo-dia")).toHaveCount(6);
    const dia = page.getByTestId("fluxo-dia").filter({ hasText: "05/03/2020" });
    await expect(dia).toContainText("Saldo no fim do dia");
    await expect(dia).toContainText("−300,00"); // P1 vence nesse dia e o saldo parte de zero

    await page.getByTestId("fluxo-aba-estatisticas").click();
    await expect(page.getByTestId("fluxo-grafico-mensal")).toBeVisible();
    await expect(page.getByTestId("saldo-periodo")).toContainText("1.114,99");
    await expect(page.getByTestId("media-mensal")).toContainText("557,50");
    await expect(page.getByTestId("resultado-periodo")).toContainText("1.114,99");
    const contas = page.getByTestId("fluxo-contas");
    await expect(contas).toContainText("Banco Teste PJ");
    await expect(contas).toContainText("−50,00");

    await page.getByTestId("fluxo-aba-demonstrativo").click();
    const dem = page.getByTestId("fluxo-demonstrativo");
    await expect(dem.getByRole("row", { name: /^2\.1\.1 .*1\.715,00/ })).toBeVisible();
    await expect(dem.getByRole("row", { name: /^1\.1 Despesas administrativas e comerciais −600,01/ })).toBeVisible();
    await expect(page.getByTestId("demonstrativo-total")).toContainText("1.114,99");
    await expect(page).toHaveURL(/relatorio=demonstrativo/);
  });

  test("fluxo de caixa: filtro por conta bancária e exportação", async () => {
    await page.getByTestId("fluxo-aba-saldo").click();
    await page.getByTestId("fluxo-busca").click();
    await page.getByLabel("Conta bancária").selectOption({ label: "Banco Teste PJ" });
    await expect(page.getByTestId("cartao-pagamentos")).toContainText("50,00"); // só a saída da transferência
    await expect(page.getByTestId("cartao-pagamentos")).not.toContainText("650,01");
    await page.getByRole("button", { name: "Limpar" }).click();
    await expect(page.getByTestId("cartao-pagamentos")).toContainText("650,01");

    const [download] = await Promise.all([page.waitForEvent("download"), page.getByTestId("fluxo-exportar").click()]);
    expect(download.suggestedFilename()).toBe("fluxo-de-caixa-saldo-2020-03-01-a-2020-04-30.csv");
  });

  test("fluxo de caixa (I6): abrir com ?de=&ate=, escolher outro mês e trocar de aba mantém o mês escolhido", async () => {
    await page.goto("/financeiro/fluxo-de-caixa?de=2020-03-01&ate=2020-03-31");
    await expect(page.getByTestId("periodo")).toContainText("01/03/2020 a 31/03/2020");
    await page.getByTestId("periodo").click();
    await page.getByLabel("De", { exact: true }).fill("2020-04-01");
    await page.getByLabel("Até", { exact: true }).fill("2020-04-30");
    await page.getByRole("button", { name: "Aplicar" }).click();
    await expect(page.getByTestId("periodo")).toContainText("01/04/2020 a 30/04/2020");
    await page.getByTestId("fluxo-aba-resumo").click();
    await expect(page).toHaveURL(/relatorio=resumo/);
    await expect(page.getByTestId("periodo")).toContainText("01/04/2020 a 30/04/2020");
  });

  test("sem erros de JavaScript na tela", () => {
    expect(erros).toEqual([]);
  });
});
