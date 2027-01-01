import { confirmarNoCelular, provarPergunta } from "./helpers/acesso";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";

// OE-01: o dono fecha o período de vendas na tela, uma venda antiga é recusada e uma exceção libera.
// Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os três).

test("fechamento de período: fecha vendas, recusa venda antiga e libera com exceção", async ({ page, request }, info) => {
  const { email, get, post, resposta } = await empresaPorApi(request, { prefixo: "fechamento", empresa: "Fechamento E2E", nome: "Dono Fechamento", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const item = (await post("/produtos", { nome: "Arroz do fechamento", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] })).id as string;
  const cliente = (await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Fechamento", email: "cliente@nitrous.test" })).id as string;
  const venda = (data: string) => resposta("POST", "/vendas", { cliente_id: cliente, data, itens: [{ item_id: item, quantidade: "1" }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto("/configuracoes/fechamento");
  await expect(page.getByRole("heading", { level: 1, name: "Fechamento de período" })).toBeVisible();
  await expect(page.getByTestId("fech-estado-vendas")).toHaveText("Aberto");
  // com tudo aberto (o padrão), a venda antiga passa
  expect((await venda("2026-01-05")).status()).toBe(201);

  await page.getByLabel("Fechar Vendas até").fill("2026-01-31");
  await provarPergunta(page, () => page.getByRole("button", { name: "Fechar", exact: true }).first().click(), "Fechar período", () => get("/config/fechamento"));
  await expect(page.getByTestId("fech-estado-vendas")).toHaveText("Fechado até 31/01/2026");
  await page.reload();
  await expect(page.getByTestId("fech-estado-vendas")).toHaveText("Fechado até 31/01/2026");

  const recusada = await venda("2026-01-10");
  expect(recusada.status()).toBe(409);
  expect(await recusada.text()).toContain("Período fechado");
  expect((await venda("2026-02-10")).status()).toBe(201);

  // exceção pela tela libera a venda antiga e fica listada
  await page.getByLabel("Motivo").fill("Ajuste pedido pelo contador");
  await page.getByRole("button", { name: "Abrir exceção" }).click();
  await confirmarNoCelular(page, "Liberar exceção");
  await expect(page.getByText("Exceção aberta para você.")).toBeVisible();
  await expect(page.getByText("Ajuste pedido pelo contador", { exact: false })).toBeVisible();
  expect((await venda("2026-01-10")).status()).toBe(201);
  await semRolagemLateral(page);

  await page.getByRole("button", { name: "Encerrar" }).click();
  await confirmarNoCelular(page, "Encerrar exceção");
  await expect(page.getByText("Exceção encerrada.")).toBeVisible();
  expect((await venda("2026-01-10")).status()).toBe(409);

  // reabrir volta ao comportamento de sempre
  await page.getByRole("button", { name: "Reabrir" }).first().click();
  await confirmarNoCelular(page, "Reabrir período");
  await expect(page.getByTestId("fech-estado-vendas")).toHaveText("Aberto");
  expect((await venda("2026-01-10")).status()).toBe(201);
});
