import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { medirLayout, type OpcoesLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { hoje, somarDias } from "./datas";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { abrirRegistro } from "./helpers/cadastro";

// FOR-02: aba «Desempenho» na ficha do fornecedor (prazo, entrega, preço, devoluções e nota) e a coluna «Nota» da lista.
// Roda no computador e nos perfis de toque; o que muda vem de `isMobile` e da largura, não do nome do perfil.

test("desempenho do fornecedor: nota, preço em alta e coluna Nota na lista", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "desempenho", empresa: "Desempenho E2E", nome: "Dono Desempenho", base }, info);
  const toque = perfil(info).toque;
  const layout = async (o: OpcoesLayout = {}) => {
    const problemas = await medirLayout(page, o);
    expect(toque ? problemas : problemas.filter((x) => x.startsWith("rolagem"))).toEqual([]);
  };

  // preparo pela API: um fornecedor com duas compras do mesmo produto, a segunda 20 % mais cara
  const loja = (await get("/lojas"))[0].id as string;
  const unidades = await get("/unidades");
  const item = await post("/produtos", { nome: "Detergente Desempenho", codigo: "DES-001", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "20,00", lojas: [{ loja_id: loja, atual: "0" }] });
  const forn = await post("/fornecedores", {
    tipo_pessoa: "PJ", nome: "Distribuidora Nota", razao_social: "Distribuidora Nota LTDA", documento: "04221987000125", ie: "203887769", tipo_contribuinte: 1,
    email: "nota@nitrous.test", telefone: "(75) 3221-6181",
    enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "120", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }],
  });
  await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Sem Compras Ltda", documento: "11222333000181", ie: "", tipo_contribuinte: 9, email: "sem@nitrous.test", enderecos: [{ cep: "44001-000", logradouro: "Rua A", numero: "1", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }] });
  const sits = await get("/situacoes-compra");
  const lanca = sits.find((s: { lancamento: string }) => s.lancamento === "estoque_financeiro");
  const comprar = (dias: number, custo: string, total: string) =>
    post("/compras-produtos", {
      fornecedor_id: forn.id, data_emissao: somarDias(hoje(), -dias), situacao_id: lanca.id,
      itens: [{ item_id: item.id, quantidade: "10", custo_unit: custo }],
      forma_pagamento: "avista", parcelas: [{ vencimento: somarDias(hoje(), 30), valor: total, forma: "pix" }],
    });
  await comprar(20, "5,00", "50");
  await comprar(5, "6,00", "60");

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // 1. a aba da ficha: nota, os quatro cartões, os pesos fixos e a piora do custo
  await page.goto(`/cadastros/fornecedores/${forn.id}`);
  await abrirRegistro(page, "Desempenho", "desempenho");
  const ficha = page.getByTestId("desempenho-fornecedor");
  await expect(ficha).toBeVisible();
  await expect(ficha.getByTestId("desempenho-nota")).toContainText("/ 10");
  await expect(ficha).toContainText("2 compras no período");
  const pesos = ficha.getByTestId("desempenho-pesos");
  await expect(pesos).toContainText("40 %");
  await expect(pesos).toContainText("30 %");
  await expect(pesos).toContainText("20 %");
  await expect(pesos).toContainText("10 %");
  const piores = ficha.getByTestId("desempenho-piores");
  await expect(piores).toContainText("Detergente Desempenho");
  await expect(piores).toContainText("+20,0 %");
  await layout();

  // 2. a janela de 6 meses também cobre as duas compras
  await ficha.getByTestId("desempenho-6").click();
  await expect(ficha.getByTestId("desempenho-6")).toHaveAttribute("aria-pressed", "true");
  await expect(ficha).toContainText("2 compras no período");
  await layout();

  // 3. fornecedor sem compras: «sem dados», nunca nota zero
  const lista = await get("/fornecedores?q=Sem%20Compras");
  await page.goto(`/cadastros/fornecedores/${lista.items[0].id}`);
  await abrirRegistro(page, "Desempenho", "desempenho");
  await expect(page.getByText("Sem dados para avaliar")).toBeVisible();
  await expect(page.getByTestId("desempenho-nota")).toHaveCount(0);

  // 4. a lista de fornecedores ganha a coluna «Nota», ordenável
  await page.goto("/cadastros/fornecedores");
  await expect(page.getByText("Distribuidora Nota").first()).toBeVisible();
  await expect(page.getByText("Sem dados").first()).toBeVisible();
  if (!toque) {
    const cab = page.getByRole("columnheader", { name: /Nota/ });
    await expect(cab).toBeVisible();
    await cab.click();
    await cab.click();
    const linhas = page.locator("tbody tr");
    await expect(linhas.first()).toContainText("Distribuidora Nota"); // com nota antes de «Sem dados»
  }
  await layout();
});
