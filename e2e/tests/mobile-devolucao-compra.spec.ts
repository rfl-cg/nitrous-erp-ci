import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";

// OE-20: "Devolver ao fornecedor" na gaveta da compra. Roda no computador e nos perfis de celular e tablet.

test("compra: devolver ao fornecedor pela gaveta", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "devcompra", empresa: "Devolução Compra E2E", nome: "Dono Devolução", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const prod = (await post("/produtos", { nome: "Esponja devolvida", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "5" }] })).id as string;
  const forn = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Devolução", razao_social: "Fornecedor Devolução Ltda", documento: "04221987000125", email: "forn@nitrous.test" })).id as string;
  const sits = await get("/situacoes-compra");
  const compraId = (await post("/compras-produtos", { fornecedor_id: forn, data_emissao: hoje(), situacao_id: sits[2].id, itens: [{ item_id: prod, quantidade: "10", custo_unit: "5,00" }] })).id as string;

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto("/estoque/compras-produtos");
  await page.getByTestId("linha-compra").first().click();
  await page.getByTestId("devolver-ao-fornecedor").click();
  await page.getByLabel("Quantidade a devolver de Esponja devolvida").fill("4");
  await page.getByTestId("confirmar-devolucao-compra").click();
  await expect(page.getByTestId("devolucao-compra-feita")).toContainText("Devolução nº 1 registrada");
  await expect(page.getByTestId("devolucao-compra-feita")).toContainText("em breve");
  await page.getByTestId("devolucao-compra-fechar").click();
  await expect(page.getByTestId("devolucoes-da-compra")).toContainText("nº 1");

  // o estoque saiu e a compra devolvida não edita mais
  const prodDepois = await get(`/produtos/${prod}`);
  expect(Number(prodDepois.lojas[0].atual)).toBe(11);
  const compra = await get(`/compras-produtos/${compraId}`);
  expect(compra.tem_devolucao).toBe(true);
  await expect(page.getByRole("link", { name: "Editar", exact: true })).toHaveCount(0);

  // mais que o comprado é recusado com a mensagem do servidor
  await page.getByTestId("devolver-ao-fornecedor").click();
  await page.getByLabel("Quantidade a devolver de Esponja devolvida").fill("7");
  await page.getByTestId("confirmar-devolucao-compra").click();
  await expect(page.getByRole("alert").first()).toContainText("é possível devolver no máximo 6");
});
