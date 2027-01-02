import { competenciaAtual, diaDoMes, somarMeses } from "./datas";
import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";

/** GAP-03: ajuste em massa, duplicar com novo vencimento e importação de contas por planilha. */
test("financeiro: ajustar em massa, duplicar com vencimento e importar planilha", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque: touch, celular } = perfil(info);
  const email = emailUnico("massa", info);
  await cadastrarEmpresa(page, "Financeiro Massa", email, { nome: "Admin Massa" });
  const api = await apiLogada(page.request, email);
  const { get, post } = api;
  const despesa = await planoDeContas(api, "despesa");
  const base = { competencia: competenciaAtual(), forma_pagamento_id: await formaDePagamento(api, "boleto"), conta_bancaria_id: await contaBancaria(api), plano_conta_id: despesa };
  await post("/financeiro/contas-a-pagar", { ...base, descricao: "Massa Um", valor: "100,00", vencimento: diaDoMes(10) });
  await post("/financeiro/contas-a-pagar", { ...base, descricao: "Massa Dois", valor: "200,00", vencimento: diaDoMes(11) });
  const novoVenc = somarMeses(diaDoMes(15), 1);

  const marcar = async (...nomes: string[]) => {
    if (celular) {
      await page.getByRole("button", { name: "Mais ações", exact: true }).click();
      await page.getByRole("button", { name: "Selecionar", exact: true }).click();
      for (const n of nomes) await page.getByTestId("linha-lancamento").filter({ hasText: n }).getByRole("checkbox").check();
    } else {
      for (const n of nomes) await page.getByRole("row", { name: new RegExp(n) }).getByRole("checkbox").check();
    }
  };

  // --- ajustar em massa ---
  await page.goto("/financeiro/contas-a-pagar");
  await expect(page.getByText("Massa Um").first()).toBeVisible();
  await marcar("Massa Um", "Massa Dois");
  if (celular) {
    await page.getByTestId("lote-acoes").click();
    await page.getByRole("button", { name: "Ajustar em massa", exact: true }).click();
  } else {
    await page.getByTestId("ajustar-lote").click();
  }
  const dialogo = page.getByRole("dialog");
  await expect(dialogo.getByText("Ajustar 2 lançamentos em massa")).toBeVisible();
  if (touch) await verificaLayout(page, { minimo: 44, formularios: true });
  await expect(dialogo.getByTestId("ajuste-aplicar")).toBeDisabled(); // nada escolhido
  await dialogo.getByLabel("Vencimento").fill(novoVenc);
  await dialogo.getByTestId("ajuste-aplicar").click();
  await expect(dialogo.getByTestId("ajuste-resultado")).toContainText("2 ajustados");
  await dialogo.getByTestId("ajuste-fechar").click();
  const lista = (await get(`/financeiro/contas-a-pagar?de=${novoVenc}&ate=${novoVenc}`)) as { items: { descricao: string }[] };
  expect(lista.items.map((i) => i.descricao).sort()).toEqual(["Massa Dois", "Massa Um"]);

  // "Ajustar em massa" em Mais ações sem seleção avisa em vez de abrir o diálogo
  await page.goto("/financeiro/contas-a-pagar");
  await page.getByRole("button", { name: "Mais ações", exact: true }).click(); // o ⋮ da linha é «Mais ações do lançamento»
  await (celular ? page.getByRole("button", { name: "Ajustar em massa", exact: true }) : page.getByTestId("ajustar-em-massa")).click();
  await expect(page.getByText("Marque na lista os lançamentos")).toBeVisible();

  // --- duplicar com novo vencimento ---
  const periodo = (await get(`/financeiro/contas-a-pagar?de=${novoVenc}&ate=${novoVenc}`)).items[0] as { id: string; numero: number };
  await page.goto(`/financeiro/contas-a-pagar/${periodo.id}`);
  await page.getByRole("button", { name: /Mais ações/ }).first().click();
  await page.getByRole("button", { name: "Duplicar" }).click();
  const dup = page.getByRole("dialog");
  await dup.getByTestId("duplicar-vencimento").fill(diaDoMes(28));
  await dup.getByTestId("duplicar-confirmar").click();
  await expect(page).toHaveURL(/\/editar$/);
  const copias = (await get(`/financeiro/contas-a-pagar?de=${diaDoMes(28)}&ate=${diaDoMes(28)}`)) as { items: { valor_pago: string }[] };
  expect(copias.items).toHaveLength(1);
  expect(copias.items[0].valor_pago).toBe("0.00");

  // --- importar planilha ---
  await page.goto("/financeiro/contas-a-pagar");
  await page.getByRole("button", { name: "Mais ações", exact: true }).click(); // o ⋮ da linha é «Mais ações do lançamento»
  await (celular ? page.getByRole("button", { name: "Importar planilha", exact: true }) : page.getByTestId("importar-planilha")).click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Importar contas a pagar");
  const csv = [
    "Histórico;Vencimento;Valor;Plano de contas",
    `Importada Boa;${diaDoMes(20).split("-").reverse().join("/")};1.234,56;1.1.1`,
    `Importada Ruim;${diaDoMes(20).split("-").reverse().join("/")};50,00;9.9.9`,
  ].join("\n");
  await page.getByTestId("arquivo-importacao").setInputFiles({ name: "contas.csv", mimeType: "text/csv", buffer: Buffer.from(csv, "utf-8") });
  await expect(page.getByText("Vincule as colunas aos campos")).toBeVisible();
  if (touch) await verificaLayout(page, { minimo: 44, formularios: true });
  await page.getByTestId("conferir").click();
  await expect(page.getByText("1 prontas")).toBeVisible();
  await expect(page.getByText("Plano de contas “9.9.9” não encontrado")).toBeVisible();
  await page.getByTestId("confirmar-importacao").click();
  await expect(page.getByText("1 importados")).toBeVisible();
  await expect(page.getByTestId("baixar-erros")).toBeVisible();
  const importadas = (await get(`/financeiro/contas-a-pagar?de=${diaDoMes(20)}&ate=${diaDoMes(20)}`)) as { items: { descricao: string; valor: string; status: string }[] };
  expect(importadas.items.map((i) => [i.descricao, i.valor])).toContainEqual(["Importada Boa", "1234.56"]);
});
