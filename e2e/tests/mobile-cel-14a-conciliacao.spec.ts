// CEL-14A: conciliação bancária, regras salvas e conciliação de cartões no celular (390 e 360 px, claro e escuro, 200%).
// Cobre: conferência um a um (`conciliacao.webp`), sugestão com motivo, aceitar, selecionar outra conta, criar a partir do
// extrato, ignorar, desfazer, progresso e saldo, regras, recebíveis de cartão, trava contra envio duplicado na rotação
// (390×844 → 844×390 com POST retido), motivo de botão desabilitado, ausência de «Sair sem salvar?» após salvar, erro e offline.
import { expect, test, type APIRequestContext, type Locator, type Page, type Request, type TestInfo } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { falharLista } from "./helpers/falhar-rota";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { escolherDaLista } from "./helpers/listas";
import { ofx, type LinhaOfx } from "./helpers/ofx";
import { perfil } from "./helpers/perfil";
import { segurarPedidos } from "./helpers/requisicoes";
import { TEMPO } from "./helpers/tempos";
import { cortinaSaiu, pedirNoTopo } from "./helpers/troca-loja";

const DATA_1 = "2026-11-15";
const DATA_2 = "2026-11-14";
const DATA_3 = "2026-11-12";
const DATA_4 = "2026-11-10";
const COMP = "2026-11-01";
const compacta = (iso: string) => iso.replace(/-/g, "");

async function clicarProtegido(btn: Locator) {
  await expect(btn).not.toHaveAttribute("aria-disabled", "true");
  await btn.click();
}

