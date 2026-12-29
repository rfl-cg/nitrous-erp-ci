import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";

// CRED-03: relatório «Crédito dos clientes» (limite, em uso, comprometido, disponível e % do limite). Computador e perfis de toque.

test("crédito dos clientes: lista o cliente com limite, sem rolagem lateral", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "credito", empresa: "Credito E2E", nome: "Dono Credito", base }, info);
  await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente do limite", limite_credito: "1500.00", permite_exceder_limite: false });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto("/relatorios/financeiro/credito-clientes"); // relatório do motor comum: /relatorios/<grupo>/<id>
  await expect(page.getByRole("heading", { level: 1, name: "Crédito dos clientes" })).toBeVisible();
  await expect(page.getByText("Cliente do limite").first()).toBeVisible();
  // o limite sai formatado em reais e o filtro «Acima do limite» tira quem não estourou
  await expect(page.getByText(/1\.500,00/).first()).toBeVisible();
  // «Acima do limite» (mesmo relatório pela API): quem não estourou sai da lista
  const todos = await get("/relatorios/credito-clientes");
  const acima = await get("/relatorios/credito-clientes?acima_limite=sim");
  expect(todos.total).toBe(1);
  expect(JSON.stringify(todos)).toContain("1500.00");
  expect(acima.total).toBe(0);
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
});
