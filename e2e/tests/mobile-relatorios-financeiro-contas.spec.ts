import { expect, test } from "@playwright/test";
import { semRolagemLateral, emTodasAsLarguras } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";

// R-10 — Plano de contas, centros de custo e contas bancárias nos quatro perfis.

test("R-10 gera plano, centros e gráfico bancário", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  await page.addInitScript(() => {
    (window as unknown as { __impressoes: number }).__impressoes = 0;
    window.print = () => {
      (window as unknown as { __impressoes: number }).__impressoes++;
    };
  });
  try {
    const email = emailUnico("r10", test.info());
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

    for (const id of ["plano-de-contas", "centros-de-custo", "contas-bancarias"]) {
      await page.goto(`/relatorios/financeiro/${id}`);
      await expect(page.getByRole("heading", {level:1})).toBeVisible();
      if(id === "contas-bancarias") {
        const grafico=page.getByTestId("rel-grafico-contas");
        await expect(grafico).toBeVisible();
        const legenda=grafico.getByRole("button").first();
        await expect(legenda).toHaveAttribute("aria-pressed","true");
        await legenda.click();await expect(legenda).toHaveAttribute("aria-pressed","false");
        await legenda.click();await expect(legenda).toHaveAttribute("aria-pressed","true");
        await expect(page.getByTestId("rel-exportar")).toHaveCount(0);
      }
      await emTodasAsLarguras(page, () => semRolagemLateral(page, { referencia: "janela", repetir: true }));
    }
  } finally { await page.close(); }
});
