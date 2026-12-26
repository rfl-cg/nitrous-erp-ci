import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { emTodasAsLarguras, semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// LX-14f — Projeções (Relatórios › Financeiro): fechamento do mês, caixa em 90 dias em 3 cenários, ponto de equilíbrio e «E se».
// QUAL-58: quem fixa o dia é o filtro «Data de partida» (o servidor calcula o «hoje» dele, que o relógio do navegador não muda): a massa
// e a asserção usam a mesma data fixa (10/03/2099), então o resultado não depende do dia em que o teste roda.

const PARTIDA = "2099-03-10";

test("LX-14f gera as projeções com a data de partida fixa, os 3 cenários e o «E se», sem rolagem lateral", async ({ browser, isMobile }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  try {
    const email = emailUnico("lx14f", test.info());
    await cadastrarEmpresa(page, "Projeções LX14f", email, { nome: "Admin Projeções" });
    const { get, post } = await apiLogada(page.request, email);
    const conta = await contaBancaria({ get });
    const forma = await formaDePagamento({ get }, "boleto");
    const despesa = await planoDeContas({ get }, "despesa");
    const receita = await planoDeContas({ get }, "receita");
    const cli = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Projeções E2E" });
    const base = { competencia: "2099-03-01", forma_pagamento_id: forma, conta_bancaria_id: conta };
    const receber = async (vencimento: string, valor: string) =>
      post("/financeiro/contas-a-receber", { ...base, vencimento, descricao: `Venda ${vencimento}`, valor, pessoa_id: cli.id, plano_conta_id: receita });
    const pagar = async (vencimento: string, valor: string) =>
      post("/financeiro/contas-a-pagar", { ...base, vencimento, descricao: `Conta ${vencimento}`, valor, plano_conta_id: despesa });
    await receber("2099-03-05", "1.000,00"); // vencido na data de partida
    await receber("2099-03-20", "2.000,00");
    await pagar("2099-03-12", "800,00");
    // o que já entrou e saiu no mês; o cliente pagou com 1 dia de atraso (o atraso médio do aging é 1)
    const recebido = await receber("2099-03-02", "400,00");
    await post(`/financeiro/contas-a-receber/${recebido.id}/baixas`, { data: "2099-03-03" });
    const pago = await pagar("2099-03-04", "150,00");
    await post(`/financeiro/contas-a-pagar/${pago.id}/baixas`, { data: "2099-03-04" });

    await page.goto("/relatorios/financeiro/projecoes");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Projeções");
    await page.getByTestId("rel-busca").click();
    await page.getByTestId("filtro-data_base").fill(PARTIDA);
    await page.getByTestId("rel-gerar").click();

    // cartões e fechamento do mês: recebeu 400 e pagou 150; falta o lançado (o esperado atrasa 1 dia, tudo ainda cai no mês)
    const cartoes = page.getByTestId("rel-cartoes");
    await expect(cartoes).toContainText("Resultado do mês, projetado");
    await expect(cartoes).toContainText("2.450,00");
    await expect(cartoes).toContainText("Caixa em 90 dias (esperado)");
    await expect(cartoes).toContainText("Atraso médio de pagamento");
    await expect(page.getByTestId("rel-aviso")).toContainText("já está lançado");
    const fechamento = page.getByRole("row").filter({ hasText: "Receitas" });
    await expect(fechamento).toContainText("400,00");
    await expect(fechamento).toContainText("3.000,00");
    await expect(fechamento).toContainText("3.400,00");
    await expect(page.getByRole("row").filter({ hasText: "Despesas" })).toContainText("950,00");

    const abas = page.getByTestId("rel-abas");
    // caixa em 90 dias: uma linha por semana e o último dia (07/06/2099), com os três saldos
    await abas.getByRole("tab", { name: "Caixa em 90 dias" }).click();
    const caixa = page.getByTestId("rel-tabela-extra");
    await expect(caixa.locator("tbody tr")).toHaveCount(13); // as semanas e o último dia
    await expect(caixa).toContainText("Saldo pessimista");
    await expect(caixa).toContainText("Saldo otimista");
    await expect(caixa).toContainText("07/06/2099");
    const larguras = isMobile ? [390, 360] : [1920, 1366, 1180, 1024, 820];
    await emTodasAsLarguras(page, async ({ width, tema }) => {
      await expect(caixa).toBeVisible();
      await semRolagemLateral(page, { repetir: true, mensagem: `Estouro horizontal em ${width}px / ${tema}` });
    }, { larguras });

    // os três cenários e o que cada um supõe
    await abas.getByRole("tab", { name: "Cenários" }).click();
    const cenarios = page.getByTestId("rel-tabela-extra");
    for (const nome of ["Pessimista", "Esperado", "Otimista"]) await expect(cenarios.getByRole("row").filter({ hasText: nome })).toBeVisible();
    await expect(cenarios.getByRole("row").filter({ hasText: "Esperado" })).toContainText("1 dias");
    await expect(cenarios.getByRole("row").filter({ hasText: "Pessimista" })).toContainText("5%");

    // ponto de equilíbrio: sem vendas no histórico não há margem para calcular
    await abas.getByRole("tab", { name: "Ponto de equilíbrio" }).click();
    await expect(page.getByTestId("rel-tabela-extra")).toContainText("Sem vendas nos últimos 90 dias");

    // «E se»: vendas −50% e despesas +10% mudam só o que falta; a tabela do fechamento continua a de sempre
    await expect(abas.getByRole("tab", { name: /^E se/ })).toContainText("informe as hipóteses");
    // a busca avançada segue aberta depois de «Gerar»: clicar de novo a fecharia
    if ((await page.getByTestId("rel-busca").getAttribute("aria-pressed")) !== "true") await page.getByTestId("rel-busca").click();
    await page.getByTestId("filtro-vendas_pct").fill("-50");
    await page.getByTestId("filtro-despesas_pct").fill("10");
    await page.getByTestId("rel-gerar").click();
    await abas.getByRole("tab", { name: /^E se/ }).click();
    const se = page.getByTestId("rel-tabela-extra");
    const receitasSe = se.getByRole("row").filter({ hasText: "Receitas do mês" });
    await expect(receitasSe).toContainText("3.400,00");
    await expect(receitasSe).toContainText("1.900,00");
    await expect(se.getByRole("row").filter({ hasText: "Despesas do mês" })).toContainText("1.030,00");
    await expect(se.getByRole("row").filter({ hasText: "Resultado do mês" })).toContainText("870,00");
    await abas.getByRole("tab", { name: "Fechamento do mês" }).click();
    await expect(page.getByRole("row").filter({ hasText: "Receitas" })).toContainText("3.400,00");

    // hipótese fora do intervalo: o relatório recusa e avisa, sem estourar a tela
    if ((await page.getByTestId("rel-busca").getAttribute("aria-pressed")) !== "true") await page.getByTestId("rel-busca").click(); // o painel continua aberto depois de «Gerar»
    await page.getByTestId("filtro-vendas_pct").fill("900");
    await page.getByTestId("rel-gerar").click();
    await expect(page.getByRole("alert").first()).toBeVisible();
    await semRolagemLateral(page, { repetir: true });
  } finally {
    await page.close();
  }
});

test("LX-14f mostra os próximos 3 meses como estimativa, com o erro medido, sem rolagem lateral", async ({ browser, isMobile }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  try {
    const email = emailUnico("lx14f-meses", test.info());
    await cadastrarEmpresa(page, "Projeções 3 meses", email, { nome: "Admin Previsão" });
    const { get, post } = await apiLogada(page.request, email);
    const conta = await contaBancaria({ get });
    const forma = await formaDePagamento({ get }, "boleto");
    const receita = await planoDeContas({ get }, "receita");
    // sete meses fechados antes da data de partida, subindo de 100 em 100. Datas passadas fixas: a previsão só conta
    // meses que já terminaram, então uma partida no futuro não serve aqui
    for (const [i, mes] of ["2024-08", "2024-09", "2024-10", "2024-11", "2024-12", "2025-01", "2025-02"].entries()) {
      const c = await post("/financeiro/contas-a-receber", { competencia: `${mes}-01`, vencimento: `${mes}-15`, descricao: `Venda ${mes}`, valor: `${100 * (i + 1)},00`, plano_conta_id: receita, forma_pagamento_id: forma, conta_bancaria_id: conta });
      await post(`/financeiro/contas-a-receber/${c.id}/baixas`, { data: `${mes}-15` });
    }
    await page.goto("/relatorios/financeiro/projecoes");
    await page.getByTestId("rel-busca").click();
    await page.getByTestId("filtro-data_base").fill("2025-03-10");
    await page.getByTestId("rel-gerar").click();
    await page.getByTestId("rel-abas").getByRole("tab", { name: "Próximos 3 meses (estimativa)" }).click();
    const tabela = page.getByTestId("rel-tabela-extra");
    await expect(tabela).toContainText("04/2025");
    await expect(tabela).toContainText("Receitas (estimativa)");
    await expect(tabela).toContainText("300,00 (50%)");
    await expect(page.getByTestId("rel-aviso")).toContainText("estimativa");
    const larguras = isMobile ? [390, 360] : [1920, 1366, 1180, 1024, 820];
    await emTodasAsLarguras(page, async ({ width, tema }) => {
      await expect(tabela).toBeVisible();
      await semRolagemLateral(page, { repetir: true, mensagem: `Estouro horizontal em ${width}px / ${tema}` });
    }, { larguras });
  } finally {
    await page.close();
  }
});
