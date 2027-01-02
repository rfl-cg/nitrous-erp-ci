import { compacta, competenciaAtual, diaDoMes } from "./datas";
import { expect, test } from "@playwright/test";
import { ofx } from "./helpers/ofx";
import { conferirAlturaDeToque, verificaLayout, aplicarTema } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { cadastrarEmpresa, apiLogada } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { vigiarErrosDaPagina } from "./helpers/erros-pagina";
import { TEMPO } from "./helpers/tempos";
import { escolherDaLista } from "./helpers/listas";
import { perderPrimeiraResposta } from "./helpers/falhar-rota";

// OE-14: regras salvas e conciliação em lote (OFX). Roda no desktop e em todos os perfis de toque (mobile-*.spec.ts).
// Fluxo: cria uma regra salva, importa o extrato (a regra propõe a tarifa), aceita em lote, desfaz o lote, aceita de novo pela
// confiança, divide uma linha que liquida dois lançamentos (a maquininha) e confere layout e alvos de 44 px no toque.


test("conciliação: regra salva, lote, desfazer o lote e divisão de linha", async ({ page }, info) => {
  test.setTimeout(TEMPO.varredura);
  const run = Date.now().toString(36);
  const email = `lote.${info.project.name.replace(/[^a-z0-9]/g, "")}.${run}@nitrous.test`;
  const { erros } = vigiarErrosDaPagina(page);

  await cadastrarEmpresa(page, `Mercado Lote ${run}`, email, { nome: "Admin Lote" });

  const api = await apiLogada(page.request, email);
  const { get, post } = api;
  const base = { competencia: competenciaAtual(), forma_pagamento_id: await formaDePagamento(api, "boleto"), conta_bancaria_id: await contaBancaria(api) };
  const receita = await planoDeContas(api, "receita");
  const venda = (await post("/financeiro/contas-a-receber", { ...base, descricao: "Venda 7001", valor: "700,00", vencimento: diaDoMes(10), plano_conta_id: receita })).id as string;
  const aluguel = (await post("/financeiro/contas-a-pagar", { ...base, descricao: "Aluguel da loja", valor: "1.200,00", vencimento: diaDoMes(12), plano_conta_id: await planoDeContas(api, "tributos") })).id as string;
  const m1 = (await post("/financeiro/contas-a-receber", { ...base, descricao: "Venda maquininha A", valor: "100,00", vencimento: diaDoMes(11), plano_conta_id: receita })).id as string;
  const m2 = (await post("/financeiro/contas-a-receber", { ...base, descricao: "Venda maquininha B", valor: "150,00", vencimento: diaDoMes(11), plano_conta_id: receita })).id as string;
  const status = async (tipo: "receber" | "pagar", id: string) => (await get(`/financeiro/contas-a-${tipo}/${id}`)).status as string;

  const nav = ".top, .gv, .page-head .btn, .conc-bar .btn, .conc-bar select, .linha-ext, .regra-a .icon-btn, .lote-item .btn, .conc .btn, [role=dialog] .btn, [role=dialog] .icon-btn";
  const layout = async () => {
    if (!perfil(info).toque) return;
    await verificaLayout(page, { minimo: 44, navegacao: nav });
    // a caixa de marcar é pequena de propósito: o alvo de toque é o rótulo inteiro (44 px), que também marca a linha
    for (const l of await page.locator(".linha-sel, .dividir-item").all()) {
      const c = await l.boundingBox();
      if (c) conferirAlturaDeToque(Math.min(c.width, c.height), `alvo de marcar ${Math.round(c.width)}×${Math.round(c.height)}`);
    }
  };
  const linha = (t: string | RegExp) => page.getByTestId("linha-ext").filter({ hasText: t });
  const marcar = (t: string) => page.locator(".linha-wrap").filter({ hasText: t }).getByTestId("linha-marcar").check();

  // ---- regra salva
  await page.goto("/financeiro/conciliacao/regras");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Regras de conciliação");
  await expect(page.getByText("Nenhuma regra ainda").first()).toBeVisible();
  await page.getByTestId("regra-nova").first().click();
  const modal = page.getByRole("dialog", { name: "Nova regra de conciliação" });
  await modal.getByTestId("regra-nome").fill("Tarifas do banco");
  await modal.getByTestId("regra-texto").fill("TARIFA");
  await modal.getByTestId("regra-max").fill("100,00");
  await escolherDaLista(modal.getByTestId("regra-plano"), { label: "1.1.2 - Assessorias e associações" });
  await layout();
  await modal.getByTestId("regra-salvar").click();
  await expect(page.getByText("Regra salva").first()).toBeVisible();
  const regra = page.getByTestId("regra").first();
  await expect(regra).toContainText("Tarifas do banco");
  await expect(regra).toContainText("Descrição contém “TARIFA”");
  await expect(regra).toContainText("ainda não usada");
  await layout();
  // pausar e reativar pelo interruptor
  await regra.getByRole("switch").click();
  await expect(regra).toContainText("Pausada");
  await regra.getByRole("switch").click();
  await expect(regra).toContainText("Ativa");

  // ---- importa o extrato: a regra propõe as duas tarifas; as outras linhas seguem as regras da conta
  const arquivo = ofx([
    { data: compacta(diaDoMes(10)), valor: "700.00", fitid: `L1${run}`, memo: "PIX RECEBIDO VENDA 7001" },
    { data: compacta(diaDoMes(12)), valor: "-1200.00", fitid: `L2${run}`, memo: "PAGTO ALUGUEL LOJA" },
    { data: compacta(diaDoMes(9)), valor: "-39.90", fitid: `L3${run}`, memo: "TARIFA PACOTE DE SERVICOS" },
    { data: compacta(diaDoMes(9)), valor: "-10.00", fitid: `L4${run}`, memo: "TARIFA CESTA RELACIONAMENTO" },
    { data: compacta(diaDoMes(11)), valor: "250.00", fitid: `L5${run}`, memo: "REPASSE MAQUININHA" },
  ]);
  await page.goto("/financeiro/conciliacao");
  await page.getByTestId("importar-extrato").click();
  const imp = page.getByRole("dialog", { name: "Importar extrato bancário" });
  await imp.getByTestId("extrato-arquivo").setInputFiles({ name: "EXTRATO_LOTE.OFX", mimeType: "application/x-ofx", buffer: Buffer.from(arquivo, "latin1") });
  await expect(imp.getByTestId("extrato-importar")).toHaveText("Importar 5 linhas");
  await imp.getByTestId("extrato-importar").click();
  await expect(page).toHaveURL(/\/financeiro\/conciliacao\/[0-9a-f-]{36}$/);
  await expect(page.getByTestId("linha-ext")).toHaveCount(5);
  await expect(linha("TARIFA PACOTE")).toContainText("Regra");
  await expect(linha("TARIFA CESTA")).toContainText("Regra");
  await expect(linha("PIX RECEBIDO")).toContainText("Sugestão");
  await expect(linha("REPASSE")).toContainText("Sem correspondência");
  await expect(page.getByTestId("resumo-propostas")).toContainText("5 pendentes");
  await expect(page.getByTestId("lote-barra")).toBeVisible();
  await layout();

  // ---- lote por seleção: as duas tarifas (criam lançamento) e o recebimento (baixa)
  await marcar("TARIFA PACOTE");
  await marcar("TARIFA CESTA");
  await marcar("PIX RECEBIDO");
  await expect(page.getByTestId("lote-selecionadas")).toHaveText("3 selecionadas");
  await layout();
  await page.getByTestId("aceitar-selecionadas").click();
  const lote = page.getByRole("dialog", { name: "Aceitar 3 linhas?" });
  await expect(lote.getByTestId("lote-resumo")).toContainText("Total movimentado");
  await expect(lote.getByTestId("lote-resumo")).toContainText("R$ 749,90 (2 lançamentos criados, 3 baixados)");
  await layout();
  expect(await status("receber", venda)).not.toBe("confirmado"); // a simulação não grava nada
  await lote.getByTestId("lote-confirmar").click();
  await expect(page.getByTestId("progresso")).toContainText("3 de 5 linhas resolvidas");
  expect(await status("receber", venda)).toBe("confirmado");
  await page.getByTestId("lotes").locator("summary").click();
  await expect(page.getByTestId("lote-item")).toHaveCount(1);
  await expect(page.getByTestId("lote-item")).toContainText("3 linhas");
  await layout();

  // ---- desfaz o lote inteiro: tudo volta para pendente
  await page.getByTestId("desfazer-lote").click();
  const confirmarDesfazerLote = page.getByRole("dialog").getByRole("button", { name: "Desfazer lote" });
  if (perfil(info).celular) await expect(confirmarDesfazerLote).not.toHaveAttribute("aria-disabled", "true");
  await confirmarDesfazerLote.click();
  await expect(page.getByText("Lote desfeito: 3 linhas voltaram para pendente").first()).toBeVisible();
  await expect(page.getByTestId("progresso")).toContainText("0 de 5 linhas resolvidas");
  expect(await status("receber", venda)).not.toBe("confirmado");
  await expect(page.getByTestId("lote-item")).toContainText("desfeito");

  // ---- aceita de novo pela confiança (sem seleção)
  await page.getByTestId("lote-limite").selectOption("80");
  await page.getByTestId("aceitar-limite").click();
  const lote2 = page.getByRole("dialog", { name: /Aceitar \d+ linhas?\?/ });
  await expect(lote2.getByTestId("lote-resumo")).toBeVisible();
  await lote2.getByTestId("lote-confirmar").click();
  await expect(page.getByTestId("progresso")).toContainText("4 de 5 linhas resolvidas");
  expect(await status("pagar", aluguel)).toBe("confirmado");
  expect(await status("receber", venda)).toBe("confirmado");

  // ---- divide a linha da maquininha: uma linha do banco liquida dois lançamentos
  await marcar("REPASSE");
  await page.getByTestId("dividir-selecionada").click();
  await expect(page.getByRole("dialog", { name: "Dividir a linha em vários lançamentos" })).toBeVisible();
  const div = page.getByRole("dialog"); // o título muda quando há 2 marcados
  await expect(div.getByTestId("dividir-item")).toHaveCount(2);
  await div.getByTestId("dividir-item").filter({ hasText: "maquininha A" }).locator("input[type=checkbox]").check();
  await expect(div.getByTestId("dividir-confirmar")).toBeDisabled();
  await div.getByTestId("dividir-item").filter({ hasText: "maquininha B" }).locator("input[type=checkbox]").check();
  await expect(div.getByTestId("dividir-soma")).toContainText("250,00");
  await layout();
  await expect(div.getByTestId("dividir-confirmar")).toBeEnabled();
  await div.getByTestId("dividir-confirmar").click();
  await expect(page.getByTestId("progresso")).toContainText("5 de 5 linhas resolvidas");
  expect(await status("receber", m1)).toBe("confirmado");
  expect(await status("receber", m2)).toBe("confirmado");
  await expect(page.getByTestId("lote-barra")).toHaveCount(0); // nada pendente: não há o que aceitar de novo
  await expect(page.getByTestId("concluir")).toBeEnabled();

  // ---- tema escuro
  await aplicarTema(page, "dark");
  await layout();
  await page.screenshot({ path: info.outputPath("conciliacao-lote-escuro.png"), fullPage: true });
  expect(erros).toEqual([]);
});

