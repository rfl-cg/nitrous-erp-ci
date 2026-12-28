import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// YT-10: conferência cega no recebimento da compra. Contar sem ver o pedido, ler o código, anotar avaria, confirmar a contagem,
// ver as divergências e só então lançar o estoque. Roda no computador e em todos os perfis de toque.

test("recebimento às cegas: conta, confirma, vê a divergência e lança", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email, get, post, put } = await empresaPorApi(request, { prefixo: "cega", empresa: "Cega E2E", nome: "Dono Cega", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const produto = async (nome: string, barras: string) => {
    const p = await post("/produtos", { nome, unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", codigo_barras: barras, lojas: [{ loja_id: lojas[0].id, minimo: "0", maximo: "0", atual: "5" }] });
    return p.id as string;
  };
  const caneta = await produto("Caneta azul", "7891000100103");
  const lapis = await produto("Lápis preto", "7891000100110");
  const f = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Papelaria Cega", razao_social: "Papelaria Cega Ltda", documento: "04221987000125", email: "papel@nitrous.test" });
  const forn = f.id as string;
  const sits = await get("/situacoes-compra");
  await post("/compras-produtos", { fornecedor_id: forn, data_emissao: hoje(), situacao_id: sits[0].id, itens: [{ item_id: caneta, quantidade: "10", custo_unit: "5,00" }, { item_id: lapis, quantidade: "6", custo_unit: "2,00" }] });
  const cfg = await get("/estoque/configuracoes");
  await put("/estoque/configuracoes", { ...cfg, conferencia_cega_lojas: [lojas[0].id] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto("/estoque/compras-produtos");
  await page.getByTestId("linha-compra").first().click();
  await page.getByTestId("receber-compra").click();

  // a tela não mostra o pedido nem o atalho de receber tudo
  const modal = page.getByRole("dialog", { name: /Receber mercadoria/ });
  await expect(modal).toContainText("Conferência cega");
  await expect(modal).toContainText("Caneta azul");
  await expect(modal).not.toContainText(/pedido\s*10/i);
  await expect(modal).not.toContainText(/(falta|pendente)\s*10/i);
  await expect(page.getByTestId("receber-restante")).toHaveCount(0);
  await expect(page.getByRole("button", { name: /Receber tudo/ })).toHaveCount(0);

  // o leitor soma 1 por leitura; código fora da compra avisa
  const leitor = page.getByTestId("leitor-codigo");
  for (let i = 0; i < 4; i++) {
    await leitor.fill("7891000100103");
    await leitor.press("Enter");
  }
  await expect(page.getByTestId("contado-1")).toHaveValue("4");
  await leitor.fill("0000000000000");
  await leitor.press("Enter");
  await expect(page.getByText("não está entre os itens a receber")).toBeVisible();
  await page.getByLabel("Quantidade contada de Lápis preto").fill("6");
  await page.getByLabel("Avaria de Caneta azul").fill("2 canetas sem tampa");

  // sem rolagem lateral nos perfis de toque
  if (info.project.use.isMobile) {
    const largura = await modal.evaluate((el) => ({ sw: el.scrollWidth, cw: el.clientWidth }));
    expect(largura.sw).toBeLessThanOrEqual(largura.cw + 1);
  }

  // confirmar a contagem mostra a divergência e ainda não mexe no estoque
  await page.getByTestId("confirmar-contagem").click();
  await expect(page.getByTestId("divergencia-1")).toContainText(/Divergência\s*− 6/);
  await expect(page.getByTestId("divergencia-1")).toContainText("2 canetas sem tampa");
  await expect(page.getByTestId("divergencia-1")).toHaveAttribute("data-situacao", "falta");
  await expect(page.getByTestId("divergencia-2")).toHaveAttribute("data-situacao", "ok");
  expect(Number((await get(`/produtos/${caneta}`)).lojas[0].atual)).toBe(5);

  // recontar volta à contagem com o que foi digitado
  await page.getByTestId("recontar").click();
  await expect(page.getByTestId("contado-1")).toHaveValue("4");
  await page.getByTestId("confirmar-contagem").click();
  await page.getByTestId("lancar-contagem").click();
  await expect(page.getByTestId("recebimento-feito")).toContainText("Recebimento nº 1 registrado");
  await page.getByTestId("recebimento-fechar").click();
  expect(Number((await get(`/produtos/${caneta}`)).lojas[0].atual)).toBe(9);
  expect(Number((await get(`/produtos/${lapis}`)).lojas[0].atual)).toBe(11);
  await expect(page.getByTestId("recebimentos-da-compra")).toContainText("esperado 10");
  await expect(page.getByTestId("recebimentos-da-compra")).toContainText("avaria: 2 canetas sem tampa");
});
