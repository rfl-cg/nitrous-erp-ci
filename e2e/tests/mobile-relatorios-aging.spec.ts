import { expect, test } from "@playwright/test";
import { semRolagemLateral, LARGURAS_COMPLETAS, emTodasAsLarguras } from "./helpers/layout";
import { hoje, somarDias } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";

// LX-14b — Aging a receber e a pagar: faixas, totais, faixas próprias e sem rolagem lateral em todos os tamanhos.

test("LX-14b gera o aging com faixas próprias e sem rolagem lateral", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  try {
    const email = emailUnico("lx14b", test.info());
    await cadastrarEmpresa(page, "Aging Teste", email, { nome: "Admin Aging" });
    const { get, post } = await apiLogada(page.request, email);
    const conta = await contaBancaria({ get });
    const forma = await formaDePagamento({ get }, "boleto");
    const despesa = await planoDeContas({ get }, "despesa");
    const receita = await planoDeContas({ get }, "receita");
    const cli = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Aging E2E" });
    const base = { competencia: somarDias(hoje(), -40), forma_pagamento_id: forma, conta_bancaria_id: conta };
    await post("/financeiro/contas-a-receber", { ...base, vencimento: somarDias(hoje(), -10), descricao: "Venda atrasada", valor: "400,00", pessoa_id: cli.id, plano_conta_id: receita });
    await post("/financeiro/contas-a-receber", { ...base, vencimento: somarDias(hoje(), -75), descricao: "Venda muito atrasada", valor: "250,00", plano_conta_id: receita });
    await post("/financeiro/contas-a-pagar", { ...base, vencimento: somarDias(hoje(), -45), descricao: "Aluguel atrasado", valor: "1.000,00", plano_conta_id: despesa });

    for (const id of ["aging-a-receber", "aging-a-pagar"]) {
      await page.goto(`/relatorios/financeiro/${id}`);
      await expect(page.getByRole("heading", { level: 1 })).toContainText("Aging");
      await expect(page.getByText("Total em aberto").first()).toBeVisible();
      await expect(page.getByText("0–30 dias").first()).toBeVisible();
      await expect(page.getByTestId("rel-exportar")).toBeEnabled();
    }
    // FIN-09: gráfico empilhado com resumo para leitor de tela, maior atraso, ranking e «Ver títulos» / «Ver vencidos»
    await page.goto("/relatorios/financeiro/aging-a-receber");
    await expect(page.getByTestId("aging-grafico")).toBeVisible();
    await expect(page.getByTestId("aging-grafico").locator(".ag-sr")).toContainText("Saldo em aberto de");
    await page.getByTestId("aging-barra").first().click();
    await expect(page.getByTestId("aging-barra-valores")).toBeVisible();
    await expect(page.getByText("Maior atraso", { exact: true }).first()).toBeVisible();
    await page.getByRole("tab", { name: "Maiores devedores" }).click();
    await expect(page.getByTestId("aging-ranking")).toBeVisible();
    await expect(page.getByTestId("aging-cobrar").first()).toBeVisible();
    await page.getByTestId("aging-ver-titulos").first().click();
    await expect(page).toHaveURL(/contas-a-receber\?.*pessoa_id=/);
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Contas a receber");

    // faixas próprias pela busca avançada
    await page.goto("/relatorios/financeiro/aging-a-receber");
    await page.getByTestId("rel-busca").click();
    await page.getByTestId("filtro-faixas").fill("15,30,45,60");
    await page.getByTestId("rel-gerar").click();
    await expect(page.getByText("46–60 dias").first()).toBeVisible();

    await emTodasAsLarguras(page, async () => {
      await semRolagemLateral(page, { referencia: "janela", repetir: true });
    }, { larguras: LARGURAS_COMPLETAS });
  } finally {
    await page.close();
  }
});
