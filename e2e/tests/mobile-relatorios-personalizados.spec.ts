import { competenciaAtual, diaDoMes, mesAbrev, somarDias, somarMeses } from "./datas";
import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral, aplicarTema } from "./helpers/layout";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { abrirPaginaVigiada } from "./helpers/erros-pagina";
import { TEMPO } from "./helpers/tempos";
import { noCelular, parteDoMontador } from "./helpers/relatorios";

// R-14 — relatórios personalizados: monta sobre «Contas a receber», agrupa, soma, cria uma fórmula, vira meses em colunas,
// salva, reabre, exporta e confere que o resultado cabe na tela em qualquer perfil (desktop e os de toque).

test("R-14: relatório personalizado do começo ao fim", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { page, erros } = await abrirPaginaVigiada(browser);
  // espia o diálogo de impressão do navegador
  await page.addInitScript(() => {
    (window as unknown as { __impressoes: number }).__impressoes = 0;
    window.print = () => {
      (window as unknown as { __impressoes: number }).__impressoes++;
    };
  });
  try {
    const run = `${Date.now()}-${Math.random().toString(36).slice(2)}`;
    const email = `pers.${run}@nitrous.test`;
    await cadastrarEmpresa(page, `Personalizados ${run}`, email, { nome: "Admin Pers", tempoTitulo: 60_000 });

    // dados: três contas a receber, A e C vencidas no mês anterior e B recebida no mês atual (dois grupos de situação em qualquer dia do mês)
    const { get, post } = await apiLogada(page.request, email);
    const conta = await contaBancaria({ get });
    const forma = await formaDePagamento({ get }, "boleto");
    const receita = await planoDeContas({ get }, "receita");
    const mesAnterior = somarMeses(competenciaAtual(), -1);
    const base = { competencia: mesAnterior, forma_pagamento_id: forma, conta_bancaria_id: conta, plano_conta_id: receita };
    await post("/financeiro/contas-a-receber", { ...base, vencimento: somarDias(mesAnterior, 9), descricao: "Venda A", valor: "400,00" });
    const paga = await post("/financeiro/contas-a-receber", { ...base, vencimento: diaDoMes(10), descricao: "Venda B", valor: "100,00" });
    await post("/financeiro/contas-a-receber", { ...base, vencimento: somarDias(mesAnterior, 19), descricao: "Venda C", valor: "250,00" });
    await post(`/financeiro/contas-a-receber/${paga.id}/baixas`, {});

    // o hub mostra o grupo Personalizados e o atalho para criar
    await page.goto("/relatorios");
    await expect(page.getByTestId("hub-novo-personalizado")).toBeVisible({ timeout: 60_000 });
    await page.getByTestId("hub-novo-personalizado").click();
    await expect(page.getByTestId("personalizado-fontes")).toBeVisible();
    await expect(page.getByTestId("fonte-continuar")).toBeDisabled();
    await page.getByTestId("fonte-contas-a-receber").click();
    await page.getByTestId("fonte-continuar").click();

    // período fixo cobrindo os três vencimentos
    await parteDoMontador(page, "filtros");
    await page.getByTestId("pers-periodo").selectOption("fixo");
    await page.getByTestId("pers-de").fill(mesAnterior);
    await page.getByTestId("pers-ate").fill(somarDias(somarMeses(competenciaAtual(), 2), -1));
    await parteDoMontador(page, "campos");
    for (const id of ["vencimento", "situacao", "valor"]) {
      const caixa = page.getByTestId(`pcampo-${id}`);
      if (!(await caixa.isChecked())) await caixa.check();
    }
    await parteDoMontador(page, "resultado");
    const tabela = page.getByTestId("pers-tabela");
    await expect(tabela).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId("pers-total-linhas")).toHaveText("3 linhas");
    await semRolagemLateral(page, { referencia: "janela", repetir: true });

    // agrupa por situação, com total geral, e soma o valor
    await parteDoMontador(page, "agrupar");
    await page.getByTestId("pers-agrupar-1").selectOption("situacao");
    await page.getByTestId("pers-total").check();
    await expect(page.getByTestId("pers-total-linhas")).toHaveText("2 linhas", { timeout: 30_000 });
    await expect(tabela.locator("tr.tot")).toContainText("750,00");
    await expect(tabela.locator("tr", { hasText: "Confirmado" })).toContainText("100,00");

    // fórmula: metade do valor (a coluna calculada entra na tabela, no total e no arquivo)
    await page.getByTestId("pers-formulas-titulo").click();
    await page.getByTestId("pers-nova-formula").click();
    await page.getByTestId("pformula-f1").getByLabel("Nome da coluna calculada").fill("Metade");
    await page.getByTestId("pformula-expr").fill("[valor]/2");
    await expect(tabela.locator("tr.tot")).toContainText("375,00", { timeout: 30_000 });
    await expect(page.getByTestId("pers-tabela")).toContainText("Metade");
    // uma fórmula inválida mostra o motivo sem derrubar a tela
    await page.getByTestId("pformula-expr").fill("1; DROP TABLE x");
    await expect(page.getByTestId("pers-erro")).toBeVisible({ timeout: 30_000 });
    await page.getByTestId("pformula-expr").fill("[valor]/2");
    await expect(tabela.locator("tr.tot")).toContainText("375,00", { timeout: 30_000 });

    // gráfico pelo primeiro agrupamento
    await parteDoMontador(page, "resultado");
    await page.getByRole("tab", { name: /Gráfico/ }).click();
    await expect(page.getByTestId("pers-grafico")).toBeVisible();
    await semRolagemLateral(page, { referencia: "janela", repetir: true });
    await page.getByRole("tab", { name: /Tabela/ }).click();

    // meses como colunas
    await parteDoMontador(page, "agrupar");
    await page.getByTestId("pers-pivot").check();
    await expect(page.getByTestId("pers-tabela")).toContainText(mesAbrev(mesAnterior), { timeout: 30_000 });
    await expect(page.getByTestId("pers-tabela")).toContainText(mesAbrev(competenciaAtual()));
    await expect(tabela.locator("tr", { hasText: "Confirmado" })).toContainText("100,00");
    await semRolagemLateral(page, { referencia: "janela", repetir: true });

    // salva compartilhando com todos e confere a lista
    await parteDoMontador(page, "resultado");
    await page.getByTestId("pers-salvar").click();
    await page.getByTestId("pers-nome").fill(`A receber por mês ${run.slice(-6)}`);
    await page.getByTestId("pers-vis-todos").check();
    await page.getByTestId("pers-salvar-confirmar").click();
    await expect(page.getByTestId("personalizado-titulo")).toContainText("A receber por mês", { timeout: 30_000 });
    await page.goto("/relatorios/personalizados");
    await expect(page.getByTestId("personalizados-lista")).toContainText("A receber por mês");
    await expect(page.getByTestId("personalizados-lista")).toContainText("Todos com acesso");
    await semRolagemLateral(page, { referencia: "janela", repetir: true });

    // reabre pelo cartão: o layout volta como foi salvo
    await page.getByRole("link", { name: /A receber por mês/ }).click();
    await expect(page.getByTestId("pers-tabela")).toContainText(mesAbrev(mesAnterior), { timeout: 30_000 });
    await parteDoMontador(page, "agrupar");
    await expect(page.getByTestId("pers-pivot")).toBeChecked();
    await parteDoMontador(page, "resultado");

    // exportar (CSV) e imprimir
    const download = page.waitForEvent("download");
    await page.getByTestId("pers-exportar").click();
    await page.getByTestId("pers-exportar-csv").click();
    expect((await download).suggestedFilename()).toMatch(/^relatorio-personalizado-a-receber-por-mes.*\.csv$/);
    if (noCelular(page)) await page.getByTestId("pers-mais").click();
    await page.getByTestId("pers-imprimir").click();
    expect(await page.evaluate(() => (window as unknown as { __impressoes: number }).__impressoes)).toBe(1);

    // duplicar pelo menu do cartão e excluir a cópia
    await page.goto("/relatorios/personalizados");
    await page.getByTestId("personalizado-menu").first().click();
    await page.getByTestId("personalizado-duplicar").click();
    await expect(page.getByTestId("personalizado-titulo")).toContainText("(cópia)", { timeout: 30_000 });
    await page.goto("/relatorios/personalizados");
    const copia = page.locator("[data-testid^=personalizado-]", { hasText: "(cópia)" }).first();
    await copia.getByTestId("personalizado-menu").click();
    await page.getByTestId("personalizado-excluir").click();
    await page.getByRole("button", { name: "Excluir", exact: true }).click();
    await expect(page.getByTestId("personalizados-lista")).not.toContainText("(cópia)");

    // layout nos dois temas
    for (const tema of ["light", "dark"]) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page, { referencia: "janela", repetir: true });
    }
    await page.getByRole("link", { name: /A receber por mês/ }).click();
    await expect(page.getByTestId("pers-tabela")).toBeVisible({ timeout: 30_000 });
    if (testInfo.project.use.hasTouch) await verificaLayout(page);
    await page.screenshot({ path: testInfo.outputPath("personalizado.png"), fullPage: true });
    expect(erros).toEqual([]);
  } finally {
    await page.close();
  }
});
