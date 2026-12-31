import { empresaPorApi } from "./helpers/api-empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { entrar } from "./helpers/empresa";
import { caixaBusca, campoBusca } from "./helpers/campos";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { clicarBaixarFin } from "./helpers/financeiro-celular";

// OE-29b: adiantamento do cliente vira crédito e paga contas a receber na baixa, sem mexer no caixa.
// Roda no computador e nos perfis de toque (mobile-*.spec.ts).

test("adiantamento do cliente, uso na baixa e extrato", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { celular, toque } = perfil(info);
  const minimo = toque ? 44 : 0;
  const api = await empresaPorApi(request, { prefixo: "credito", empresa: "Credito Cliente E2E", nome: "Admin Credito", base }, info);
  const { email, get, post } = api;
  const conta = await contaBancaria(api);
  const nome = `Mercado Credito ${info.project.name}`;
  const clienteId = (await post("/clientes", { tipo_pessoa: "PF", nome })).id as string;
  const saldoConta = async () => Number((await get(`/financeiro/contas-bancarias/${conta}`)).saldo);
  const saldo0 = await saldoConta();
  await entrar(page, email, { exato: true, aguardarSaida: true });

  // ---- adiantamento de R$ 150 pela tela: o dinheiro entra na conta e vira crédito ----
  await page.goto("/financeiro/credito-cliente");
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Crédito do cliente");
  await verificaLayout(page, { minimo });
  await page.getByTestId("novo-adiantamento").click();
  const adiantamento = page.getByRole("dialog", { name: "Registrar adiantamento" }); // a tela de trás também tem o filtro «Buscar cliente»
  await campoBusca(page, toque, "Buscar cliente", adiantamento).click(); // no toque o campo é um botão que abre a folha de busca
  await caixaBusca(page, toque, "Buscar cliente", adiantamento).fill(nome);
  await page.getByRole("option", { name: new RegExp(nome) }).click();
  await page.getByTestId("adiantamento-valor").fill("150,00");
  await verificaLayout(page, { minimo, formularios: true });
  await page.getByTestId("confirmar-adiantamento").click();
  await expect(page.getByText(/Adiantamento de .* registrado/)).toBeVisible();
  await expect(page.getByTestId("extrato-saldo")).toContainText("150,00");
  await expect(page.getByTestId("linha-extrato-credito")).toHaveCount(1);
  expect(await saldoConta()).toBeCloseTo(saldo0 + 150, 2);

  // ---- conta a receber de R$ 100: a baixa paga com o crédito, sem mexer no caixa ----
  const id = (await post("/financeiro/contas-a-receber", { descricao: "Venda a prazo E2E", competencia: "2026-12-01", vencimento: "2099-01-10", valor: "100,00", plano_conta_id: await planoDeContas(api, "receita"), forma_pagamento_id: await formaDePagamento(api, "boleto"), conta_bancaria_id: conta, pessoa_id: clienteId })).id as string;
  await page.goto(`/financeiro/contas-a-receber/${id}`);
  await clicarBaixarFin(page);
  await expect(page.getByTestId("baixa-usar-credito")).toContainText("150,00");
  await page.getByTestId("baixa-usar-credito").locator("input").check();
  await expect(page.getByTestId("baixa-tarifa")).toHaveCount(0); // sem tarifa, juros ou desconto pagando com crédito
  await verificaLayout(page, { minimo });
  await page.getByTestId("confirmar-baixa").click();
  await expect(page.getByText(/Lançamento nº \d+ quitado/)).toBeVisible();
  const l = await get(`/financeiro/contas-a-receber/${id}`);
  expect(l.status).toBe("confirmado");
  expect(l.baixas[0].efeito).toBe("0.00");
  expect(await saldoConta()).toBeCloseTo(saldo0 + 150, 2);

  // ---- extrato: entrada de 150 e uso de 100, saldo de 50; estornar a baixa devolve o crédito ----
  await page.goto("/financeiro/credito-cliente");
  const linhaCliente = page.getByTestId("linha-credito-cliente").filter({ hasText: nome });
  if (celular) await linhaCliente.click();
  else await linhaCliente.getByRole("button", { name: "Ver extrato" }).click(); // tabela no computador e tablet
  await expect(page.getByTestId("extrato-saldo")).toContainText("50,00");
  await expect(page.getByTestId("linha-extrato-credito")).toHaveCount(2);
  await verificaLayout(page, { minimo });
  await post(`/financeiro/contas-a-receber/${id}/cancelar-confirmacao`, {});
  const ext = await get(`/financeiro/clientes/${clienteId}/credito`);
  expect(ext.saldo).toBe("150.00");
});
