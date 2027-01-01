import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { LIMITE_INFERIOR_TOQUE, aplicarTema, verificaLayout } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";
import { DIA_FISCAL } from "./datas";
import { perfil } from "./helpers/perfil";
import { botaoMaisDaLista } from "./helpers/cadastro";

// CAD-01: «Possíveis duplicados» no computador, no tablet e no celular: lista, comparativo campo a campo, mesclagem e ficha «mesclado em …».
test("cadastros: possíveis duplicados, comparativo e mesclagem em todos os perfis", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const touch = perfil(info).toque;
  const email = emailUnico("cad01", info);
  await cadastrarEmpresa(page, "Mesclar CAD01", email, { nome: "Admin CAD01" });
  const api = await apiLogada(page.request, email);
  await api.put("/configuracoes/gerais", { registros_por_pagina: 20, bloquear_documento_repetido: false });
  const fica = await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra Azul", documento: "11222333000181", telefone: "(75) 3221-6181", email: "fica@serra.nitrous.test" });
  const absorvido = await api.post("/clientes", {
    tipo_pessoa: "PJ",
    nome: "Mercado Serra Azul Ltda",
    documento: "11.222.333/0001-81",
    celular: "(75) 99999-0000",
    contatos: [{ nome: "Financeiro", valor: "financeiro@serra.nitrous.test" }],
  });
  // o comparativo só lista o que está ligado ao absorvido: um orçamento dele aparece em «Orçamentos e vendas»
  const lojas = await api.get("/lojas");
  const servico = await api.post("/servicos", { nome: "Serviço CAD01", custo: "0", valor_venda: "10", lojas: [{ loja_id: lojas[0].id }] });
  await api.post("/orcamentos", { cliente_id: absorvido.id, data: DIA_FISCAL, itens: [{ item_id: servico.id, quantidade: "1", valor_unit: "10,00" }] });
  // o bloqueio fica desligado: a API recusa ligá-lo enquanto houver CPF/CNPJ repetido (409), e o duplicado é justamente o que a tela mescla

  await page.goto("/cadastros/clientes");
  await botaoMaisDaLista(page).click();
  await page.getByTestId("possiveis-duplicados").or(page.getByRole("button", { name: "Possíveis duplicados", exact: true })).click();
  const lista = page.getByTestId("mescla-lista");
  await expect(lista).toBeVisible();
  await expect(lista.getByTestId("mescla-grupo")).toHaveCount(1);
  await expect(lista).toContainText("Mesmo CPF/CNPJ");
  await expect(lista).toContainText("Mercado Serra Azul Ltda");
  if (touch) {
    // o alvo de toque do botão de opção é o rótulo `.rb` (44 px); o medidor olharia o <input> de 16 px dentro dele
    await verificaLayout(page, { minimo: 44, navegacao: ".mescla-pessoa .btn" });
    const pequenos = await page.locator(".mescla-pessoa .rb").evaluateAll((els, limite) => els.filter((e) => e.getBoundingClientRect().width <= limite || e.getBoundingClientRect().height <= limite).length, LIMITE_INFERIOR_TOQUE);
    expect(pequenos, "rótulos de escolha com menos de 44 px").toBe(0);
  }
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await page.screenshot({ path: info.outputPath(`mesclar-lista-${tema}.png`) });
  }

  // o mais antigo fica; mesclar o outro abre o comparativo
  await lista.getByRole("button", { name: /Mesclar com o selecionado/ }).click();
  const cmp = page.getByTestId("mescla-comparar");
  await expect(cmp).toBeVisible();
  const nome = cmp.locator('[data-campo="nome"]');
  await expect(nome).toContainText("Mercado Serra Azul Ltda");
  await expect(cmp).toContainText("Orçamentos e vendas");
  await expect(nome.locator('input[type="radio"]').first()).toBeChecked(); // o nome fica com o do cadastro que fica
  await expect(cmp.locator('[data-campo="celular"] input[type="radio"]').nth(1)).toBeChecked(); // o vazio é preenchido pelo absorvido
  await nome.locator('input[type="radio"]').nth(1).check({ force: touch });
  if (touch) {
    // o alvo de toque do botão de opção é o rótulo inteiro (44 px); o medidor de layout olharia o <input> de 16 px dentro dele
    await verificaLayout(page, { minimo: 44, navegacao: ".modal footer .btn" });
    const baixos = await page.locator(".mescla-linha label").evaluateAll((els, limite) => els.filter((e) => e.getBoundingClientRect().height <= limite).length, LIMITE_INFERIOR_TOQUE);
    expect(baixos, "rótulos de escolha com menos de 44 px").toBe(0);
  }
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await page.screenshot({ path: info.outputPath(`mesclar-comparar-${tema}.png`) });
  }

  await page.getByTestId("mesclar-confirmar").click();
  await page.getByRole("button", { name: "Mesclar", exact: true }).last().click();
  // sem grupos, a tela troca a lista (mescla-lista) pelo estado vazio
  await expect(page.getByText("Nenhum possível duplicado")).toBeVisible();
  await expect(page.getByTestId("mescla-lista")).toHaveCount(0);

  const dest = await api.get(`/clientes/${fica.id}`);
  expect(dest.nome).toBe("Mercado Serra Azul Ltda");
  expect(dest.celular).toBe("(75) 99999-0000");
  expect(dest.contatos?.length).toBe(1);
  const abs = await api.get(`/clientes/${absorvido.id}`);
  expect(abs.ativo).toBe(false);
  expect(abs.mesclado_em.destino_id).toBe(fica.id);

  await page.keyboard.press("Escape");
  // a mesclagem ainda atualiza listas: um goto no meio dessa navegação pode abortar (ERR_ABORTED no toque), então repete
  await expect(async () => {
    await page.goto(`/cadastros/clientes/${absorvido.id}`);
  }).toPass({ timeout: 20_000 });
  await expect(page.getByTestId("mesclado-em")).toContainText("Mercado Serra Azul Ltda");
  if (touch) await verificaLayout(page, { minimo: 44 });
  await page.screenshot({ path: info.outputPath("mesclar-ficha.png"), fullPage: true });
});
