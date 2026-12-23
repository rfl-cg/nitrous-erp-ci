import { expect, test } from "@playwright/test";
import { LARGURAS_COMPLETAS, semEstouroEmTodas } from "./helpers/layout";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// EST-05 — relatório Estoque com «Posição em»: saldo e valor numa data passada, nos perfis de computador e de toque.

test("EST-05 posição do estoque numa data passada (cartões, tabela, sem estouro)", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  try {
    const email = emailUnico("est05", test.info());
    await cadastrarEmpresa(page, "Estoque em Data", email, { nome: "Admin EST05" });
    const { get, post } = await apiLogada(page.request, email);
    const me = await get("/auth/me");
    const arroz = await post("/produtos", { nome: "Arroz EST05", custo: "10,00", lojas: [{ loja_id: me.loja_atual.id, minimo: "5", atual: "8" }] });
    await post("/ajustes-estoque", { tipo: "saida", itens: [{ item_id: arroz.id, quantidade: "3" }] });

    // hoje: saldo atual (8 − 3), sem aviso
    await page.goto("/relatorios/estoque/estoque");
    await expect(page.getByTestId("rel-tabela")).toContainText("Arroz EST05");
    await expect(page.getByTestId("rel-cartoes")).toContainText("unidades em estoque");
    await expect(page.getByTestId("rel-aviso")).toHaveCount(0);

    // Saldos passados diferentes de zero e o aviso de divergência ficam no teste Go (linhas com data retroativa); aqui, só o fluxo da tela.
    // numa data passada, antes de o produto existir
    await page.getByTestId("rel-busca").click();
    await page.getByTestId("filtro-posicao_em").fill("2020-01-01");
    await page.getByTestId("rel-gerar").click();
    await expect(page.getByTestId("rel-cartoes")).toContainText("em 01/01/2020");
    // o produto foi criado hoje: não existia nessa data (sem linhas, a tabela dá lugar ao aviso de vazio)
    await expect(page.getByTestId("rel-tabela").getByText("Arroz EST05")).toHaveCount(0);
    await expect(page.getByTestId("rel-aviso")).toHaveCount(0);

    // a mesma consulta pela API: nenhum produto na data antiga e 5 hoje
    const antiga = await get("/relatorios/estoque?posicao_em=2020-01-01&colunas=nome,estoque");
    expect(antiga.total).toBe(0);
    const atual = await get("/relatorios/estoque?colunas=nome,estoque");
    expect(atual.blocos[0].linhas[0]).toEqual(["Arroz EST05", "5"]);

    // sem estouro horizontal nas larguras e temas
    await semEstouroEmTodas(page, { larguras: LARGURAS_COMPLETAS });
  } finally {
    await page.close();
  }
});
