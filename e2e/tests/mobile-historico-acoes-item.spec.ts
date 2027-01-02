import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// REG-06B: toda ação registrada no histórico do item aparece com nome em português, nunca com o código técnico.
// Computador e perfis de toque.

test("histórico do item mostra o preço de fornecedor com nome em português", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email, get, post, put } = await empresaPorApi(request, { prefixo: "histacao", empresa: "Histórico Ações E2E", nome: "Dona Ações", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const unidade = (await get("/unidades"))[0].id as string;
  const item = await post("/produtos", { nome: "Feijão Carioca 1 kg", codigo: "FEJ-001", unidade_id: unidade, custo: "5,00", despesas_acessorias: "0", lojas: [{ loja_id: loja, atual: "0" }] });
  const fornecedor = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Distribuidora de Teste" });
  await put(`/produtos/${item.id}/precos-fornecedor/${fornecedor.id}`, { preco: "4,50" });

  await entrar(page, email, { exato: true, titulo: "Dona" });
  await page.goto(`/itens/produtos/${item.id}`);
  if (perfil(info).celular) await page.locator("summary").filter({ has: page.getByText("Histórico", { exact: true }) }).click();
  else await page.getByRole("tab", { name: "Histórico", exact: true }).click();

  await expect(page.getByText("Preço do fornecedor alterado").first()).toBeVisible();
  await expect(page.getByText("preco_fornecedor_definido")).toHaveCount(0);
});
