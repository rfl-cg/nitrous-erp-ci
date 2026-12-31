import { expect, test } from "@playwright/test";
import { semEstouroEmTodas } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";
import { botaoImprimir } from "./helpers/relatorios";

// R-04 — Contas a pagar, Contas a receber e Extrato, nos quatro perfis.

test("R-04 gera contas a pagar, a receber e o extrato (abas, filtros, exportação)", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  await page.addInitScript(() => {
    (window as unknown as { __impressoes: number }).__impressoes = 0;
    window.print = () => {
      (window as unknown as { __impressoes: number }).__impressoes++;
    };
  });
  try {
    const email = emailUnico("r04", test.info());
    await cadastrarEmpresa(page, "Relatório Financeiro", email, { nome: "Admin R04" });
    const { get, post } = await apiLogada(page.request, email);
    const conta = await contaBancaria({ get });
    const forma = await formaDePagamento({ get }, "boleto");
    const despesa = await planoDeContas({ get }, "despesa");
    const receita = await planoDeContas({ get }, "receita");
    const hoje = hojeBR();
    const base = { competencia: hoje, vencimento: hoje, forma_pagamento_id: forma, conta_bancaria_id: conta };
    await post("/financeiro/contas-a-pagar", { ...base, descricao: "Aluguel R04", valor: "1.000,00", plano_conta_id: despesa });
    await post("/financeiro/contas-a-receber", { ...base, descricao: "Venda R04", valor: "400,00", plano_conta_id: receita });
    const paga = await post("/financeiro/contas-a-receber", { ...base, descricao: "Venda paga R04", valor: "100,00", plano_conta_id: receita });
    await post(`/financeiro/contas-a-receber/${paga.id}/baixas`, {});

    // Hub do Financeiro: os três cartões novos
    await page.goto("/relatorios/financeiro");
    for (const id of ["contas-a-pagar", "contas-a-receber", "extrato"]) await expect(page.getByTestId(`relatorio-${id}`)).toBeVisible();

    // Contas a pagar
    await page.getByTestId("relatorio-contas-a-pagar").click();
    await expect(page.getByRole("heading", { name: "Contas a pagar", exact: true })).toBeVisible();
    await expect(page.getByTestId("rel-cartoes")).toContainText("A pagar");
    await expect(page.getByTestId("rel-cartoes")).toContainText("Confirmado");
    await expect(page.getByTestId("rel-tabela")).toContainText("Aluguel R04");
    await expect(page.getByTestId("rel-tabela")).not.toContainText("Venda R04");
    await page.getByTestId("rel-busca").click();
    await expect(page.getByTestId("filtro-plano_conta_id")).toBeVisible();
    await expect(page.getByTestId("filtro-exibir_transferencias")).toBeVisible();
    await page.getByTestId("rel-busca").click();

    // Contas a receber
    await page.goto("/relatorios/financeiro/contas-a-receber");
    await expect(page.getByRole("heading", { name: "Contas a receber", exact: true })).toBeVisible();
    await expect(page.getByTestId("rel-cartoes")).toContainText("A receber");
    await expect(page.getByTestId("rel-tabela")).toContainText("Venda R04");
    await expect(page.getByTestId("rel-tabela")).toContainText("Venda paga R04");

    // Extrato: seis cartões, abas Lançamentos e Totais por entidade, exportação e impressão
    await page.goto("/relatorios/financeiro/extrato");
    await expect(page.getByRole("heading", { name: "Extrato", exact: true })).toBeVisible();
    const cartoes = page.getByTestId("rel-cartoes");
    for (const rotulo of ["Quantidade", "Entradas", "Saídas", "Saldo anterior", "Saldo previsto"]) await expect(cartoes).toContainText(rotulo);
    await expect(page.getByTestId("rel-tabela")).toContainText("Aluguel R04");
    await expect(page.getByTestId("rel-tabela")).toContainText("Venda R04");
    const abas = page.getByTestId("rel-abas");
    await expect(abas).toContainText("Lançamentos");
    await abas.getByRole("tab", { name: "Totais por entidade" }).click();
    await expect(page.getByTestId("rel-tabela-extra")).toContainText("(sem entidade)");
    await abas.getByRole("tab", { name: "Lançamentos" }).click();
    await expect(page.getByTestId("rel-tabela")).toBeVisible();
    await (await botaoImprimir(page)).click();
    await expect.poll(async () => page.evaluate(() => (window as unknown as { __impressoes: number }).__impressoes)).toBe(1);
    await page.getByTestId("rel-exportar").click();
    const arquivo = page.waitForEvent("download");
    await page.getByTestId("rel-exportar-csv").click();
    expect((await arquivo).suggestedFilename()).toContain("relatorio-extrato");

    // Sem estouro horizontal em nenhuma largura, nos dois temas
    await semEstouroEmTodas(page);
  } finally {
    await page.close();
  }
});
