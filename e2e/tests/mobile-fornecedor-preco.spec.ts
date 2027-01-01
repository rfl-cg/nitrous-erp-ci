import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// FOR-01: preço do fornecedor com vigência, desconto e histórico na ficha do produto, e o melhor preço na sugestão de compra.
// Roda no computador e nos perfis de toque (celular, celular pequeno, tablet): sem rolagem lateral e alvos de 44 px no toque.

test("preço do fornecedor: vigência, desconto, histórico e melhor preço na sugestão de compra", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque: touch, celular } = perfil(info);
  const api = await empresaPorApi(request, { prefixo: "forn.preco", empresa: "Preço Fornecedor E2E", nome: "Dono Preço", base: base }, info);
  const lojas = await api.get("/lojas");
  const unidades = await api.get("/unidades");
  const un = unidades.find((u: { sigla: string }) => u.sigla === "UN") ?? unidades[0];
  const barato = await api.post("/fornecedores", { tipo_pessoa: "PJ", nome: "Atacado Barato", razao_social: "Atacado Barato Ltda", documento: "04221987000125", email: "barato@nitrous.test" });
  const caro = await api.post("/fornecedores", { tipo_pessoa: "PJ", nome: "Distribuidora Cara", razao_social: "Distribuidora Cara Ltda", documento: "11222333000181", email: "cara@nitrous.test" });
  const produto = await api.post("/produtos", {
    nome: "Detergente Neutro 500 ml",
    unidade_id: un.id,
    custo: "2,00",
    despesas_acessorias: "0",
    lojas: [{ loja_id: lojas[0].id, minimo: "20", maximo: "60", atual: "2" }],
    fornecedores: [{ fornecedor_id: caro.id, preco: "4,00", prazo_dias: 3 }],
  });
  // o fornecedor barato nasce pela API de preço (vigente desde sempre, 10% de desconto: líquido 3,15 contra 4,00)
  await api.put(`/produtos/${produto.id}/precos-fornecedor/${barato.id}`, { preco: "3,50", desconto_pct: "10" });
  // a Distribuidora (padrão é o Atacado, primeiro por nome) ganha vigência: sem vigência nem desconto ela não tiraria o lugar do padrão
  // (regra 11 do FOR-01, PENDENCIAS) e não viraria o melhor preço quando o do Atacado vencer
  await api.put(`/produtos/${produto.id}/precos-fornecedor/${caro.id}`, { preco: "4,00", valido_de: "2020-01-01" });

  await entrar(page, api.email, { exato: true, titulo: "Dono" });

  // ---- ficha: aba Fornecedores com a tabela de preços ----
  await page.goto(`/itens/produtos/${produto.id}`);
  if (celular) await page.locator("summary", { hasText: "Fornecedores" }).click();
  else await page.getByRole("tab", { name: /Fornecedores/ }).click();
  const secao = page.getByTestId("precos-fornecedor");
  await expect(secao).toBeVisible();
  const linhas = secao.getByTestId("pf-linha");
  await expect(linhas).toHaveCount(2);
  const linhaBarato = linhas.filter({ hasText: "Atacado Barato" });
  await expect(linhaBarato).toHaveAttribute("data-melhor", "1");
  await expect(linhaBarato).toContainText("Melhor preço");
  await expect(linhaBarato).toContainText("3,15");
  await expect(linhas.filter({ hasText: "Distribuidora Cara" })).toHaveAttribute("data-melhor", "0");
  if (touch) await semRolagemLateral(page, { referencia: "dispositivo" });
  await verificaLayout(page, { minimo: touch ? 44 : 0 });

  // ---- editar: a vigência do barato venceu ontem; o melhor preço passa para o outro ----
  await linhaBarato.getByTestId("pf-editar").click();
  const dlg = page.getByRole("dialog", { name: /Preço em Atacado Barato/ });
  await expect(dlg).toBeVisible();
  await dlg.getByLabel("Válido até").fill("2020-01-31");
  await dlg.getByTestId("pf-salvar").click();
  await expect(dlg).toBeHidden();
  await expect(linhaBarato).toHaveAttribute("data-situacao", "vencido");
  await expect(linhaBarato).toHaveAttribute("data-melhor", "0");
  await expect(linhas.filter({ hasText: "Distribuidora Cara" })).toHaveAttribute("data-melhor", "1");
  // erro de campo vindo do servidor: fim antes do início
  await linhaBarato.getByTestId("pf-editar").click();
  await dlg.getByLabel("Vigente desde").fill("2021-01-01");
  await dlg.getByTestId("pf-salvar").click();
  await expect(dlg.getByText(/não pode ser antes do início/)).toBeVisible();
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  await dlg.getByLabel("Válido até").fill("");
  await dlg.getByLabel("Vigente desde").fill("");
  await dlg.getByTestId("pf-salvar").click();
  await expect(dlg).toBeHidden();
  await expect(linhaBarato).toHaveAttribute("data-melhor", "1");

  // histórico: cada mudança guardou valor antigo e novo
  const hist = secao.getByTestId("pf-historico");
  await hist.locator("summary").click();
  await expect(hist.locator("li").first()).toContainText("Atacado Barato");
  expect((await api.get(`/produtos/${produto.id}/precos-fornecedor`)).historico.length).toBeGreaterThanOrEqual(3);

  // ---- sugestão de compra: o fornecedor de melhor preço e o motivo ----
  await page.goto("/estoque/compras-produtos");
  await page.getByTestId("sugestao-de-compra").click();
  const lista = page.getByTestId("sugestao-lista");
  await expect(lista).toContainText("Detergente Neutro 500 ml");
  await expect(lista).toContainText("Atacado Barato");
  await expect(page.getByTestId("repos-motivo-fornecedor").first()).toContainText("Melhor preço vigente: R$ 3,15 em Atacado Barato");
  if (touch) await semRolagemLateral(page, { referencia: "dispositivo" });
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
});
