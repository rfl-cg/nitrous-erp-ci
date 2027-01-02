import { compacta, competenciaAtual, diaDoMes, fimDoMes } from "./datas";
import { expect, test } from "@playwright/test";
import { verificaAbasRolaveis, verificaLayout, verificaNaTela, semRolagemLateral, aplicarTema, LARGURAS_COMPLETAS, emTodasAsLarguras } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";
import { ofx } from "./helpers/ofx";
import { abrirContaNoToque } from "./helpers/navegacao";
import { abrirMaisOpcoesFormFin } from "./helpers/financeiro-celular";

/** OFX no formato SGML antigo, como os bancos brasileiros geram. */
const OFX = ofx([
  { data: compacta(diaDoMes(6)), valor: "2500.00", fitid: "M12A", memo: "PIX RECEBIDO CLIENTE" },
  { data: compacta(diaDoMes(5)), valor: "-842.30", fitid: "M12B", memo: "DEB AUT ENERGIA" },
]);

test("financeiro: listas, formulários, conciliação, DRE e fluxo sem rolagem lateral nos perfis de toque", async ({ page }, info) => {
  test.setTimeout(TEMPO.varredura);
  const touch = perfil(info).toque;
  const celular = perfil(info).celular;
  const minimo = 44; // a medição só roda no toque: no computador há animações infinitas que travam o `getAnimations`
  const email = emailUnico("m12", info);
  await cadastrarEmpresa(page, "Financeiro M12", email, { nome: "Admin M12" });
  const { get, post } = await apiLogada(page.request, email);
  const receita = await planoDeContas({ get }, "receita");
  const tributos = await planoDeContas({ get }, "tributos");
  const formas = (await get("/financeiro/formas-pagamento")) as { id: string; tipo: string }[];
  const conta = await contaBancaria({ get });
  const conta2 = await post("/financeiro/contas-bancarias", { nome: "Banco M12", saldo_inicial: "500,00" });
  const base = { competencia: competenciaAtual(), forma_pagamento_id: await formaDePagamento({ get }, "boleto"), conta_bancaria_id: conta };
  const receber = await post("/financeiro/contas-a-receber", { ...base, descricao: "Venda M12", valor: "2.500,00", vencimento: diaDoMes(6), plano_conta_id: receita });
  await post("/financeiro/contas-a-receber", { ...base, descricao: "Venda M12 B", valor: "300,00", vencimento: diaDoMes(20), plano_conta_id: receita });
  await post("/financeiro/contas-a-pagar", { ...base, descricao: "Energia M12", valor: "842,30", vencimento: diaDoMes(5), nfe: "12345", plano_conta_id: tributos });
  await post("/financeiro/transferencias", { conta_origem_id: conta, conta_destino_id: conta2.id, valor: "100,00", forma_pagamento_id: formas[0].id, vencimento: diaDoMes(7), competencia: competenciaAtual(), descricao: "Transferência M12" });

  const conferir = async (rota: string, esperado: string | RegExp, opcoes?: Parameters<typeof verificaLayout>[1]) => {
    await page.goto(rota);
    await expect(typeof esperado === "string" ? page.getByText(esperado).first() : page.getByRole("heading", { level: 1 }).filter({ hasText: esperado })).toBeVisible();
    if (touch) await verificaLayout(page, { minimo, ...opcoes });
    for (const theme of ["light", "dark"]) {
      await aplicarTema(page, theme);
      await page.screenshot({ path: info.outputPath(`${rota.replaceAll("/", "-")}-${theme}.png`), fullPage: true });
    }
  };
  const nav = ".top, .gv, .page-head .btn, .page-head .icon-btn, .toolbar .btn, .toolbar .chip, .tabs .tab, .fin-card, .lista-cartao .row-act .icon-btn, .lista-cartao input, .lote-cartoes .btn, .pager .btn";

  await conferir("/financeiro/contas-a-receber", "Venda M12", { navegacao: nav });
  if (celular) await expect(page.getByTestId("linha-lancamento").first()).toBeVisible();
  await conferir("/financeiro/contas-a-pagar", "Energia M12", { navegacao: nav });
  if (celular) {
    // exclusão em lote no celular: seleciona uma linha via Mais ações → Selecionar, exclui e confere que a barra some
    await post("/financeiro/contas-a-pagar", { ...base, descricao: "Excluir M12", valor: "10,00", vencimento: diaDoMes(30), plano_conta_id: tributos });
    await page.goto("/financeiro/contas-a-pagar");
    const linha = page.getByTestId("linha-lancamento").filter({ hasText: "Excluir M12" });
    await page.getByRole("button", { name: "Mais ações", exact: true }).click();
    await page.getByRole("button", { name: "Selecionar", exact: true }).click();
    await linha.getByRole("checkbox").check();
    await page.getByTestId("lote-acoes").click();
    await page.getByRole("button", { name: "Excluir", exact: true }).click();
    const btExcluir = page.getByRole("dialog").getByRole("button", { name: "Excluir", exact: true });
    await expect(btExcluir).not.toHaveAttribute("aria-disabled", "true");
    await btExcluir.click();
    await expect(page.getByTestId("lote-acoes")).toHaveCount(0);
    await expect(linha).toHaveCount(0);
  }
  await conferir("/financeiro/contas-fixas", /Contas fixas/, { navegacao: nav });
  await conferir("/financeiro/transferencia", "Transferência M12", { navegacao: nav, formularios: true });
  await conferir("/financeiro/auxiliares", "Banco M12", { navegacao: nav });
  for (const aba of ["Formas de pagamento", "Plano de contas", "Centros de custo"]) {
    await page.getByRole("tab", { name: aba }).click();
    if (touch) await verificaLayout(page, { minimo, navegacao: nav });
  }

  // formulário de lançamento: uma coluna, parcelamento e rateio dentro do formulário
  await conferir("/financeiro/contas-a-pagar/novo", /pagamento|pagar/i, { formularios: true });
  if (touch) {
    // parcelamento e rateio dentro do formulário: linhas viram cartões e os campos têm 44 px
    await page.getByRole("button", { name: "Parcelado" }).click();
    await page.getByTestId("parcelas-qtd").fill("3");
    await page.getByLabel("Valor (R$)").first().fill("300,00");
    await expect(page.getByLabel("Vencimento da parcela 3")).toBeVisible();
    await verificaLayout(page, { minimo, navegacao: ".fin-parcelas :is(input, select, button), .top, .gv" });
    await abrirMaisOpcoesFormFin(page, info);
    await page.getByRole("button", { name: "Ratear" }).click();
    const rateio = page.getByRole("dialog");
    await expect(rateio.getByLabel("Plano de contas da linha 1")).toBeVisible();
    await verificaLayout(page, { minimo, navegacao: ".fin-tabela-rateio :is(input, select, button), .top, .gv" });
    await page.keyboard.press("Escape");
  }
  await conferir(`/financeiro/contas-a-receber/${receber.id}`, "Venda M12", { navegacao: nav });
  // G-06: lançamento com baixa parcial, chave da NF-e (44 dígitos sem espaço) e observação longa não estoura a tela (390 e 360 px)
  const chave = "35261119123456000199550010000012341234567897";
  const detalheReceber = await post("/financeiro/contas-a-receber", { ...base, descricao: "Venda M12 detalhe", valor: "900,00", vencimento: diaDoMes(12), plano_conta_id: receita, nfe: chave, observacao: "ObservacaoLongaSemEspacos".repeat(6) });
  await post(`/financeiro/contas-a-receber/${detalheReceber.id}/baixas`, { valor: "100,00" });
  await conferir(`/financeiro/contas-a-receber/${detalheReceber.id}`, "Venda M12 detalhe", { navegacao: nav });
  const detalhePagar = await post("/financeiro/contas-a-pagar", { ...base, descricao: "Energia M12 detalhe", valor: "842,30", vencimento: diaDoMes(12), nfe: chave, plano_conta_id: tributos });
  await post(`/financeiro/contas-a-pagar/${detalhePagar.id}/baixas`, { valor: "100,00" });
  await conferir(`/financeiro/contas-a-pagar/${detalhePagar.id}`, "Energia M12 detalhe", { navegacao: nav });

  // conciliação OFX: importa o extrato por toque e confere
  await page.goto("/financeiro/conciliacao");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  if (touch) await verificaLayout(page, { minimo, navegacao: nav });
  await page.getByTestId("importar-extrato").click();
  const modal = page.getByRole("dialog", { name: "Importar extrato bancário" });
  await modal.getByTestId("extrato-arquivo").setInputFiles({ name: "EXTRATO.OFX", mimeType: "application/x-ofx", buffer: Buffer.from(OFX, "latin1") });
  await expect(modal.getByTestId("extrato-previa")).toBeVisible();
  if (touch) await verificaLayout(page, { minimo, navegacao: ".top, .gv, [role=dialog] .btn, [role=dialog] .icon-btn" });
  await modal.getByTestId("extrato-importar").click();
  await expect(page).toHaveURL(/\/financeiro\/conciliacao\/[0-9a-f-]{36}$/);
  await expect(page.getByTestId("linha-ext")).toHaveCount(2);
  if (touch) await verificaLayout(page, { minimo, navegacao: nav });
  await page.getByTestId("linha-ext").first().click();
  await expect(page.getByTestId("detalhe-linha")).toBeVisible();
  if (touch) await verificaLayout(page, { minimo, navegacao: nav + ", .conc-busca input, .linha-ext, .conc .btn, .conc .chip" });
  await page.screenshot({ path: info.outputPath("conferir.png"), fullPage: true });
  await conferir("/financeiro/conciliacao", "EXTRATO", { navegacao: nav });

  // DRE e fluxo de caixa: tabelas que rolam dentro do próprio quadro (no celular, lista hierárquica e folha)
  await conferir("/financeiro/dre", /DRE/, { navegacao: nav });
  // LX-14a: um valor da DRE abre os lançamentos que o formam
  if (celular) await page.getByTestId("dre-cel-celular").first().click();
  else await page.locator(".fin-dre .dre-cel").first().click();
  const origem = page.getByRole("dialog");
  await expect(origem.getByTestId("linha-dre-lancamento").first()).toBeVisible();
  if (touch) await verificaLayout(page, { minimo, navegacao: ".top, .gv, [role=dialog] .icon-btn" });
  await page.keyboard.press("Escape");
  await expect(origem).toHaveCount(0);
  // «Gerenciar colunas» (no celular: «Mais ações» → «Informações da lista»): a coluna Loja, desligada de fábrica, aparece na tabela ou na linha
  await page.goto("/financeiro/contas-a-pagar");
  if (celular) {
    await page.getByRole("button", { name: "Mais ações", exact: true }).click();
    await page.getByRole("button", { name: "Informações da lista", exact: true }).click();
    const btLoja = page.getByRole("group", { name: "Informações da lista" }).getByRole("button", { name: "Loja", exact: true });
    await btLoja.click();
    await expect(btLoja).toHaveAttribute("aria-pressed", "true");
    await page.keyboard.press("Escape");
  } else {
    await page.getByTestId("gerenciar-colunas").click();
    await page.getByRole("checkbox", { name: "Loja" }).check();
    await page.keyboard.press("Escape");
  }
  await expect(page.getByRole("main").getByText(/^Loja/).filter({ visible: true }).first()).toBeVisible();
  await conferir("/financeiro/fluxo-de-caixa", /Fluxo de caixa/, { navegacao: nav });

  // G-01: no toque o valor nunca fica escondido e o que sai da tabela continua acessível
  if (touch) {
    await page.goto("/financeiro/dre");
    if (celular) {
      await expect(page.getByTestId("dre-lista")).toBeVisible();
      await verificaNaTela(page.getByTestId("dre-cel-celular").first(), "Valor da DRE");
    } else {
      await verificaNaTela(page.getByTestId("dre-tabela").locator("thead th").last(), "Total da DRE");
      await expect(page.getByTestId("dre-tabela").locator("thead th").last()).toHaveText("Total");
    }
    await page.goto("/financeiro/fluxo-de-caixa");
    await expect(page.getByTestId("fluxo-recebimentos")).toBeVisible();
    if (celular) {
      await verificaNaTela(page.getByTestId("fluxo-recebimentos").getByTestId("fluxo-linha").first(), "Recebimento no fluxo");
      await expect(page.getByTestId("fluxo-recebimentos")).toContainText("Venda M12");
    } else if (perfil(info).tabletEstreito) {
      for (const rotulo of ["Valor", "Situação", "Loja"]) await verificaNaTela(page.getByTestId("fluxo-recebimentos").locator(`td[data-label="${rotulo}"]`), `${rotulo} no fluxo`);
    } else {
      await verificaNaTela(page.getByTestId("fluxo-recebimentos").getByRole("columnheader", { name: "Valor" }), "Valor no fluxo");
    }
    if (!celular) await verificaAbasRolaveis(page);
    for (const rota of ["contas-a-pagar", "contas-a-receber"]) {
      await page.goto(`/financeiro/${rota}`);
      await expect(page.getByText(rota === "contas-a-pagar" ? "Energia M12" : "Venda M12", { exact: true }).first()).toBeVisible();
      if (celular) await verificaNaTela(page.getByTestId("linha-lancamento").first().locator(".cel-linha-valor"), "Valor na linha");
      else if (perfil(info).tabletEstreito) await verificaNaTela(page.getByRole("columnheader", { name: "Valor" }), "Valor no tablet");
      if (rota === "contas-a-pagar") {
        // NF-e e Pagamento saem da tabela, mas aparecem na linha do celular ou sob a descrição
        await expect(page.getByText(/12345/).first()).toBeVisible();
        await expect(page.getByRole("main").getByText(/^Pagamento/).first()).toBeVisible(); // fora do menu (a alçada de compra e pagamento também contém a palavra)
      }
      // no celular a lista não tem as abas do Financeiro: os destinos ficam no Menu (desenho `financeiro`)
      if (!celular) await verificaAbasRolaveis(page);
      if (celular) {
        // o botão de filtros divide a linha com o campo de busca
        const [campo, chip] = [await page.getByTestId("busca-lancamento").boundingBox(), await page.getByRole("button", { name: /^Filtros/ }).boundingBox()];
        expect(Math.abs(campo!.y - chip!.y), "filtros na mesma linha do campo de busca").toBeLessThan(30);
      }
    }
    // a gaveta tem a Ajuda do cabeçalho do computador
    await abrirContaNoToque(page);
    await page.getByTestId("gaveta-ajuda").click();
    // YT-08: a Ajuda abre a gaveta de ajuda da tela (no lugar do aviso de atalhos)
    await expect(page.getByRole("heading", { name: /^Ajuda/ })).toBeVisible();
  }

  // boletos, remessa e retorno
  await conferir("/financeiro/boletos", /Boletos/, { navegacao: nav });
  await conferir("/financeiro/boletos/remessa", /remessa/i, { navegacao: nav });
  await conferir("/financeiro/boletos/retorno", /retorno/i, { navegacao: nav });
});

