import { expect, test } from "@playwright/test";
import { semRolagemLateral, emTodasAsLarguras } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { botaoImprimir } from "./helpers/relatorios";

// R-03 — Produtos vendidos, Itens vendidos (por cliente / por venda) e Serviços prestados, nos quatro perfis.

test("R-03 gera produtos, itens (agrupa por cliente e por venda) e serviços, e exporta", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  await page.addInitScript(() => {
    (window as unknown as { __impressoes: number }).__impressoes = 0;
    window.print = () => {
      (window as unknown as { __impressoes: number }).__impressoes++;
    };
  });
  try {
    const email = emailUnico("r03", test.info());
    await cadastrarEmpresa(page, "Relatório Itens", email, { nome: "Admin R03" });
    const { get, post } = await apiLogada(page.request, email);
    const me = await get("/auth/me");
    const loja = me.loja_atual.id;
    const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente R03", documento: "52998224725" });
    const cliente2 = await post("/clientes", { tipo_pessoa: "PF", nome: "Consumidor R03", documento: "11144477735" });
    const arroz = await post("/produtos", { nome: "Arroz R03", custo: "10,00", lojas: [{ loja_id: loja, atual: "20" }] });
    const servico = await post("/servicos", { nome: "Instalação R03", custo: "60", valor_venda: "100", lojas: [{ loja_id: loja }] });
    const situacoes = await get("/situacoes-pedido");
    const situacao = situacoes.find((x: { etapa: string; nome: string }) => x.etapa === "venda" && x.nome === "Concretizada");
    const hoje = hojeBR();
    await post("/vendas", { cliente_id: cliente.id, data: hoje, situacao_id: situacao.id, itens: [{ item_id: arroz.id, quantidade: "3" }, { item_id: servico.id, quantidade: "1" }] });
    await post("/vendas", { cliente_id: cliente2.id, data: hoje, situacao_id: situacao.id, itens: [{ item_id: arroz.id, quantidade: "2" }] });

    // Hub de Vendas: os três cartões novos
    await page.goto("/relatorios/vendas");
    for (const id of ["produtos-vendidos", "itens-vendidos", "servicos-prestados"]) await expect(page.getByTestId(`relatorio-${id}`)).toBeVisible();

    // Produtos vendidos: 5 unidades de arroz, com cartões
    await page.getByTestId("relatorio-produtos-vendidos").click();
    await expect(page.getByRole("heading", { name: "Produtos vendidos", exact: true })).toBeVisible();
    await expect(page.getByTestId("rel-cartoes")).toContainText("Quantidade");
    await expect(page.getByTestId("rel-cartoes")).toContainText("Lucro");
    await expect(page.getByTestId("rel-tabela")).toContainText("Arroz R03");
    await expect(page.getByTestId("rel-tabela")).not.toContainText("Instalação R03");
    await page.getByTestId("rel-busca").click();
    await expect(page.getByTestId("filtro-grupo_id")).toBeVisible();
    await expect(page.getByTestId("filtro-fornecedor_id")).toBeVisible();
    await page.getByTestId("rel-busca").click();
    await page.getByTestId("rel-exportar").click();
    const csv = page.waitForEvent("download");
    await page.getByTestId("rel-exportar-csv").click();
    expect((await csv).suggestedFilename()).toContain("relatorio-produtos-vendidos");

    // Serviços prestados
    await page.goto("/relatorios/vendas/servicos-prestados");
    await expect(page.getByRole("heading", { name: "Serviços prestados", exact: true })).toBeVisible();
    await expect(page.getByTestId("rel-tabela")).toContainText("Instalação R03");
    await expect(page.getByTestId("rel-tabela")).not.toContainText("Arroz R03");

    // Itens vendidos: por cliente (padrão) e por venda
    await page.goto("/relatorios/vendas/itens-vendidos");
    await expect(page.getByRole("heading", { name: "Itens vendidos", exact: true })).toBeVisible();
    await expect(page.getByTestId("rel-agrupar")).toContainText("Por cliente");
    const grupos = page.getByTestId("rel-grupo");
    await expect(grupos).toHaveCount(2);
    await expect(grupos.nth(0)).toContainText("Cliente R03");
    await expect(grupos.nth(1)).toContainText("Consumidor");
    await expect(grupos.nth(0)).toContainText("2 itens");
    await grupos.nth(0).locator("summary").click();
    await expect(grupos.nth(0).locator("table")).toContainText("Arroz R03");
    await page.getByTestId("rel-expandir").click();
    await expect(grupos.nth(1).locator("table")).toContainText("Arroz R03");
    await page.getByTestId("rel-agrupar").click();
    await expect(page.getByTestId("rel-agrupar")).toContainText("Por venda");
    await expect(grupos).toHaveCount(2);
    await expect(grupos.nth(0)).toContainText("Venda");
    await expect(page.getByTestId("rel-grupos")).toContainText("Consumidor");
    await (await botaoImprimir(page)).click();
    await expect.poll(async () => page.evaluate(() => (window as unknown as { __impressoes: number }).__impressoes)).toBe(1);
    await page.getByTestId("rel-exportar").click();
    const arquivo = page.waitForEvent("download");
    await page.getByTestId("rel-exportar-csv").click();
    expect((await arquivo).suggestedFilename()).toContain("relatorio-itens-vendidos");

    // Sem estouro horizontal em nenhuma largura, nos dois temas
    await emTodasAsLarguras(page, async ({ width, tema }) => {
      await semRolagemLateral(page, { referencia: "janela", repetir: true, mensagem: `Estouro horizontal em ${width}px / ${tema}` });
      await page.screenshot({ path: test.info().outputPath(`r03-${test.info().project.name}-${width}-${tema}.png`), fullPage: true });
    });
  } finally {
    await page.close();
  }
});
