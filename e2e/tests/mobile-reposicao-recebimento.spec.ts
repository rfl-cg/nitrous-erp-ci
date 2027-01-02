import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { perfil } from "./helpers/perfil";
import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";

// OE-12 e OE-13: "Receber mercadoria" na gaveta da compra e "Sugestão de compra" na lista. Roda no computador e nos perfis de celular e tablet.

test("compra: receber em partes e gerar compras pela sugestão", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "reposicao", empresa: "Reposição E2E", nome: "Dono Reposição", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const novoProduto = async (nome: string, min: string, max: string, atual: string, forn?: string) => {
    const p = await post("/produtos", { nome, unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", fornecedores: forn ? [{ fornecedor_id: forn }] : [], lojas: [{ loja_id: lojas[0].id, minimo: min, maximo: max, atual }] });
    return p.id as string;
  };
  const f = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Reposição", razao_social: "Fornecedor Reposição Ltda", documento: "04221987000125", email: "forn@nitrous.test" });
  const forn = f.id as string;
  const lote = await novoProduto("Lote recebido", "1", "100", "5");
  const falta = await novoProduto("Produto em falta", "20", "40", "5", forn);
  const sits = await get("/situacoes-compra");
  const c = await post("/compras-produtos", { fornecedor_id: forn, data_emissao: hoje(), situacao_id: sits[0].id, itens: [{ item_id: lote, quantidade: "10", custo_unit: "5,00" }] });
  const compraId = c.id as string;

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // recebimento parcial pela gaveta
  const celular = perfil(info).celular;
  const enviarRecebimento = async () => {
    if (celular) {
      await page.getByTestId("conferir-itens").click();
      await expect(page.getByTestId("confirmar-recebimento")).not.toHaveAttribute("aria-disabled", "true");
    }
    await page.getByTestId("confirmar-recebimento").click();
  };
  await page.goto("/estoque/compras-produtos");
  await page.getByTestId("linha-compra").first().click();
  await page.getByTestId("receber-compra").click();
  await page.getByLabel("Quantidade recebida de Lote recebido").fill("4");
  await enviarRecebimento();
  await expect(page.getByTestId("recebimento-feito")).toContainText("Recebimento nº 1 registrado");
  await page.getByTestId("recebimento-fechar").click();
  await expect(page.getByTestId("recebimentos-da-compra")).toContainText("recebida em parte");
  expect(Number((await get(`/produtos/${lote}`)).lojas[0].atual)).toBe(9);
  await expect(page.getByRole("link", { name: "Editar", exact: true })).toHaveCount(0);

  // mais que o pedido é recusado com a mensagem do servidor
  await page.getByTestId("receber-compra").click();
  await page.getByLabel("Quantidade recebida de Lote recebido").fill("7");
  await enviarRecebimento();
  await expect(page.getByRole("alert").first()).toContainText("é possível receber no máximo 6");
  if (celular) {
    await page.getByTestId("recebimento-celular").getByRole("button", { name: "Mais ações", exact: true }).click();
    await page.getByRole("button", { name: "Receber o restante", exact: true }).click();
    const confirmarRestante = page.getByRole("button", { name: "Receber restante", exact: true });
    await expect(confirmarRestante).not.toHaveAttribute("aria-disabled", "true");
    await confirmarRestante.click();
  } else {
    await page.getByTestId("receber-restante").click();
  }
  await expect(page.getByTestId("recebimento-feito")).toContainText("Recebimento nº 2 registrado");
  await page.getByTestId("recebimento-fechar").click();
  expect(Number((await get(`/produtos/${lote}`)).lojas[0].atual)).toBe(15);
  expect((await get(`/compras-produtos/${compraId}`)).recebimento).toBe("recebida");

  // sugestão de compra: gera a compra em rascunho do fornecedor
  await page.goto("/estoque/compras-produtos");
  await page.getByTestId("sugestao-de-compra").click();
  await expect(page.getByTestId("sugestao-lista")).toContainText("Produto em falta");
  await page.getByTestId("gerar-compras-reposicao").click();
  await expect(page.getByTestId("sugestao-gerada")).toContainText("1 compra gerada em rascunho");
  const lista = await get("/compras-produtos?per_page=50");
  expect(lista.total).toBe(2);
  expect(Number((await get(`/produtos/${falta}`)).lojas[0].atual)).toBe(5); // rascunho não mexe no estoque
  await page.getByTestId("sugestao-fechar").click();
  await page.getByTestId("sugestao-de-compra").click();
  await expect(page.getByTestId("sugestao-vazia")).toBeVisible();
});
