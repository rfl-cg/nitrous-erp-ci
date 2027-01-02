import { hoje } from "./datas";
import { noCelular } from "./helpers/relatorios";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { medirLayout, type OpcoesLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// LX-14d: «Custo que subiu» e «Custo defasado». Roda no computador e nos perfis de toque (o que muda vem de `isMobile` e da
// largura, nada amarrado ao nome do perfil). «Atualizar custo» passa pela reavaliação da OE-21 e pede o motivo.

test("custo que subiu e custo defasado: atualizar o custo pela reavaliação", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "custos", empresa: "Custos Compras E2E", nome: "Dono Custos", base }, info);
  const toque = perfil(info).toque;
  const layout = async (o: OpcoesLayout = {}) => {
    const problemas = await medirLayout(page, o);
    expect(toque ? problemas : problemas.filter((x) => x.startsWith("rolagem"))).toEqual([]);
  };

  const loja = (await get("/lojas"))[0].id as string;
  const unidades = await get("/unidades");
  const produto = (nome: string, codigo: string, custo: string) =>
    post("/produtos", { nome, codigo, unidade_id: unidades[0].id, custo, despesas_acessorias: "0", valor_venda: "30,00", lojas: [{ loja_id: loja, atual: "5" }] });
  const detergente = await produto("Detergente Neutro 500 ml", "DET-014", "10,00");
  await produto("Brinde sem custo", "BRI-014", "0");
  const forn = await post("/fornecedores", {
    tipo_pessoa: "PJ", nome: "Distribuidora Custo", razao_social: "Distribuidora Custo LTDA", documento: "04221987000125", ie: "203887769", tipo_contribuinte: 1,
    email: "dist@nitrous.test", telefone: "(75) 3221-6181",
    enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "120", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }],
  });
  await post("/compras-produtos", { fornecedor_id: forn.id, data_emissao: hoje(), itens: [{ item_id: detergente.id, quantidade: "10", custo_unit: "15,00" }] }); // +50%

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // 1. Custo que subiu: a linha com o custo registrado, o da última compra e a alta
  await page.goto("/relatorios/estoque/custo-que-subiu");
  await expect(page.getByRole("heading", { level: 1, name: "Custo em alta" })).toBeVisible();
  const tabela = page.getByTestId("rel-tabela");
  await expect(tabela).toContainText("Detergente Neutro 500 ml");
  await expect(tabela).toContainText("R$ 10,00");
  await expect(tabela).toContainText("R$ 15,00");
  await expect(tabela).toContainText("+50,00%");
  await expect(page.getByTestId("rel-cartoes")).toContainText("Produtos com custo acima");
  await layout();
  // o limiar: 60% esconde o produto
  const abrirFiltro = async () => { if (noCelular(page)) await page.getByTestId("rel-busca").click(); };
  await abrirFiltro();
  await page.getByTestId("custos-filtro").fill("60");
  await page.getByRole("button", { name: "Gerar relatório" }).click();
  await expect(page.getByText("Nada a corrigir")).toBeVisible();
  await abrirFiltro();
  await page.getByRole("button", { name: "Limpar" }).click();
  await expect(tabela).toContainText("Detergente Neutro 500 ml");

  // 2. Atualizar custo: confirmação com motivo, pela reavaliação (histórico do produto)
  await page.getByTestId("custos-atualizar").first().click();
  const dialogo = page.getByRole("dialog", { name: "Atualizar custo" });
  await expect(dialogo).toContainText("R$ 10,00 → R$ 15,00");
  await dialogo.getByLabel("Motivo da atualização").fill("");
  await dialogo.getByTestId("custos-confirmar").click();
  await expect(dialogo.getByText("Informe o motivo.")).toBeVisible();
  await dialogo.getByLabel("Motivo da atualização").fill("Nota de compra nova");
  await layout({ formularios: true });
  await dialogo.getByTestId("custos-confirmar").click();
  await expect(page.getByText("Custo atualizado.")).toBeVisible();
  await expect(page.getByText("Nada a corrigir")).toBeVisible();
  const ficha = await get(`/custos-estoque/${detergente.id}?loja_id=${loja}`);
  expect(ficha.lojas[0].custo).toBe("15.0000");
  expect(ficha.historico[0].origem).toBe("reavaliacao");
  expect(ficha.historico[0].motivo).toBe("Nota de compra nova");

  // 3. Custo defasado: o produto sem custo aparece com o selo
  await page.goto("/relatorios/estoque/custo-defasado");
  await expect(page.getByRole("heading", { level: 1, name: "Custo defasado" })).toBeVisible();
  await expect(page.getByTestId("rel-tabela")).toContainText("Brinde sem custo");
  await expect(page.getByTestId("rel-tabela")).toContainText("Sem custo");
  await layout();
});