test("N-04 mostra a conta de pró-labore na empresa nova", async ({ browser }, info) => {
  const { baseURL, viewport, hasTouch, isMobile, deviceScaleFactor } = info.project.use;
  const page = await browser.newPage({ baseURL, viewport, hasTouch, isMobile, deviceScaleFactor });
  try {
    await cadastrarEmpresa(page, "Financeiro N04", emailUnico("n04", info), { nome: "Admin N04" });
    await page.goto("/financeiro/auxiliares?aba=plano");
    const busca = page.getByLabel("Buscar conta do plano", { exact: true });
    await busca.fill("Pró-labore");
    const editar = page.getByRole("button", { name: "Editar Pró-labore", exact: true });
    await expect(editar).toBeVisible();
    await expect(page.getByRole("region", { name: "Resumo da DRE" })).toContainText("Resultado depois do pró-labore");
    await expect(busca).toHaveValue("Pró-labore");
    const editarAluguel = page.getByRole("button", { name: "Editar Aluguel", exact: true });
    await emTodasAsLarguras(page, async () => {
      await expect(editar).toBeVisible();
      await semRolagemLateral(page, { referencia: "janela", repetir: true });
      await busca.clear();
      await expect(editarAluguel).toBeVisible();
      await semRolagemLateral(page, { referencia: "janela", repetir: true });
      await busca.fill("Pró-labore");
    }, { larguras: LARGURAS_COMPLETAS });
  } finally {
    await page.close();
  }
});
