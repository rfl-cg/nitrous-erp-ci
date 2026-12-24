import { hoje, somarMeses } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { escolherOpcaoToque } from "./helpers/campos";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// FIN-10: adiantamento a fornecedor. Pagar adiantado vira crédito, abate a conta a pagar sem nova saída de dinheiro e só estorna sem abatimento.
// Roda no computador e nos perfis de celular e tablet.

test("adiantamento: pagar adiantado, abater na conta a pagar e ver que não há segunda saída", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = !!info.project.use.isMobile || !!info.project.use.hasTouch;
  const sufixo = `${Date.now().toString(36)}.${info.project.name}`;
  const api = await empresaPorApi(request, { prefixo: "adiantamento", empresa: "Adiantamento E2E", nome: "Dono Adiantamento", base }, info);
  const { email, get, post } = api;

  const nome = `Fornecedor Adiant ${sufixo.slice(0, 8)}`;
  const forn = (await post("/fornecedores", { tipo_pessoa: "PJ", nome, razao_social: `${nome} Ltda`, documento: "04221987000125", email: "forn@nitrous.test" })).id as string;
  const contas = await get("/financeiro/contas-bancarias"); // o saldo de antes, para conferir que só caiu uma vez
  const conta = (await post("/financeiro/contas-a-pagar", { descricao: "Compra a prazo", pessoa_id: forn, competencia: hoje().slice(0, 8) + "01", vencimento: somarMeses(hoje(), 1), valor: "1.000,00", plano_conta_id: await planoDeContas(api, "despesa"), forma_pagamento_id: await formaDePagamento(api, "boleto"), conta_bancaria_id: await contaBancaria(api) })).id as string;

  await entrar(page, email, { exato: true, aguardarSaida: true });

  // pagar adiantado: o valor vira crédito do fornecedor
  await page.goto("/financeiro/adiantamentos");
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Adiantamentos a fornecedores");
  await escolherOpcaoToque(page, toque, "Buscar fornecedor", nome.slice(0, 14), nome);
  await page.getByTestId("adiantamento-valor").fill("300,00");
  await page.getByTestId("adiantamento-salvar").click();
  const linha = page.getByTestId("linha-adiantamento").filter({ hasText: nome });
  await expect(linha).toContainText("Com saldo");
  await expect(page.getByTestId("adiantamento-saldo-total")).toContainText("300,00");
  // sem rolagem lateral em nenhum tamanho
  await semRolagemLateral(page, { tolerancia: 1 });

  // a conta a pagar oferece o abatimento com o valor disponível
  await page.goto(`/financeiro/contas-a-pagar/${conta}`);
  await expect(page.getByTestId("abater-adiantamento")).toContainText("300,00 disponível");
  await page.getByTestId("abater-adiantamento").click();
  await page.getByTestId("abater-valor").fill("120,00");
  await page.getByTestId("abater-confirmar").click();
  await expect(page.getByTestId("baixas")).toContainText("120,00");
  await expect(page.getByTestId("abater-adiantamento")).toContainText("180,00 disponível");

  // com abatimento ativo o adiantamento não estorna (a ação some)
  await page.goto("/financeiro/adiantamentos");
  await expect(page.getByTestId("adiantamento-saldo-total")).toContainText("180,00");
  await expect(page.getByTestId("linha-adiantamento").filter({ hasText: nome }).getByRole("button", { name: /Estornar/ })).toHaveCount(0);
  // o saldo das contas só caiu uma vez (a saída do adiantamento): 300, e não 420
  const depois = await get("/financeiro/contas-bancarias");
  expect(depois.items[0].saldo).toBe((Number(contas.items[0].saldo) - 300).toFixed(2));
});
