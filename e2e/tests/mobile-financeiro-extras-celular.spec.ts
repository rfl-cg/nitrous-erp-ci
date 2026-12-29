// CEL-13B: contas fixas, cheques, cartões, crédito do cliente, adiantamentos, transferência e cadastros do financeiro
// no celular. Confere prévia e confirmação protegida da transferência com saldos resultantes, proteção contra registro
// duplicado, erro em campo dentro da seção recolhível, geração de conta fixa protegida, devolução e estorno de créditos,
// índice de auxiliares, preservação na rotação, claro/escuro e texto em 200% sem rolagem lateral.
import { expect, test, type Locator } from "@playwright/test";
import { DIA_FISCAL, MEIO_DIA_FISCAL, somarDias } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { aplicarTema, semRolagemLateral, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { contarRequisicoes, segurarRequisicao } from "./helpers/requisicoes";
import { TEMPO } from "./helpers/tempos";

const run = Date.now().toString(36);

async function clicarProtegido(bt: Locator) {
  await expect(bt).toBeVisible();
  await expect(bt).not.toHaveAttribute("aria-disabled", "true");
  await bt.click();
}

test("CEL-13B: transferência com prévia de saldos e idempotência, conta fixa protegida, crédito e auxiliares", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.varredura);
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  const { celular, toque } = perfil(info);
  const minimo = toque ? 44 : 0;
  const sufixo = `${run}${info.project.name.slice(-4)}`.replace(/[^a-z0-9]/gi, "");
  const api = await empresaPorApi(request, { prefixo: "cel13b", empresa: `Fin Extras ${sufixo}`, nome: "Dono Fin Extras", base }, info);
  const { email, get, post } = api;

  const contaOrigem = await contaBancaria(api);
  const contaDestino = (await post("/financeiro/contas-bancarias", { nome: `Reserva ${sufixo}`, banco: "341", saldo_inicial: "200,00" })).id as string;
  await api.put(`/financeiro/contas-bancarias/${contaOrigem}`, { nome: `Principal ${sufixo}`, banco: "001", saldo_inicial: "1.000,00", pix_tipo: "email", pix_chave: "pix@nitrous.test" });
  const despesa = await planoDeContas(api, "despesa");
  const forma = await formaDePagamento(api, "boleto");
  const cliente = (await post("/clientes", { tipo_pessoa: "PF", nome: `Cliente Cred ${sufixo}` })).id as string;
  const fornecedor = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: `Fornecedor Fixa ${sufixo}`, razao_social: `Fornecedor Fixa ${sufixo} Ltda`, documento: "04221987000125", email: "forn.fixa@nitrous.test" })).id as string;

  await post("/financeiro/contas-fixas", {
    descricao: `Aluguel ${sufixo}`,
    valor: "1.250,00",
    pessoa_id: fornecedor,
    plano_conta_id: despesa,
    forma_pagamento_id: forma,
    conta_bancaria_id: contaOrigem,
    intervalo: 1,
    unidade: "mes",
    proximo_vencimento: somarDias(DIA_FISCAL, 15),
    gerar_dias_antes: 5,
    repeticao: "sempre",
    gerar_agora: false,
  });

  await post("/financeiro/creditos-cliente", {
    cliente_id: cliente,
    valor: "250,00",
    data: DIA_FISCAL,
    conta_bancaria_id: contaOrigem,
    forma_pagamento_id: forma,
  });

  await entrar(page, email, { exato: true, aguardarSaida: true });

  // ---- 1) Transferência: prévia De/Para/Valor + saldos resultantes, erro em seção recolhível e idempotência ----
  await test.step("transferência mostra De, Para, Valor e saldos resultantes antes de confirmar e não duplica", async () => {
    await page.goto("/financeiro/transferencia");
    await expect(page.getByRole("heading", { level: 1, name: "Transferência entre contas" })).toBeVisible();
    await page.getByTestId("transf-origem").selectOption(contaOrigem);
    await page.getByTestId("transf-destino").selectOption(contaDestino);
    await page.getByTestId("transf-valor").fill("300,00");

    if (celular) {
      const previa = page.getByTestId("transf-previa");
      await expect(previa).toBeVisible();
      await expect(previa).toContainText(`Principal ${sufixo}`);
      await expect(previa).toContainText(`Reserva ${sufixo}`);
      await expect(previa).toContainText("950,00"); // 1.000 + 250 (adiantamento) - 300 = 950,00
      await expect(previa).toContainText("500,00"); // 200 + 300 = 500,00
      await expect(previa).toContainText("300,00");

      // erro de servidor em campo dentro da seção recolhível abre a seção e leva ao campo
      await page.route("**/v1/financeiro/transferencias", (r) =>
        r.request().method() === "POST"
          ? r.fulfill(respostaProblema(422, "Unprocessable Entity", { type: null, detail: "validation failed", errors: [{ location: "body.competencia", message: "Competência em período fechado." }] }))
          : r.fallback(),
      );
      await page.getByTestId("transferir").click();
      const confirmar = page.getByRole("dialog").last().getByRole("button", { name: "Transferir", exact: true });
      await expect(page.getByRole("dialog").last()).toContainText("950,00");
      await expect(page.getByRole("dialog").last()).toContainText("500,00");
      await clicarProtegido(confirmar);
      await expect(page.getByText("Competência em período fechado.")).toBeVisible();
      await page.unroute("**/v1/financeiro/transferencias");
    }

    const posts = contarRequisicoes(page, "POST", "/v1/financeiro/transferencias");
    const preso = await segurarRequisicao(page, "/v1/financeiro/transferencias");
    const origViewport = page.viewportSize()!;
    try {
      await page.getByTestId("transferir").click();
      if (celular) {
        const confirmar = page.getByRole("dialog").last().getByRole("button", { name: "Transferir", exact: true });
        await clicarProtegido(confirmar);
      }
      await expect.poll(preso.chegaram).toBe(1);
      if (celular) {
        // gira para 844 px (troca para a vista de mesa) enquanto o POST está preso: a trava no EstadoDaTela mantém o botão desabilitado e bloqueia segundo envio
        await page.setViewportSize({ width: 844, height: origViewport.width });
        await expect(page.getByTestId("transferir")).toBeDisabled();
        await page.getByTestId("transferir").evaluate((el) => (el as HTMLElement).click());
        expect(preso.chegaram()).toBe(1);
        preso.liberar();
        await expect(page.getByText("Transferência realizada: dois lançamentos quitados")).toBeVisible();
        // após o sucesso o formulário zera na outra vista (sem ficar sujo)
        await expect(page.getByTestId("transf-valor")).toHaveValue("");
        await page.setViewportSize(origViewport);
      } else {
        // segundo clique enquanto grava não dispara um segundo POST
        await page.getByTestId("transferir").evaluate((el) => (el as HTMLElement).click());
        expect(preso.chegaram()).toBe(1);
        preso.liberar();
        await expect(page.getByText("Transferência realizada: dois lançamentos quitados")).toBeVisible();
      }
      expect(posts).toHaveLength(1);
    } finally {
      preso.liberar();
      if (celular) await page.setViewportSize(origViewport);
    }

    const transfLista = await get("/financeiro/transferencias");
    expect(transfLista.items).toHaveLength(1);
    const saldoDestino = Number((await get(`/financeiro/contas-bancarias/${contaDestino}`)).saldo);
    expect(saldoDestino).toBeCloseTo(500, 2);

    // desfazer transferência devolve o saldo
    const linha = page.getByTestId("linha-transferencia").first();
    await expect(linha).toBeVisible();
    if (celular) {
      await linha.click();
      await page.getByRole("button", { name: /Desfazer transferência/ }).click();
    } else {
      await linha.getByRole("button", { name: /Desfazer transferência/ }).click();
    }
    await clicarProtegido(page.getByRole("dialog").last().getByRole("button", { name: "Desfazer", exact: true }));
    await expect(page.getByText("Transferência desfeita")).toBeVisible();
    expect(Number((await get(`/financeiro/contas-bancarias/${contaDestino}`)).saldo)).toBeCloseTo(200, 2);
  });

  // ---- 2) Contas fixas: detalhe, geração protegida, rotação sem perder busca ----
  await test.step("contas fixas gera fatura com confirmação protegida no celular e preserva busca na rotação", async () => {
    await page.goto("/financeiro/contas-fixas");
    await expect(page.getByTestId("linha-fixa")).toHaveCount(1);
    if (celular) {
      await page.getByTestId("busca-fixa").fill(`Aluguel ${sufixo}`);
      const orig = page.viewportSize()!;
      await page.setViewportSize({ width: 844, height: orig.width });
      await expect(page.getByRole("textbox", { name: "Buscar conta fixa" })).toHaveValue(`Aluguel ${sufixo}`);
      await page.setViewportSize(orig);
      await expect(page.getByTestId("busca-fixa")).toHaveValue(`Aluguel ${sufixo}`);

      await page.getByTestId("linha-fixa").first().click();
      await page.getByTestId("fixa-gerar-agora").click();
      await clicarProtegido(page.getByRole("dialog").last().getByRole("button", { name: "Gerar fatura", exact: true }));
      await expect(page.getByText("Fatura gerada em Contas a pagar")).toBeVisible();
      const pagar = await get("/financeiro/contas-a-pagar?origem=conta_fixa&de=2000-01-01&ate=2099-12-31");
      expect(pagar.items).toHaveLength(1);
    }
  });

  // ---- 3) Crédito do cliente: devolução em dinheiro e desfazimento protegido ----
  await test.step("crédito do cliente restitui e desfaz com confirmação protegida", async () => {
    await page.goto("/financeiro/credito-cliente");
    await expect(page.getByTestId("credito-total")).toContainText("250,00");
    const linhaCli = page.getByTestId("linha-credito-cliente").filter({ hasText: `Cliente Cred ${sufixo}` });
    if (celular) await linhaCli.click();
    else await linhaCli.getByRole("button", { name: "Ver extrato" }).click();
    await expect(page.getByTestId("extrato-saldo")).toContainText("250,00");
    await page.getByTestId("devolver-credito").click();
    await page.getByTestId("confirmar-devolucao").click();
    await expect(page.getByText(/Adiantamento devolvido/)).toBeVisible();
    await expect(page.getByTestId("extrato-saldo")).toContainText("0,00");
    await page.getByTestId("desfazer-devolucao").click();
    await clicarProtegido(page.getByRole("dialog").last().getByRole("button", { name: "Desfazer devolução", exact: true }));
    await expect(page.getByText("Devolução desfeita")).toBeVisible();
    await expect(page.getByTestId("extrato-saldo")).toContainText("250,00");
  });

  // ---- 4) Auxiliares: índice rápido (molde config), chave Pix e layout claro/escuro/200% ----
  await test.step("auxiliares mantém índice, dados bancários, tema claro/escuro e texto 200% sem rolagem lateral", async () => {
    await page.goto("/financeiro/auxiliares");
    await expect(page.getByTestId("conta-pix").first()).toContainText("pix@nitrous.test");
    if (celular) {
      await page.getByRole("button", { name: "Todas as seções", exact: true }).click();
      await page.getByRole("dialog").getByRole("button", { name: /Configurações/ }).click();
      await expect(page.getByTestId("salvar-config-fin")).toBeVisible();
    }
    if (toque) await verificaLayout(page, { minimo });
    for (const tema of ["light", "dark"] as const) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page);
    }
    await aplicarTema(page, "light");
    if (celular) {
      await page.addStyleTag({ content: "html { font-size: 32px !important; }" });
      await semRolagemLateral(page);
    }
  });
});
