import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { verificaLayout } from "./helpers/layout";
import { sqlNoBanco } from "./helpers/banco";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// CAD-03: «Extrato» na ficha do cliente (contas, baixas, saldo, PDF/CSV e e-mail). Roda no computador e nos perfis de toque
// (mobile-*.spec.ts); no celular a tabela vira cartões.

// Datas fixas (QUAL-58): a conta vence em 2026-12-10 e o período final vai até 2030.
const COMPETENCIA = "2026-12-01";
const VENCIMENTO = "2026-12-10";

test("extrato do cliente: período, saldo, CSV e e-mail", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const touch = perfil(info).toque;
  const email = emailUnico("extrato", info);
  await cadastrarEmpresa(page, "Extrato E2E", email, { nome: "Admin Extrato" });
  const api = await apiLogada(page.request, email);

  const id = (await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Extrato", razao_social: "Mercado Extrato Ltda", documento: "11222333000181", email: "compras@extrato.nitrous.test" })).id as string;
  const receita = await planoDeContas(api, "receita");
  const boleto = await formaDePagamento(api, "boleto");
  const contaId = await contaBancaria(api);
  const conta = await api.post("/financeiro/contas-a-receber", { descricao: "Venda a prazo E2E", pessoa_id: id, competencia: COMPETENCIA, vencimento: VENCIMENTO, valor: "250,00", plano_conta_id: receita, forma_pagamento_id: boleto, conta_bancaria_id: contaId });
  await api.post(`/financeiro/contas-a-receber/${conta.id}/baixas`, { valor: "100,00" });

  await page.goto(`/cadastros/clientes/${id}`);
  await page.getByTestId("extrato-abrir").click();
  // o período padrão (90 dias até hoje) depende do relógio: fixa um que cobre a conta e a baixa
  await page.getByTestId("extrato-de").fill("2026-01-01");
  await page.getByTestId("extrato-ate").fill("2030-12-31");
  await expect(page.getByTestId("extrato-resumo")).toBeVisible();
  await expect(page.getByTestId("extrato-saldo-final")).toContainText("150,00");
  await expect(page.getByTestId("extrato-linha")).toHaveCount(2); // a conta e a baixa
  await verificaLayout(page, { minimo: touch ? 44 : 0 });

  // período sem movimento
  await page.getByTestId("extrato-de").fill("2020-01-01");
  await page.getByTestId("extrato-ate").fill("2020-01-31");
  await expect(page.getByText("Nenhum movimento no período")).toBeVisible();
  await page.getByTestId("extrato-de").fill("2020-02-01"); // início depois do fim
  await expect(page.getByText("Período inválido")).toBeVisible();
  await page.getByTestId("extrato-de").fill("2026-01-01"); // o período do extrato vai até 5 anos (a API recusa mais que isso)
  await page.getByTestId("extrato-ate").fill("2030-12-31");
  await expect(page.getByTestId("extrato-saldo-final")).toContainText("150,00");

  // CSV
  const [download] = await Promise.all([page.waitForEvent("download"), page.getByTestId("extrato-csv").click()]);
  expect(download.suggestedFilename()).toMatch(/^extrato-mercado-extrato-.*\.csv$/);

  // e-mail (só ao e-mail cadastrado, domínio de teste; vai para o Mailpit do ambiente de desenvolvimento)
  await expect(page.getByTestId("extrato-para")).toContainText("compras@extrato.nitrous.test"); // só o e-mail cadastrado, sem campo livre
  await page.getByTestId("extrato-enviar").click();
  await expect(page.getByText(/Extrato enviado para compras@extrato.nitrous.test|e-mail não está configurado/)).toBeVisible();
});

// REGRAS-78: quem não vê o crédito do cliente não abre o extrato dele (o botão some da ficha); o do fornecedor continua.
test("sem acesso ao crédito, o cliente fica sem o botão do extrato", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("extrato-sem-credito", info);
  await cadastrarEmpresa(page, "Extrato Sem Crédito E2E", email, { nome: "Admin Extrato" });
  const api = await apiLogada(page.request, email);
  const id = (await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Extrato", documento: "11222333000181" })).id as string;
  const fornecedor = (await api.post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Extrato", documento: "11444777000161" })).id as string;
  test.skip(!sqlNoBanco(`UPDATE acesso_config SET modo = '{"clientes":"ativo"}'::jsonb WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${email}')`), "sem E2E_DB para ligar o módulo");
  await api.put("/acesso/campos", { sujeito_tipo: "empresa", campos: [{ classe: "credito", modo: "ocultar" }] });

  await page.goto(`/cadastros/clientes/${id}`);
  await expect(page.getByText("Oculto para o seu acesso").first()).toBeVisible();
  await expect(page.getByTestId("extrato-abrir")).toHaveCount(0);
  await page.goto(`/cadastros/fornecedores/${fornecedor}`);
  await expect(page.getByTestId("extrato-abrir")).toBeVisible();
  // nas abas do Financeiro a entrada «Crédito do cliente» também não aparece
  await page.goto("/financeiro/adiantamentos");
  await expect(page.locator(".fin-tabs")).toContainText("Adiantamentos");
  await expect(page.locator(".fin-tabs")).not.toContainText("Crédito do cliente");
});
