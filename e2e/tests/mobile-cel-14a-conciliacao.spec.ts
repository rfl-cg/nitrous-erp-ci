// CEL-14A: conciliação bancária, regras salvas e conciliação de cartões no celular (390 e 360 px, claro e escuro, 200%).
// Cobre: conferência um a um (`conciliacao.webp`), sugestão com motivo, aceitar, selecionar outra conta, criar a partir do
// extrato, ignorar, desfazer, progresso e saldo, regras, recebíveis de cartão, trava contra envio duplicado na rotação
// (390×844 → 844×390 com POST retido), motivo de botão desabilitado, ausência de «Sair sem salvar?» após salvar, erro e offline.
import { expect, test, type Locator } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { falharLista } from "./helpers/falhar-rota";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { escolherDaLista } from "./helpers/listas";
import { ofx } from "./helpers/ofx";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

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
        { data: compacta(DATA_3), valor: "-49.90", fitid: "C14A3", memo: "TARIFA PACOTE EMPRESARIAL" },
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

      // 3) cria conta a partir da linha (botão desabilitado explica o motivo antes de escolher plano)
      await page.getByTestId("linha-ext").filter({ hasText: "TARIFA" }).click();
      await page.getByTestId("criar-lancamento").click();
      const criarDlg = page.getByRole("dialog", { name: "Criar pagamento a partir da linha" });
      if (celular) {
        await expect(criarDlg.getByTestId("criar-confirmar")).toBeDisabled();
        await expect(criarDlg.getByRole("note")).toContainText("Selecione o plano de contas");
      }
      await escolherDaLista(criarDlg.getByTestId("criar-plano"), despesa);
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
      if (celular) {
        await clicarProtegido(page.getByRole("dialog").getByRole("button", { name: "Desfazer" }));
      }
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