// GRAVA-76: a resposta da regra nova se perde depois de gravada; salvar de novo não cria a segunda.
test("regra de conciliação com resposta perdida: salvar de novo cria uma regra só", async ({ page }, info) => {
  const run = Date.now().toString(36);
  const email = `regra76.${info.project.name.replace(/[^a-z0-9]/g, "")}.${run}@nitrous.test`;
  await cadastrarEmpresa(page, `Mercado Regra ${run}`, email, { nome: "Admin Regra" });
  const { get } = await apiLogada(page.request, email);

  await page.goto("/financeiro/conciliacao/regras");
  await page.getByTestId("regra-nova").first().click();
  const modal = page.getByRole("dialog", { name: "Nova regra de conciliação" });
  await modal.getByTestId("regra-nome").fill("Tarifas do banco");
  await modal.getByTestId("regra-texto").fill("TARIFA");
  await escolherDaLista(modal.getByTestId("regra-plano"), { label: "1.1.2 - Assessorias e associações" });

  const chaves = await perderPrimeiraResposta(page, "/v1/financeiro/conciliacao/regras");
  const regras = async () => (await get("/financeiro/conciliacao/regras")).length as number;
  await modal.getByTestId("regra-salvar").click();
  await expect.poll(regras).toBe(1);
  await expect(modal.getByTestId("regra-salvar")).toBeEnabled();
  await modal.getByTestId("regra-salvar").click();
  await expect(page.getByText("Regra salva").first()).toBeVisible();

  expect(chaves).toHaveLength(2);
  expect(chaves[0]).not.toBe("");
  expect(chaves[1]).toBe(chaves[0]);
  expect(await regras()).toBe(1);
});
