import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { conferirAlturaDeToque, verificaLayout, semRolagemLateral } from "./helpers/layout";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { itemAcaoFin } from "./helpers/financeiro-celular";

// Agenda AG-14: «Agendar tarefa» a partir de um lançamento. O menu ⋮ do lançamento abre o formulário da Agenda já com título sugerido e a origem
// ligada; ao salvar, «Tarefas desta conta» aparece na página do lançamento; abrir a tarefa e tocar em «Ver origem» volta ao lançamento.
// Roda no computador e em todos os perfis de toque (mobile-*.spec.ts); nada depende do nome do perfil, só de toque e largura.

const run = Date.now().toString(36);

test("tarefa a partir do lançamento: agenda pelo menu, vê na conta e volta pelo «Ver origem»", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const toque = !!info.project.use.hasTouch;
  const minimo = toque ? 44 : 0;
  const sufixo = `${run}.${info.project.name}`;
  const { email, get, post } = await empresaPorApi(request, { prefixo: "agenda", empresa: `Agenda Origem E2E ${sufixo}`, nome: "Dona Origem", base }, info);
  const conta = await contaBancaria({ get });
  const forma = await formaDePagamento({ get }, "boleto");
  const plano = await planoDeContas({ get }, "despesa");
  const descricao = `Aluguel ${run}`;
  const l = await post("/financeiro/contas-a-pagar", { descricao, competencia: "2026-12-01", vencimento: "2026-12-20", valor: "1.000,00", plano_conta_id: plano, forma_pagamento_id: forma, conta_bancaria_id: conta });

  await entrar(page, email, { exato: true, aguardarSaida: true });
  await fazerDepois(page);

  // ---- Do menu ⋮ do lançamento ----
  await page.goto(`/financeiro/contas-a-pagar/${l.id}`);
  await expect(page.getByTestId("tarefas-da-conta")).toBeHidden();
  await page.getByRole("button", { name: "Mais ações" }).click();
  const agendar = itemAcaoFin(page, info, "agendar-tarefa", "Agendar tarefa");
  await expect(agendar).toBeVisible();
  if (toque) conferirAlturaDeToque((await agendar.boundingBox())!.height);
  await agendar.click();
  await expect(page.getByTestId("agenda-form")).toBeVisible();
  await expect(page.getByTestId("agenda-titulo")).toHaveValue(new RegExp(descricao));
  const titulo = `Cobrar o aluguel ${run}`;
  await page.getByTestId("agenda-titulo").fill(titulo);
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });
  await page.getByTestId("agenda-salvar").click();
  await expect(page.getByTestId("agenda-form")).toBeHidden();

  // ---- «Tarefas desta conta» na própria página ----
  const conta_ = page.getByTestId("tarefas-da-conta");
  await expect(conta_).toBeVisible();
  await expect(conta_.getByRole("button", { name: new RegExp(titulo) })).toBeVisible();
  await semRolagemLateral(page);

  // ---- A tarefa leva de volta com «Ver origem» ----
  await page.goto("/agenda");
  await page.getByTestId("agenda-visao-lista").click();
  await page.getByText(titulo).first().click();
  await page.getByTestId("agenda-ver-origem").click();
  await expect(page).toHaveURL(new RegExp(`/financeiro/contas-a-pagar/${l.id}`));
  await expect(page.getByTestId("tarefas-da-conta")).toBeVisible();

  // ---- A API devolve a tarefa pela origem, e a de outro registro não aparece ----
  const porOrigem = await get(`/agenda/origem?origem_tipo=lancamento&origem_id=${l.id}`);
  expect(porOrigem.itens).toHaveLength(1);
  expect(porOrigem.itens[0].origem_link).toBe(`/financeiro/contas-a-pagar/${l.id}`);
});
