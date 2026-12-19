import { expect, test } from "@playwright/test";
import { semEstouroEmTodas } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// R-06 — Clientes que mais compram, Curva ABC de produtos e de clientes, nos quatro perfis.

test("R-06 gera clientes que mais compram e a curva ABC (cartões, classes, gráfico, exportação)", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  try {
    const email = emailUnico("r06", test.info());
    await cadastrarEmpresa(page, "Relatório ABC", email, { nome: "Admin R06" });
    const { get, post } = await apiLogada(page.request, email);
    const me = await get("/auth/me");
    const loja = me.loja_atual.id;
    const ana = await post("/clientes", { tipo_pessoa: "PF", nome: "Ana R06", documento: "52998224725" });
    const beto = await post("/clientes", { tipo_pessoa: "PF", nome: "Beto R06", documento: "11144477735" });
    const arroz = await post("/produtos", { nome: "Arroz R06", custo: "10,00", valor_venda: "30,00", lojas: [{ loja_id: loja, atual: "50" }] });
    const feijao = await post("/produtos", { nome: "Feijão R06", custo: "5,00", valor_venda: "10,00", lojas: [{ loja_id: loja, atual: "50" }] });
    const situacoes = await get("/situacoes-pedido");
    const situacao = situacoes.find((x: { etapa: string; nome: string }) => x.etapa === "venda" && x.nome === "Concretizada");
    const hoje = hojeBR();
    await post("/vendas", { cliente_id: ana.id, data: hoje, situacao_id: situacao.id, itens: [{ item_id: arroz.id, quantidade: "8" }] });
    await post("/vendas", { cliente_id: beto.id, data: hoje, situacao_id: situacao.id, itens: [{ item_id: feijao.id, quantidade: "2" }] });

    // Hub de Vendas: os três cartões novos
    await page.goto("/relatorios/vendas");
    for (const id of ["clientes-que-mais-compram", "curva-abc-produtos", "curva-abc-clientes"]) await expect(page.getByTestId(`relatorio-${id}`)).toBeVisible();

    // Clientes que mais compram: Ana (8 × 30) antes de Beto (2 × 10)
    await page.getByTestId("relatorio-clientes-que-mais-compram").click();
    await expect(page.getByRole("heading", { name: "Clientes que mais compram", exact: true })).toBeVisible();
    const linhas = page.getByTestId("rel-tabela").locator("tbody tr");
    await expect(linhas.first()).toContainText("Ana R06");
    await expect(linhas.nth(1)).toContainText("Beto R06");

    // Curva ABC de produtos: cartões com anel, selo de classe e gráfico de Pareto
    await page.goto("/relatorios/vendas/curva-abc-produtos");
    await expect(page.getByRole("heading", { name: "Curva ABC de produtos", exact: true })).toBeVisible();
    await expect(page.getByTestId("rel-cartoes")).toContainText("Total");
    await expect(page.getByTestId("rel-anel").first()).toBeVisible();
    await expect(page.getByTestId("rel-tabela")).toContainText("Arroz R06");
    await expect(page.getByTestId("rel-classe").first()).toHaveText("A");
    await page.getByRole("tab", { name: "Gráfico" }).click();
    await expect(page.getByTestId("rel-grafico")).toBeVisible();
    await expect(page.getByTestId("rel-barra").first()).toBeVisible();
    await page.getByRole("tab", { name: "Tabela" }).click();
    await page.getByTestId("rel-exportar").click();
    const csv = page.waitForEvent("download");
    await page.getByTestId("rel-exportar-csv").click();
    expect((await csv).suggestedFilename()).toContain("curva-abc-produtos");

    // Curva ABC de clientes
    await page.goto("/relatorios/vendas/curva-abc-clientes");
    await expect(page.getByRole("heading", { name: "Curva ABC de clientes", exact: true })).toBeVisible();
    await expect(page.getByTestId("rel-tabela")).toContainText("Ana R06");
    await expect(page.getByTestId("rel-tabela")).toContainText("Beto R06");

    // Sem estouro horizontal em nenhuma largura, nos dois temas
    await semEstouroEmTodas(page);
  } finally {
    await page.close();
  }
});