test("CEL-14A: conciliação um a um, regras, cartões, layout 200%, erro e offline", async ({ browser, request }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { celular } = perfil(info);
  const ctx = await browser.newContext();
  const page = await ctx.newPage();

  try {
    const api = await empresaPorApi(
      request,
      { prefixo: "cel14a", empresa: "Distribuidora Conciliação Quatorze", nome: "Admin Cel14A", base },
      info,
    );
    const contaId = await contaBancaria(api);
    const formaBoleto = await formaDePagamento(api, "boleto");
    const receita = await planoDeContas(api, "receita");
    const despesa = await planoDeContas(api, "despesa");
    const baseLanc = { competencia: COMP, forma_pagamento_id: formaBoleto, conta_bancaria_id: contaId };

    const recAlto = (await api.post("/financeiro/contas-a-receber", {
      ...baseLanc,
      descricao: "Recebimento Distribuidora de Alimentos Santa Catarina Ltda",
      valor: "1.234.567,89",
      vencimento: DATA_1,
      plano_conta_id: receita,
    })).id as string;
    const pagEnergia = (await api.post("/financeiro/contas-a-pagar", {
      ...baseLanc,
      descricao: "Energia elétrica filial matriz",
      valor: "640,00",
      vencimento: DATA_2,
      plano_conta_id: despesa,
    })).id as string;

    const extratoOfx = ofx(
      [
        { data: compacta(DATA_1), valor: "1234567.89", fitid: "C14A1", memo: "PIX RECEBIDO DISTRIBUIDORA DE ALIMENTOS SANTA CATARINA LTDA" },
        { data: compacta(DATA_2), valor: "-640.00", fitid: "C14A2", memo: "PIX ENVIADO ENERGIA FILIAL MATRIZ" },
        { data: compacta(DATA_3), valor: "-49.90", fitid: "C14A3", memo: "SERVICO MANUTENCAO AR CONDICIONADO" },
        { data: compacta(DATA_4), valor: "-12.50", fitid: "C14A4", memo: "MANUTENCAO MENSAL" },
      ],
      { inicio: compacta(DATA_4), fim: compacta(DATA_1), saldo: "1233865.49" },
    );
    const imp = await request.post(`${base}/v1/financeiro/extratos`, {
      headers: api.cabecalho,
      multipart: { conta_id: contaId, arquivo: { name: "extrato-cel14a.ofx", mimeType: "application/x-ofx", buffer: Buffer.from(extratoOfx, "latin1") } },
    });
    expect(imp.ok(), await imp.text()).toBeTruthy();
    const { extrato_id: extratoId } = (await imp.json()) as { extrato_id: string };

    await entrar(page, api.email, { exato: true, aguardarSaida: true });

    await test.step("lista de conciliações: claro, escuro, erro 500 sem total 0 e offline", async () => {
      await page.goto("/financeiro/conciliacao");
      await expect(page.getByRole("heading", { level: 1, name: "Conciliação bancária" })).toBeVisible();
      await expect(page.getByTestId("linha-extrato")).toHaveCount(1);
      if (celular) {
        await expect(page.locator(".c14-cel")).toBeVisible();
        await expect(page.getByTestId("total-da-lista")).toContainText("1 conciliação registrada");
        await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: "conciliação lista claro" });
        await aplicarTema(page, "dark");
        await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: "conciliação lista escuro" });
        await aplicarTema(page, "light");
      }

      // erro 500: mostra alerta e não mostra total 0 nem estado vazio
      const falha = await falharLista(page, /\/v1\/financeiro\/extratos(\?|$)/, 1);
      await page.goto("/financeiro/conciliacao/regras");
      await page.goto("/financeiro/conciliacao");
      const alerta = page.getByRole("alert").filter({ hasText: "Não foi possível carregar" });
      await expect(alerta).toBeVisible();
      await expect(page.getByTestId("total-da-lista")).toHaveCount(0);
      await expect(page.getByText("Nenhuma conciliação registrada")).toHaveCount(0);
      await alerta.getByRole("button", { name: "Tentar novamente" }).click();
      await expect(page.getByTestId("linha-extrato")).toHaveCount(1);
      await falha.parar();
    });

    await test.step("conferência um a um: sugestão com motivo, aceitar, escolher outra, criar, ignorar e desfazer", async () => {
      await page.goto(`/financeiro/conciliacao/${extratoId}`);
      await expect(page.getByTestId("progresso")).toContainText("0 de 4 linhas resolvidas");
      await expect(page.getByTestId("detalhe-linha")).toContainText("1.234.567,89");

      if (celular) {
        await expect(page.locator(".c14-cel")).toBeVisible();
        await expect(page.getByTestId("detalhe-linha")).toContainText("Valor e data coincidem");
        await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: "conferência claro" });
        await aplicarTema(page, "dark");
        await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: "conferência escuro" });
        await aplicarTema(page, "light");

        // texto a 200% sem rolagem lateral
        await page.addStyleTag({ content: "html { font-size: 200% !important; }" });
        await semRolagemLateral(page, { referencia: "janela", tolerancia: 2, mensagem: "conferência 200%" });
        await page.addStyleTag({ content: "html { font-size: 100% !important; }" });
      }

      // 1) aceita a primeira sugestão (R$ 1.234.567,89)
      await clicarProtegido(page.getByTestId("conciliar"));
      await expect(page.getByTestId("progresso")).toContainText("1 de 4 linhas resolvidas");
      expect((await api.get(`/financeiro/contas-a-receber/${recAlto}`)).status).toBe("confirmado");

      // 2) seleciona outra conta para a segunda linha (Energia R$ 640,00)
      await page.getByTestId("linha-ext").filter({ hasText: "ENERGIA" }).click();
      await page.getByTestId("escolher-outro").click();
      const outro = page.getByRole("dialog", { name: "Selecionar outro lançamento" });
      await outro.getByTestId("candidato-busca").fill("Energia");
      await expect(outro.getByTestId("candidato")).toHaveCount(1);
      await outro.getByTestId("usar-candidato").click();
      await expect(page.getByTestId("progresso")).toContainText("2 de 4 linhas resolvidas");
      expect((await api.get(`/financeiro/contas-a-pagar/${pagEnergia}`)).status).toBe("confirmado");

      // 3) cria conta a partir da linha (sem palavra-chave de tarifa: plano começa vazio e o botão desabilitado explica o motivo)
      await page.getByTestId("linha-ext").filter({ hasText: "AR CONDICIONADO" }).click();
      await page.getByTestId("criar-lancamento").click();
      const criarDlg = page.getByRole("dialog", { name: "Criar pagamento a partir da linha" });
      await expect(criarDlg.getByTestId("criar-confirmar")).toBeDisabled();
      if (celular) {
        await expect(criarDlg.getByRole("note")).toContainText("Selecione o plano de contas");
      }
      await escolherDaLista(criarDlg.getByTestId("criar-plano"), despesa);
      await expect(criarDlg.getByTestId("criar-confirmar")).toBeEnabled();
      await criarDlg.getByTestId("criar-confirmar").click();
      await expect(page.getByTestId("progresso")).toContainText("3 de 4 linhas resolvidas");

      // 4) ignora a última linha
      await page.getByTestId("linha-ext").filter({ hasText: "MANUTENCAO" }).click();
      await clicarProtegido(page.getByTestId("ignorar"));
      await expect(page.getByTestId("progresso")).toContainText("4 de 4 linhas resolvidas");

      // 5) desfaz a conciliação da primeira linha
      if (celular) {
        await page.getByRole("button", { name: "Conciliadas", exact: true }).click();
      } else {
        await page.getByTestId("filtro-conciliada").click();
      }
      await page.getByTestId("linha-ext").filter({ hasText: "SANTA CATARINA" }).click();
      await clicarProtegido(page.getByTestId("desfazer"));
      await clicarProtegido(page.getByRole("dialog").getByRole("button", { name: "Desfazer" }));
      await expect(page.getByTestId("progresso")).toContainText("3 de 4 linhas resolvidas");
      expect((await api.get(`/financeiro/contas-a-receber/${recAlto}`)).status).not.toBe("confirmado");
    });

    await test.step("cartões: erro no resumo não mostra 0 e layout sem rolagem lateral", async () => {
      const falhaResumo = await falharLista(page, /\/v1\/financeiro\/cartoes\/adquirentes\/stone\/resumo(\?|$)/, 1);
      await page.goto("/financeiro/conciliacao/cartoes");
      await expect(page.getByRole("heading", { level: 1, name: "Conciliação de cartões" })).toBeVisible();
      await expect(page.getByTestId("erro-opcoes")).toContainText("o resumo da conciliação de cartões");
      await expect(page.getByTestId("cartoes-card-a-receber")).toHaveCount(0);
      await page.getByTestId("erro-opcoes").getByRole("button", { name: "Tentar novamente" }).click();
      await expect(page.getByTestId("cartoes-card-a-receber")).toBeVisible();
      await falhaResumo.parar();
      if (celular) {
        await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: "cartões claro" });
        await aplicarTema(page, "dark");
        await semRolagemLateral(page, { referencia: "janela", tolerancia: 1, mensagem: "cartões escuro" });
        await aplicarTema(page, "light");
      }
    });

    if (celular) {
      await test.step("sem conexão na lista de conciliações mostra estado offline, não lista vazia", async () => {
        await page.goto("/financeiro/conciliacao");
        await expect(page.getByTestId("linha-extrato")).toHaveCount(1);
        await ctx.setOffline(true);
        // troca para filtro sem cache enquanto está sem conexão: deve mostrar estado offline, nunca lista vazia
        await page.getByRole("button", { name: "Concluída", exact: true }).click();
        await expect(page.getByText(/Sem conexão|Não foi possível carregar/).first()).toBeVisible();
        await expect(page.getByText("Nenhuma conciliação com esse filtro")).toHaveCount(0);
        await ctx.setOffline(false);
      });
    }
  } finally {
    await ctx.close();
  }
});

