import { competenciaAtual, hoje, somarMeses } from "./datas";
import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";
import { escolherDaLista, expectEscolhida } from "./helpers/listas";
import { abrirEncargosBaixaFin, abrirSecaoFin, clicarBaixarFin } from "./helpers/financeiro-celular";

// YT-02: tarifa, juros e desconto da baixa (e do lançamento avulso pago) com conta do plano e centro de custo próprios.
// Roda no computador e nos perfis de toque (mobile-*.spec.ts).

test("baixa com tarifa classificada e lançamento avulso pago com tarifa", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const touch = perfil(info).toque;
  const minimo = touch ? 44 : 0;
  const email = emailUnico("baixalinhas", info);
  await cadastrarEmpresa(page, "Baixa Linhas E2E", email, { nome: "Admin Baixa" });
  const api = await apiLogada(page.request, email);
  const { get, post } = api;
  const contaId = await contaBancaria(api);
  const planos = await get("/financeiro/plano-contas");
  const plano = (codigo: string) => planos.find((p: { codigo: string }) => p.codigo === codigo).id as string; // roteiro:financeiro-base:ok «1.1.4» (a conta da tarifa) não é uma das três do plano padrão
  const boleto = await formaDePagamento(api, "boleto");

  // ---- conta a pagar de R$ 100: a baixa leva tarifa de R$ 10 na conta 1.1.4 ----
  const id = (await post("/financeiro/contas-a-pagar", { descricao: "Fornecedor E2E", competencia: competenciaAtual(), vencimento: somarMeses(hoje(), 1), valor: "100,00", plano_conta_id: await planoDeContas(api, "despesa"), forma_pagamento_id: boleto, conta_bancaria_id: contaId })).id as string;
  const saldoAntes = Number((await get(`/financeiro/contas-bancarias/${contaId}`)).saldo);

  await page.goto(`/financeiro/contas-a-pagar/${id}`);
  await clicarBaixarFin(page);
  await expect(page.getByTestId("baixa-valor")).toBeVisible();
  await abrirEncargosBaixaFin(page, info);
  await expect(page.getByTestId("baixa-classificacao")).toHaveCount(0); // sem tarifa, juros ou desconto, não há o que classificar
  await page.getByTestId("baixa-tarifa").fill("10,00");
  await expect(page.getByTestId("baixa-classificacao")).toBeVisible();
  await expectEscolhida(page.getByTestId("classif-tarifa-plano"), "Padrão (Taxas/tarifas bancárias)");
  await expect(page.getByTestId("classif-tarifa-centro")).toBeDisabled();
  await escolherDaLista(page.getByTestId("classif-tarifa-plano"), { label: "1.1.4 - Combustível e translados" });
  await expect(page.getByTestId("classif-tarifa-centro")).toBeEnabled();
  await verificaLayout(page, { minimo });
  await page.getByTestId("confirmar-baixa").click();
  await expect(page.getByText(/Lançamento nº \d+ quitado/)).toBeVisible();

  const l = await get(`/financeiro/contas-a-pagar/${id}`);
  expect(l.baixas[0].tarifa).toBe("10.00");
  expect(l.baixas[0].efeito).toBe("110.00");
  expect(l.baixas[0].tarifa_plano_conta_id).toBe(plano("1.1.4"));
  expect(Number((await get(`/financeiro/contas-bancarias/${contaId}`)).saldo)).toBeCloseTo(saldoAntes - 110, 2);
  const mes = (l.baixas[0].data as string).slice(0, 7);
  const dre = await get(`/financeiro/dre?de=${mes}&ate=${mes}`);
  const linha = (nome: string) => dre.linhas.find((x: { nome: string; nivel: number }) => x.nome === nome && x.nivel === 2);
  expect(linha("Despesas operacionais").valores[0]).toBe("-10.00");
  expect(linha("Despesas administrativas").valores[0]).toBe("-100.00");
  expect(linha("Taxas/tarifas bancárias").valores[0]).toBe("0.00");
  // a aba de baixas mostra a conta em que a tarifa caiu
  await page.goto(`/financeiro/contas-a-pagar/${id}`);
  await abrirSecaoFin(page, info, /Baixas/);
  await expect(page.getByTestId("baixas")).toContainText("Combustível e translados");
  await verificaLayout(page, { minimo });

  // ---- lançamento avulso já pago, com tarifa: sai R$ 110 e a tarifa vai para a DRE ----
  await page.goto("/financeiro/contas-a-pagar/novo");
  await page.getByTestId("lanc-descricao").fill("Pagamento avulso com tarifa");
  await page.getByTestId("lanc-valor").fill("100,00");
  await escolherDaLista(page.getByTestId("lanc-plano"), { label: "1.1.1 - Aluguel" });
  await page.getByTestId("lanc-forma").selectOption({ label: "Boleto bancário" });
  await expect(page.getByTestId("lanc-tarifa")).toHaveCount(0);
  await page.getByTestId("lanc-pago").selectOption({ label: "Sim" });
  await page.getByTestId("lanc-tarifa").fill("10,00");
  await escolherDaLista(page.getByTestId("classif-tarifa-plano"), { label: "1.1.4 - Combustível e translados" });
  await verificaLayout(page, { minimo, formularios: true });
  await page.getByTestId("salvar-lancamento").click();
  await expect(page.getByText(/Lançamento nº \d+ criado/)).toBeVisible();
  const avulso = (await get("/financeiro/contas-a-pagar?per_page=50")).items.find((x: { descricao: string }) => x.descricao === "Pagamento avulso com tarifa");
  const det = await get(`/financeiro/contas-a-pagar/${avulso.id}`);
  expect(det.status).toBe("confirmado");
  expect(det.baixas[0].efeito).toBe("110.00");
  expect(det.baixas[0].tarifa_plano_conta_id).toBe(plano("1.1.4"));
  expect(Number((await get(`/financeiro/contas-bancarias/${contaId}`)).saldo)).toBeCloseTo(saldoAntes - 220, 2);
});
