import { competenciaAtual, diaDoMes } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral, aplicarTema } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { escolherDaLista } from "./helpers/listas";

// FIN-08: orçamento de despesas. A grade categoria × mês vira um cartão por categoria abaixo de 1100 px (sem rolagem lateral);
// a conta a pagar mostra a faixa «já gasto X de Y» e, em «parar», pede o motivo da exceção.
test("orçamento de despesas: grade, faixa na conta a pagar e exceção, sem rolagem lateral", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const p = perfil(info);
  const email = emailUnico("f8", info);
  await cadastrarEmpresa(page, "Orçamento F8", email, { nome: "Admin F8" });
  const api = await apiLogada(page.request, email);
  const aluguel = await planoDeContas(api, "despesa");
  const base = { competencia: competenciaAtual(), forma_pagamento_id: await formaDePagamento(api, "boleto"), conta_bancaria_id: await contaBancaria(api), vencimento: diaDoMes(28) };
  await api.post("/financeiro/contas-a-pagar", { ...base, descricao: "Aluguel F8", valor: "1.000,00", plano_conta_id: aluguel });

  const ano = Number(competenciaAtual().slice(0, 4));
  const mes = Number(competenciaAtual().slice(5, 7));
  const meses = Array(12).fill(0);
  meses[mes - 1] = 150000;
  await api.put("/financeiro/orcamento-despesas", { ano, categoria_id: aluguel, acao: "avisar", meses_centavos: meses });

  // a grade: uma linha (computador), cartão (tablet) ou lista com folha por categoria (celular, CEL-14B), sem rolagem lateral
  await page.goto("/financeiro/orcamento");
  await expect(page.getByRole("heading", { level: 1, name: "Orçamento de despesas" })).toBeVisible();
  const linha = page.getByTestId("orc-linha-1.1.1");
  await expect(linha).toBeVisible();
  await expect(linha).toContainText("real. 1.000,00");
  if (p.celular) {
    await expect(linha).toContainText("1.500,00");
    await verificaLayout(page, { minimo: 44 });
    for (const tema of ["light", "dark"]) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page, { referencia: "janela", repetir: true });
    }
    await aplicarTema(page, "light");
    await linha.getByRole("button").click();
    await expect(page.getByTestId(`orc-1.1.1-${mes}`)).toHaveValue("1.500,00");
    await verificaLayout(page, { minimo: 44, formularios: true });
    await page.getByTestId(`orc-1.1.1-${mes}`).fill("1.200,00");
    await page.getByTestId("orc-acao-1.1.1").selectOption("parar");
    await page.getByTestId("orc-salvar").click();
    await expect(page.getByText("Orçamento salvo")).toBeVisible();
    await expect(linha).toContainText("1.200,00");
  } else {
    await expect(page.getByTestId(`orc-1.1.1-${mes}`)).toHaveValue("1.500,00");
    if (p.largura <= 1100) await expect(page.locator(".orc-cab")).toBeHidden();
    else await expect(page.locator(".orc-cab")).toBeVisible();
    if (p.toque) await verificaLayout(page, { minimo: 44, navegacao: ".top, .gv, .page-head .btn, .orc-mes input, .orc-acao select", conteudo: ".orc-linha" });
    for (const tema of ["light", "dark"]) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page, { referencia: "janela", repetir: true });
    }

    // editar o valor, mudar a ação para «parar» e provar que falha ao salvar mantém o valor digitado (I4)
    await page.getByTestId(`orc-1.1.1-${mes}`).fill("1.200,00");
    await page.getByTestId("orc-acao-1.1.1").selectOption("parar");
    let falhouUmaVez = false;
    await page.route("**/v1/financeiro/orcamento-despesas", async (rota) => {
      if (rota.request().method() === "PUT" && !falhouUmaVez) {
        falhouUmaVez = true;
        await rota.fulfill(respostaProblema(500, "Falha simulada", { detail: "Erro temporário ao salvar orçamento." }));
        return;
      }
      await rota.continue();
    });
    await page.getByTestId("orc-salvar").click();
    await expect(page.getByText(/Erro temporário ao salvar orçamento/)).toBeVisible();
    await expect(page.getByTestId(`orc-1.1.1-${mes}`)).toHaveValue("1.200,00");
    await page.unroute("**/v1/financeiro/orcamento-despesas");

    await page.getByTestId("orc-salvar").click();
    await expect(page.getByText("Orçamento salvo")).toBeVisible();
    await expect(page.getByTestId(`orc-1.1.1-${mes}`)).toHaveValue("1.200,00");
  }
  const salvo = await api.get(`/financeiro/orcamento-despesas?ano=${ano}`);
  expect(salvo.itens[0].acao).toBe("parar");
  expect(salvo.itens[0].meses_centavos[mes - 1]).toBe(120000);

  // a conta a pagar mostra a faixa e, com a permissão de exceção, pede o motivo
  await page.goto("/financeiro/contas-a-pagar/novo");
  await page.getByLabel("Descrição do pagamento").fill("Conserto F8");
  await page.getByTestId("lanc-valor").fill("500,00");
  await escolherDaLista(page.getByTestId("lanc-plano"), aluguel);
  const faixa = page.getByTestId("orc-faixa");
  await expect(faixa).toBeVisible();
  await expect(faixa).toContainText("já gasto R$ 1.000,00 de R$ 1.200,00");
  await expect(faixa).toContainText("motivo da exceção");
  if (p.toque) await verificaLayout(page, { minimo: 44, formularios: true });
  await page.getByTestId("salvar-lancamento").click();
  const motivo = page.getByTestId("orc-excecao-motivo");
  await expect(motivo).toBeVisible();
  await expect(page.getByTestId("orc-excecao-salvar")).toBeDisabled();
  await motivo.fill("Reparo urgente");
  await page.getByTestId("orc-excecao-salvar").click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\/[0-9a-f-]{36}$/);

  // o relatório «Orçado × realizado» abre com as mesmas contas
  await page.goto("/relatorios/financeiro/orcado-realizado");
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Orçado e realizado");
  await expect(page.getByText("Aluguel").first()).toBeVisible();
  if (p.toque) await verificaLayout(page, { minimo: 44 });
});