test("CEL-14A: girar aparelho com POST retido não envia conciliação duas vezes nem pede «Sair sem salvar?» depois", async ({ page, request }, info) => {
  const { celular } = perfil(info);
  test.skip(!celular, "Teste de rotação do celular para paisagem (390×844 → 844×390)");
  test.setTimeout(TEMPO.fluxoLongo);

  const api = await empresaPorApi(
    request,
    { prefixo: "rot14a", empresa: "Rotação Conciliação", nome: "Admin Rot", base },
    info,
  );
  const contaId = await contaBancaria(api);
  const formaBoleto = await formaDePagamento(api, "boleto");
  const receita = await planoDeContas(api, "receita");
  const despesa = await planoDeContas(api, "despesa");
  const rec = (await api.post("/financeiro/contas-a-receber", {
    descricao: "Venda Rotação 1",
    competencia: COMP,
    vencimento: DATA_1,
    valor: "500,00",
    plano_conta_id: receita,
    forma_pagamento_id: formaBoleto,
    conta_bancaria_id: contaId,
  })).id as string;

  const extratoOfx = ofx(
    [
      { data: compacta(DATA_1), valor: "500.00", fitid: "ROT1", memo: "PIX RECEBIDO ROTACAO 1" },
      { data: compacta(DATA_2), valor: "-29.90", fitid: "ROT2", memo: "TARIFA ROTACAO" },
    ],
    { inicio: compacta(DATA_2), fim: compacta(DATA_1) },
  );
  const imp = await request.post(`${base}/v1/financeiro/extratos`, {
    headers: api.cabecalho,
    multipart: { conta_id: contaId, arquivo: { name: "rotacao.ofx", mimeType: "application/x-ofx", buffer: Buffer.from(extratoOfx, "latin1") } },
  });
  expect(imp.ok(), await imp.text()).toBeTruthy();
  const { extrato_id: extratoId } = (await imp.json()) as { extrato_id: string };

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`/financeiro/conciliacao/${extratoId}`);
  await expect(page.getByTestId("conciliar")).toBeVisible();

  // Retém o POST de conciliar, gira para 844×390 (paisagem ≥ 768 px → vista de mesa) e confere que o botão continua travado
  let envios = 0;
  let liberar!: () => void;
  const chegou = new Promise<void>((resolve) => {
    void page.route(/\/v1\/financeiro\/extratos\/[^/]+\/linhas\/[^/]+\/conciliar$/, async (route) => {
      envios += 1;
      resolve();
      await new Promise<void>((r) => {
        liberar = r;
      });
      await route.continue();
    });
  });

  await clicarProtegido(page.getByTestId("conciliar"));
  await chegou;

  // Gira o aparelho enquanto o POST ainda está em andamento
  await page.setViewportSize({ width: 844, height: 390 });
  await expect(page.getByTestId("conciliar")).toBeDisabled();

  liberar();
  await expect(page.getByTestId("progresso")).toContainText("1 de 2 linhas resolvidas");
  expect(envios).toBe(1);
  const contaDepois = (await api.get(`/financeiro/contas-a-receber/${rec}`)) as { baixas: { estornada_em: string | null }[] };
  expect(contaDepois.baixas.filter((b) => !b.estornada_em)).toHaveLength(1);

  // Volta para retrato, abre «Criar conta a partir do extrato», digita, gira (mantém rascunho), salva e verifica que não pede «Sair sem salvar?»
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByTestId("criar-lancamento").click();
  const folha = page.getByRole("dialog", { name: "Criar pagamento a partir da linha" });
  await folha.getByLabel("Observação").fill("Tarifa conferida no celular");
  await escolherDaLista(folha.getByTestId("criar-plano"), despesa);

  // Gira para 844×390: o rascunho digitado continua preenchido
  await page.setViewportSize({ width: 844, height: 390 });
  const modal = page.getByRole("dialog", { name: "Criar pagamento a partir da linha" });
  await expect(modal.getByLabel("Observação")).toHaveValue("Tarifa conferida no celular");
  await modal.getByTestId("criar-confirmar").click();
  await expect(page.getByTestId("progresso")).toContainText("2 de 2 linhas resolvidas");

  // Volta para retrato e navega para fora: não deve perguntar «Sair sem salvar?»
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole("button", { name: "Voltar" }).click();
  await expect(page).toHaveURL(/\/financeiro\/conciliacao$/);
  await expect(page.getByText("Sair sem salvar?")).toHaveCount(0);
});

