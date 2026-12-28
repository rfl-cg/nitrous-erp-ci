import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { formaDePagamento, contaBancaria } from "./helpers/financeiro-api";
import { emTodasAsLarguras, semEstouroEmTodas, semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";
import { hoje as hojeBrasilia, somarMeses } from "./datas";

// LX-14e — análise de despesas (Pareto, recorrentes, fora do padrão) em Relatórios › Financeiro, sem rolagem lateral.

test("LX-14e abre as três análises de despesas", async ({ browser, isMobile }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  try {
    const email = emailUnico("lx14e", test.info());
    await cadastrarEmpresa(page, "Despesas LX14e", email, { nome: "Admin Despesas" });
    const api = await apiLogada(page.request, email);
    const { get, post } = api;
    const conta = await contaBancaria(api);
    const forma = await formaDePagamento(api, "boleto");
    const planos = await get("/financeiro/plano-contas");
    const plano = (codigo: string) => planos.find((p: { codigo: string }) => p.codigo === codigo).id;
    const fornecedor = async (nome: string) => (await post("/fornecedores", { tipo_pessoa: "PJ", nome })).id;
    const imob = await fornecedor("Imobiliária E2E");
    const material = await fornecedor("Material E2E");
    // data-real: as recorrentes olham os 6 meses até o «hoje» do servidor (relógio dele, Brasília); o preparo é relativo a ele, pela API
    const hoje = hojeBrasilia();
    // k meses atrás, no dia 10 (ou hoje, quando k = 0): a despesa entra pela data da baixa (base caixa, o padrão)
    const dataMes = (k: number) => (k === 0 ? hoje : somarMeses(`${hoje.slice(0, 7)}-10`, -k));
    const paga = async (descricao: string, valor: string, quando: string, planoId: string, pessoaId: string) => {
      const l = await post("/financeiro/contas-a-pagar", { descricao, valor, competencia: quando, vencimento: quando, forma_pagamento_id: forma, conta_bancaria_id: conta, plano_conta_id: planoId, pessoa_id: pessoaId });
      await post(`/financeiro/contas-a-pagar/${l.id}/baixas`, { data: quando });
    };
    for (let k = 0; k <= 5; k++) await paga(`Aluguel ${k}`, "1.000,00", dataMes(k), plano("1.1.1"), imob); // recorrente: 6 meses
    for (let k = 1; k <= 8; k++) await paga(`Material ${k}`, "100,00", dataMes(k), plano("1.1.2"), material); // o padrão da conta
    await paga("Compra grande de material", "1.500,00", hoje, plano("1.1.2"), material); // fora do padrão, no mês atual

    // Pareto: gráfico com barras e cartões
    await page.goto("/relatorios/financeiro/despesas-pareto");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Pareto");
    await expect(page.getByTestId("rel-grafico")).toHaveCount(0); // a vista começa na tabela
    await page.getByRole("tab", { name: "Gráfico" }).click();
    await expect(page.getByTestId("rel-grafico")).toBeVisible();
    await expect(page.getByTestId("rel-barra").first()).toBeVisible();
    // recorrentes: o aluguel aparece com a média mensal; o material de 100 também (8 meses); a compra grande não
    await page.goto("/relatorios/financeiro/despesas-recorrentes");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("recorrentes");
    const aluguel = page.getByRole("row").filter({ hasText: "Imobiliária E2E" });
    await expect(aluguel).toBeVisible();
    await expect(aluguel).toContainText("1.000,00");
    await expect(page.getByRole("row").filter({ hasText: "Material E2E" })).toContainText("100,00");
    // fora do padrão: só a compra grande, com a média dos outros lançamentos
    await page.goto("/relatorios/financeiro/despesas-fora-do-padrao");
    await expect(page.getByRole("heading", { level: 1 })).toContainText("fora do padrão");
    const fora = page.getByRole("row").filter({ hasText: "Compra grande de material" });
    await expect(fora).toBeVisible();
    await expect(fora).toContainText("1.500,00");
    await expect(page.getByRole("row").filter({ hasText: "Aluguel" })).toHaveCount(0);

    // widget do Painel (layout padrão só com ele), no tamanho da janela do perfil
    await post("/painel/layouts", { nome: "Despesas E2E", padrao: true, itens: [{ uid: "wdesp", tipo: "despesas_recorrentes", tamanho: "M", opcoes: {} }] });
    await page.goto("/painel");
    const w = page.locator('.pn-w[data-tipo="despesas_recorrentes"]');
    await expect(w).toBeVisible();
    await expect(w).toContainText("Imobiliária E2E");
    await expect(w).toContainText("despesa fora do padrão");
    const larguras = isMobile ? [390, 360] : [1920, 1366, 1180, 1024, 820];
    await emTodasAsLarguras(page, async ({ width, tema }) => {
      await expect(w).toBeVisible();
      await semRolagemLateral(page, { repetir: true, mensagem: `Estouro horizontal em ${width}px / ${tema}` });
    }, { larguras });
    await page.goto("/relatorios/financeiro/despesas-pareto");
    await semEstouroEmTodas(page, { larguras, temas: ["light"] });
  } finally {
    await page.close();
  }
});