/** Empresa nova com dois recebimentos (R$ 200,00 e R$ 300,00) e o extrato que os casa, mais as linhas de `extras`. */
async function doisRecebimentos(request: APIRequestContext, info: TestInfo, extras: LinhaOfx[] = []) {
  const api = await empresaPorApi(
    request,
    { prefixo: "lote14a", empresa: "Lote Reabrir E2E", nome: "Admin Lote14A", base },
    info,
  );
  const contaId = await contaBancaria(api);
  const formaBoleto = await formaDePagamento(api, "boleto");
  const receita = await planoDeContas(api, "receita");
  const baseLanc = { competencia: COMP, forma_pagamento_id: formaBoleto, conta_bancaria_id: contaId, plano_conta_id: receita };

  await api.post("/financeiro/contas-a-receber", { ...baseLanc, descricao: "Recebimento Lote A", valor: "200,00", vencimento: DATA_1 });
  const recB = (await api.post("/financeiro/contas-a-receber", { ...baseLanc, descricao: "Recebimento Lote B", valor: "300,00", vencimento: DATA_2 })).id as string;

  const extratoOfx = ofx(
    [
      { data: compacta(DATA_1), valor: "200.00", fitid: "LT1", memo: "PIX RECEBIDO LOTE A" },
      { data: compacta(DATA_2), valor: "300.00", fitid: "LT2", memo: "PIX RECEBIDO LOTE B" },
      ...extras,
    ],
    { inicio: compacta(DATA_3), fim: compacta(DATA_1) },
  );
  const imp = await request.post(`${base}/v1/financeiro/extratos`, {
    headers: api.cabecalho,
    multipart: { conta_id: contaId, arquivo: { name: "lote-reabrir.ofx", mimeType: "application/x-ofx", buffer: Buffer.from(extratoOfx, "latin1") } },
  });
  expect(imp.ok(), await imp.text()).toBeTruthy();
  const { extrato_id: extratoId } = (await imp.json()) as { extrato_id: string };

  return { api, extratoId, recB };
}

test("CEL-14A (item 1): lote reabre limpo após conciliação manual, descarta código do gerente ao fechar e re-simula se o servidor mudar", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { api, extratoId, recB } = await doisRecebimentos(request, info);

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto(`/financeiro/conciliacao/${extratoId}`);
  await expect(page.getByTestId("progresso")).toContainText("0 de 2 linhas resolvidas");

  // 1) Abre o lote (2 linhas, R$ 500,00), cancela, concilia 1 linha manualmente e reabre: mostra só a linha restante (R$ 300,00)
  await page.getByTestId("aceitar-limite").click();
  const dlg1 = page.getByRole("dialog", { name: "Aceitar 2 linhas?" });
  await expect(dlg1.getByTestId("lote-resumo")).toContainText("500,00");
  await dlg1.getByTestId("lote-cancelar").click();
  await expect(dlg1).toHaveCount(0);

  await clicarProtegido(page.getByTestId("conciliar"));
  await expect(page.getByTestId("progresso")).toContainText("1 de 2 linhas resolvidas");

  await page.getByTestId("aceitar-limite").click();
  const dlg2 = page.getByRole("dialog", { name: "Aceitar 1 linha?" });
  await expect(dlg2.getByTestId("lote-resumo")).toContainText("300,00");
  await expect(dlg2.getByTestId("lote-resumo")).not.toContainText("500,00");
  await dlg2.getByTestId("lote-cancelar").click();
  await expect(dlg2).toHaveCount(0);

  // 2) Código do gerente informado e janela cancelada: reabrir não reenvia o código sem o gerente
  const codigosEnviados: (string | undefined)[] = [];
  const rotaLote = /\/v1\/financeiro\/extratos\/[^/]+\/lote$/;
  await page.route(rotaLote, async (route) => {
    const corpo = JSON.parse(route.request().postData() ?? "{}") as { simular?: boolean; codigo_gerente?: string };
    codigosEnviados.push(corpo.codigo_gerente);
    if (corpo.simular && !corpo.codigo_gerente) {
      const resp = await route.fetch();
      const dados = (await resp.json()) as {
        conciliadas: number;
        falhas: number;
        itens: { situacao: string; motivo?: string; pede_codigo_gerente?: boolean }[];
      };
      if (dados.itens.length > 0) {
        dados.itens[0].situacao = "falha";
        dados.itens[0].motivo = "Excede o limite diário de pagamentos.";
        dados.itens[0].pede_codigo_gerente = true;
        dados.falhas = 1;
        dados.conciliadas = 0;
      }
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify(dados) });
      return;
    }
    await route.continue();
  });

  await page.getByTestId("aceitar-limite").click();
  await expect(page.getByTestId("lote-liberar")).toBeVisible();
  await page.getByTestId("lote-liberar").click();
  await page.getByTestId("codigo-gerente").fill("7070");
  await page.getByTestId("confirmar-codigo-gerente").click();
  await expect(page.getByTestId("lote-resumo")).toContainText("300,00");
  // Cancela sem confirmar
  await page.getByTestId("lote-cancelar").click();
  await expect(page.getByTestId("lote-resumo")).toHaveCount(0);

  // Reabre com o mesmo critério: exige o gerente novamente e não reenvia «7070»
  await page.getByTestId("aceitar-limite").click();
  await expect(page.getByTestId("lote-liberar")).toBeVisible();
  expect(codigosEnviados[codigosEnviados.length - 1]).toBeUndefined();
  await page.getByTestId("lote-cancelar").click();
  await page.unroute(rotaLote);
  expect((await api.get(`/financeiro/contas-a-receber/${recB}`)).status).not.toBe("confirmado");

  // 3) Se o conjunto no servidor muda enquanto a janela do lote está aberta, confirmar re-simula e mostra os novos números sem aplicar
  await page.getByTestId("aceitar-limite").click();
  const dlg3 = page.getByRole("dialog", { name: "Aceitar 1 linha?" });
  await expect(dlg3.getByTestId("lote-resumo")).toContainText("300,00");
  const linhas = (await api.get(`/financeiro/extratos/${extratoId}/linhas?situacao=pendente`)) as { items: { id: string }[] };
  expect(linhas.items).toHaveLength(1);
  await api.post(`/financeiro/extratos/${extratoId}/linhas/${linhas.items[0].id}/ignorar`, {});
  await dlg3.getByTestId("lote-confirmar").click();
  await expect(page.getByRole("dialog")).toContainText("As linhas mudaram desde a simulação");
  await expect(page.getByTestId("lote-resumo")).toContainText("Nenhuma linha pendente passa deste critério.");
  expect((await api.get(`/financeiro/contas-a-receber/${recB}`)).status).not.toBe("confirmado");
});

const ROTA_LOTE = /\/v1\/financeiro\/extratos\/[^/]+\/lote$/;
/** O pedido do lote que só simula (o outro é o que grava). */
const soSimula = (r: Request) => !!(r.postDataJSON() as { simular?: boolean } | null)?.simular;

/** Libera o pedido retido e espera a resposta dele chegar inteira à tela. */
async function soltar(page: Page, rota: RegExp, liberar: () => void) {
  const resposta = page.waitForResponse((r) => rota.test(r.url()) && r.request().method() === "POST");
  liberar();
  await (await resposta).finished();
}

/** Troca entre a vista do celular e a larga (aparelho girado, janela estreitada). */
const trocarVista = (page: Page) => page.setViewportSize(page.viewportSize()!.width < 768 ? { width: 1180, height: 820 } : { width: 390, height: 844 });

test("CEL-14A (item 1, revisão): desistir durante a segunda simulação não grava; depois do envio a janela não fecha", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { api, extratoId, recB } = await doisRecebimentos(request, info);
  const naTela = new RegExp(`/financeiro/conciliacao/${extratoId}$`);

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto("/financeiro/conciliacao");
  // chega pela lista: o «voltar» do computador sai da tela sem recarregar a página, como no uso real
  const abrirExtrato = async () => {
    await page.getByTestId("linha-extrato").click();
    await expect(page).toHaveURL(naTela);
  };
  await abrirExtrato();

  const janela = page.getByRole("dialog", { name: "Aceitar 2 linhas?" });
  const desistencias: [string, () => Promise<unknown>][] = [
    ["Cancelar", () => janela.getByTestId("lote-cancelar").click()],
    ["X", () => janela.getByRole("button", { name: "Fechar", exact: true }).click()],
    ["Esc", () => page.keyboard.press("Escape")],
    ["voltar", () => page.goBack()],
    [
      "Cancelar depois de trocar de vista",
      async () => {
        await trocarVista(page);
        await janela.getByTestId("lote-cancelar").click();
      },
    ],
  ];
  const vista = page.viewportSize()!;
  let gravacoes = 0;
  // Conta por rota, desde antes do primeiro pedido: sem interceptação o Chromium não entrega o corpo (o clone em
  // `authedFetch` o torna um fluxo) e a simulação da abertura era contada como gravação. As rotas que seguram as
  // simulações são registradas depois e passam a gravação para esta.
  await page.route(ROTA_LOTE, async (route) => {
    const r = route.request();
    if (r.method() === "POST" && !soSimula(r)) gravacoes++;
    await route.fallback();
  });
  for (const [nome, desistir] of desistencias) {
    await page.getByTestId("aceitar-limite").click();
    await expect(janela.getByTestId("lote-resumo")).toContainText("500,00");
    const simulacao = await segurarPedidos(page, ROTA_LOTE, "POST", soSimula);
    await janela.getByTestId("lote-confirmar").click();
    await expect.poll(simulacao.chegaram).toBe(1);
    await expect(janela.getByTestId("lote-confirmar"), nome).toHaveAttribute("aria-busy", "true");
    await desistir();
    await expect(page.getByRole("dialog"), nome).toHaveCount(0);
    await soltar(page, ROTA_LOTE, simulacao.liberar);
    // no computador o «voltar» sai da tela
    if (!naTela.test(page.url())) await abrirExtrato();
    // nova ida e volta ao servidor: um envio indevido já teria saído antes dela, e as duas linhas seguem na simulação
    await page.getByTestId("aceitar-limite").click();
    await expect(janela.getByTestId("lote-resumo"), nome).toContainText("500,00");
    expect(gravacoes, nome).toBe(0);
    await janela.getByTestId("lote-cancelar").click();
    await expect(page.getByRole("dialog")).toHaveCount(0);
    await page.setViewportSize(vista);
  }
  expect((await api.get(`/financeiro/contas-a-receber/${recB}`)).status).not.toBe("confirmado");

  // Enviado o pedido que grava, a janela fica até a resposta: fechar pareceria cancelar o que já foi enviado
  const toque = await page.evaluate(() => document.documentElement.dataset.ui !== "desktop");
  await page.getByTestId("aceitar-limite").click();
  await expect(janela.getByTestId("lote-resumo")).toContainText("500,00");
  const gravacao = await segurarPedidos(page, ROTA_LOTE, "POST", (r) => !soSimula(r));
  await janela.getByTestId("lote-confirmar").click();
  await expect.poll(gravacao.chegaram).toBe(1);
  await expect(janela.getByTestId("lote-cancelar")).toBeDisabled();
  await janela.getByRole("button", { name: "Fechar", exact: true }).click();
  await page.keyboard.press("Escape");
  if (toque) {
    // o «voltar» do aparelho é absorvido, mais de uma vez
    await page.goBack();
    await page.goBack();
  }
  await expect(janela).toBeVisible();
  await expect(page).toHaveURL(naTela);
  await soltar(page, ROTA_LOTE, gravacao.liberar);
  await expect(page.getByText(/2 linhas conciliadas/)).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByTestId("progresso")).toContainText("2 de 2 linhas resolvidas");
  expect((await api.get(`/financeiro/contas-a-receber/${recB}`)).status).toBe("confirmado");
  // nada ficou no histórico: um «voltar» só já leva à lista
  await page.goBack();
  await expect(page).toHaveURL(/\/financeiro\/conciliacao$/);
});

test("CEL-14A (item 2, revisão): «Ignorar» só diz «Ignorando…» quando é a linha sendo ignorada", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  // um lote já aplicado (para desfazer) e uma terceira linha, sem proposta, que fica pendente
  const { api, extratoId } = await doisRecebimentos(request, info, [{ data: compacta(DATA_3), valor: "-10.00", fitid: "LT3", memo: "TARIFA SEM PROPOSTA" }]);
  await api.post(`/financeiro/extratos/${extratoId}/lote`, { limite: 90 });

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  // o rodapé com o rótulo de andamento é da vista do celular
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`/financeiro/conciliacao/${extratoId}`);
  const ignorar = page.getByTestId("ignorar");
  await expect(ignorar).toHaveText("Ignorar");

  const rotaDesfazer = /\/v1\/financeiro\/extratos\/[^/]+\/lotes\/[^/]+\/desfazer$/;
  const desfazendo = await segurarPedidos(page, rotaDesfazer, "POST");
  await page.getByText("Lotes de conciliação (1)").click();
  await page.getByTestId("desfazer-lote").click();
  await clicarProtegido(page.getByRole("dialog").getByRole("button", { name: "Desfazer lote" }));
  await expect.poll(desfazendo.chegaram).toBe(1);
  await expect(ignorar).toBeDisabled();
  await expect(ignorar).toHaveText("Ignorar");
  await soltar(page, rotaDesfazer, desfazendo.liberar);
  await expect(page.getByText(/Lote desfeito/)).toBeVisible();

  // agora é a própria linha: o rótulo diz o que está sendo feito
  const rotaIgnorar = /\/v1\/financeiro\/extratos\/[^/]+\/linhas\/[^/]+\/ignorar$/;
  const ignorando = await segurarPedidos(page, rotaIgnorar, "POST");
  await clicarProtegido(ignorar);
  await expect.poll(ignorando.chegaram).toBe(1);
  await expect(ignorar).toHaveText("Ignorando…");
  await expect(ignorar).toHaveAttribute("aria-busy", "true");
  await soltar(page, rotaIgnorar, ignorando.liberar);
  await expect(page.getByText("Linha ignorada")).toBeVisible();
});

test("CEL-14A (item 2): editor de regra reabre com os valores salvos e preserva pausa feita na lista", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(
    request,
    { prefixo: "reg14a", empresa: "Regras Reabrir E2E", nome: "Admin Reg14A", base },
    info,
  );
  const formaBoleto = await formaDePagamento(api, "boleto");
  const despesa = await planoDeContas(api, "despesa");
  const criada = (await api.post("/financeiro/conciliacao/regras", {
    nome: "Tarifas iniciais",
    texto: "TARIFA",
    sentido: "saida",
    valor_max: "100,00",
    acao: "criar",
    plano_conta_id: despesa,
    forma_pagamento_id: formaBoleto,
    automatica: true,
    ativa: true,
  })) as { id: string };

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto("/financeiro/conciliacao/regras");
  await expect(page.getByTestId("regra")).toHaveCount(1);

  // Cenário A: editar, salvar, reabrir e salvar novamente não desfaz a alteração
  await page.getByTestId("regra-editar").click();
  let dlg = page.getByRole("dialog", { name: "Editar regra de conciliação" });
  await dlg.getByTestId("regra-nome").fill("Tarifas atualizadas");
  await dlg.getByTestId("regra-max").fill("150,00");
  await dlg.getByTestId("regra-salvar").click();
  await expect(page.getByTestId("regra")).toContainText("Tarifas atualizadas");

  await page.getByTestId("regra-editar").click();
  dlg = page.getByRole("dialog", { name: "Editar regra de conciliação" });
  await expect(dlg.getByTestId("regra-nome")).toHaveValue("Tarifas atualizadas");
  await expect(dlg.getByTestId("regra-max")).toHaveValue(/150/);
  await dlg.getByTestId("regra-salvar").click();
  await expect(dlg).toHaveCount(0);

  let regras = (await api.get("/financeiro/conciliacao/regras")) as { id: string; nome: string; valor_max: string; ativa: boolean }[];
  const atualA = regras.find((r) => r.id === criada.id)!;
  expect(atualA.nome).toBe("Tarifas atualizadas");
  expect(Number(atualA.valor_max)).toBeCloseTo(150, 2);

  // Cenário B: abrir editor, fechar, pausar na lista, reabrir e salvar mantém a regra pausada
  await page.getByTestId("regra-editar").click();
  dlg = page.getByRole("dialog", { name: "Editar regra de conciliação" });
  await dlg.getByRole("button", { name: "Cancelar" }).click();
  await expect(dlg).toHaveCount(0);

  await page.getByTestId("regra").getByRole("switch").click();
  await expect(page.getByTestId("regra")).toContainText("Pausada");

  await page.getByTestId("regra-editar").click();
  dlg = page.getByRole("dialog", { name: "Editar regra de conciliação" });
  await expect(dlg.getByRole("switch", { name: "Regra ativa" })).toHaveAttribute("aria-checked", "false");
  await dlg.getByTestId("regra-salvar").click();
  await expect(dlg).toHaveCount(0);

  regras = (await api.get("/financeiro/conciliacao/regras")) as { id: string; nome: string; valor_max: string; ativa: boolean }[];
  expect(regras.find((r) => r.id === criada.id)!.ativa).toBe(false);
});

test("CEL-14A (item 3): configuração de cartões não mistura dados da loja A ao trocar para a loja B", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const api = await empresaPorApi(
    request,
    { prefixo: "cfg14a", empresa: "Matriz Cartões A", nome: "Admin Cart14A", base },
    info,
  );
  const contaA = await contaBancaria(api);
  const lojasAntes = (await api.get("/lojas")) as { id: string; nome: string }[];
  const lojaA = lojasAntes[0];
  const nomeB = "Filial Cartões B";
  const lojaB = (await api.post("/lojas", { nome: nomeB })) as { id: string; nome: string };

  // Grava configuração própria da loja A pela API
  const salvarA = await request.put(`${base}/v1/financeiro/cartoes/adquirentes/stone/config`, {
    headers: api.cabecalho,
    data: {
      codigo_afiliacao: "111111111",
      conta_bancaria_id: contaA,
      plano_taxa_id: "00000000-0000-0000-0000-000000000000",
      tolerancia_dias: 3,
      tolerancia_valor: "0.05",
      mdr_credito: "3.50",
      mdr_debito: "1.80",
      tolerancia_taxa: "0.10",
    },
  });
  expect(salvarA.ok(), await salvarA.text()).toBeTruthy();

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto("/financeiro/conciliacao/cartoes");
  await expect(page.getByRole("heading", { level: 1, name: "Conciliação de cartões" })).toBeVisible();

  // Com duas lojas, o login entra pela primeira em ordem de nome (a B, ainda sem configuração): passa para a matriz (A)
  await pedirNoTopo(page, lojaA.nome);
  await cortinaSaiu(page, lojaA.nome);

  // Abre configuração na loja A e fecha sem alterar
  await page.getByTestId("cartoes-config").click();
  let dlg = page.getByRole("dialog", { name: "Configurar a conciliação da Stone" });
  // roteiro:cartoes:ok troca de loja na configuração da Stone (sem importação de arquivo)
  await expect(dlg.getByTestId("cartoes-cfg-codigo")).toHaveValue("111111111");
  await expect(dlg.getByTestId("cartoes-cfg-mdr-credito")).toHaveValue(/3[.,]5/);
  await dlg.getByRole("button", { name: "Cancelar" }).click();
  await expect(dlg).toHaveCount(0);

  // Troca para a loja B
  await pedirNoTopo(page, nomeB);
  await cortinaSaiu(page);
  await expect(page.getByTestId("cartoes-sem-conta")).toBeVisible();

  // Abre configuração na loja B: não pode herdar código, conta nem taxa da loja A
  await page.getByTestId("cartoes-config").click();
  dlg = page.getByRole("dialog", { name: "Configurar a conciliação da Stone" });
  // roteiro:cartoes:ok troca de loja na configuração da Stone (sem importação de arquivo)
  await expect(dlg.getByTestId("cartoes-cfg-codigo")).toHaveValue("");
  await expect(dlg.getByTestId("cartoes-cfg-mdr-credito")).not.toHaveValue(/3[.,]5/);
  // roteiro:cartoes:ok troca de loja na configuração da Stone (sem importação de arquivo)
  await dlg.getByTestId("cartoes-cfg-codigo").fill("222222222");
  await dlg.getByTestId("cartoes-cfg-mdr-credito").fill("2,25");
  await dlg.getByTestId("cartoes-config-salvar").click();
  await expect(page.getByText("Configuração salva.")).toBeVisible();
  await expect(dlg).toHaveCount(0);

  // Volta à loja A com a configuração dela falhando: a da B não aparece como se fosse da A, e há como tentar de novo
  const falhaCfg = await falharLista(page, new RegExp(`/cartoes/adquirentes/stone/config\\?loja_id=${lojaA.id}`), 10);
  await pedirNoTopo(page, lojaA.nome);
  await cortinaSaiu(page, lojaA.nome);
  await expect(page.getByTestId("erro-opcoes")).toContainText("a configuração da conciliação de cartões");
  await page.getByTestId("cartoes-config").click();
  await expect(dlg).toHaveCount(0);
  await falhaCfg.parar();
  const relida = page.waitForResponse((r) => r.url().includes(`/cartoes/adquirentes/stone/config?loja_id=${lojaA.id}`) && r.ok());
  await page.getByTestId("erro-opcoes").getByRole("button", { name: "Tentar novamente" }).click();
  await (await relida).finished();
  await expect(page.getByTestId("erro-opcoes")).toHaveCount(0);
  // o toque dado com a consulta em erro não fica pendurado: a janela não abre sozinha, a pessoa toca de novo
  await expect(dlg).toHaveCount(0);
  await page.getByTestId("cartoes-config").click();
  // roteiro:cartoes:ok troca de loja na configuração da Stone (sem importação de arquivo)
  await expect(dlg.getByTestId("cartoes-cfg-codigo")).toHaveValue("111111111");
  await dlg.getByRole("button", { name: "Cancelar" }).click();
  await expect(dlg).toHaveCount(0);

  // Confere ambas as lojas pela API: nenhuma sobrescreveu a outra
  const cfgA = (await api.get(`/financeiro/cartoes/adquirentes/stone/config?loja_id=${lojaA.id}`)) as {
    codigo_afiliacao: string;
    conta_bancaria_id: string | null;
    mdr_credito: string;
  };
  const cfgB = (await api.get(`/financeiro/cartoes/adquirentes/stone/config?loja_id=${lojaB.id}`)) as {
    codigo_afiliacao: string;
    conta_bancaria_id: string | null;
    mdr_credito: string;
  };
  expect(cfgA.codigo_afiliacao).toBe("111111111");
  expect(cfgA.conta_bancaria_id).toBe(contaA);
  expect(Number(cfgA.mdr_credito)).toBeCloseTo(3.5, 2);

  expect(cfgB.codigo_afiliacao).toBe("222222222");
  expect(cfgB.conta_bancaria_id || "").toBe("");
  expect(Number(cfgB.mdr_credito)).toBeCloseTo(2.25, 2);
});
