// UX-21b: os três campos de parcelamento da forma de pagamento (financeiro/Auxiliares) levam os limites da API
// (`FinFormaPagamentoInput`: parcelas 0 a 120, intervalo e 1.ª parcela 0 a 365). Digitar 500 parcelas ajusta para 120 ao sair
// do campo e a gravação não volta 422; 0 mostra o padrão («0 = 12», «0 = 30») e grava 12 × 30 dias. O erro de campo da API
// aparece debaixo do intervalo e da 1.ª parcela (antes só as parcelas tinham `error`).
import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { SENHA } from "./helpers/empresa";
import { semRolagemLateral, verificaNaTela, emTodasAsLarguras } from "./helpers/layout";
import { respostaProblema } from "./helpers/falhar-rota";
import { TEMPO } from "./helpers/tempos";

/** Resposta 422 no formato da API (RFC 9457 com `errors[].location`). */
const recusa = (campos: Record<string, string>) =>
  respostaProblema(422, "Unprocessable Entity", {
    type: null, detail: "validation failed",
    errors: Object.entries(campos).map(([campo, message]) => ({ location: `body.${campo}`, message })),
  });

test("forma de pagamento: parcelas, intervalo e 1.ª parcela no limite da API, com padrão e erro de campo", async ({
  browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor,
}, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const tamanho = viewport ?? { width: 1366, height: 768 };
  const page = await browser.newPage({ baseURL, viewport: tamanho, isMobile, hasTouch, deviceScaleFactor });
  try {
    const { email, post } = await empresaPorApi(page.request, { prefixo: "ux21b", empresa: "Loja Formas UX21b", nome: "Admin Formas" }, info);
    await post("/primeiro-acesso/encerrar", { acao: "dispensar" });
    const sessao = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
    expect(sessao.ok(), await sessao.text()).toBeTruthy();

    // Toda gravação de forma que chegar à API fica registrada: nenhuma pode voltar 422.
    const respostas: number[] = [];
    page.on("response", (r) => {
      if (/\/v1\/financeiro\/formas-pagamento(\/[^/?]+)?$/.test(new URL(r.url()).pathname) && ["POST", "PUT"].includes(r.request().method())) respostas.push(r.status());
    });

    await page.goto("/financeiro/auxiliares");
    await page.getByRole("tab", { name: "Formas de pagamento" }).click();
    await page.getByTestId("nova-forma").click();
    const modal = page.getByRole("dialog", { name: "Nova forma de pagamento" });
    await modal.getByTestId("forma-nome").fill("Crediário UX21b");

    const parcelas = modal.getByTestId("forma-max-parcelas");
    const intervalo = modal.getByTestId("forma-intervalo-dias");
    const primeira = modal.getByTestId("forma-prazo-primeira");

    await test.step("500 parcelas viram 120; 999 dias viram 365", async () => {
      await parcelas.fill("500");
      await parcelas.blur();
      await expect(parcelas).toHaveValue("120");
      await intervalo.fill("999");
      await intervalo.blur();
      await expect(intervalo).toHaveValue("365");
      await primeira.fill("999");
      await primeira.blur();
      await expect(primeira).toHaveValue("365");
    });

    await test.step("o padrão de 0 aparece nos dois campos que têm padrão", async () => {
      const campo = (rotulo: string) => modal.locator("label.f").filter({ hasText: rotulo });
      await expect(campo("Nº máximo de parcelas").locator("small.hint")).toHaveText("0 = 12");
      await expect(campo("Intervalo entre parcelas").locator("small.hint")).toHaveText("0 = 30");
      await expect(campo("1ª parcela").locator("small.hint")).toHaveCount(0);
      // No toque, a largura do perfil; no computador, 1366 e 1920. Claro e escuro, sem rolagem lateral.
      await emTodasAsLarguras(page, async ({ width: largura, tema }) => {
        for (const rotulo of ["Nº máximo de parcelas", "Intervalo entre parcelas"]) {
          await campo(rotulo).scrollIntoViewIfNeeded();
          await verificaNaTela(campo(rotulo).locator("small.hint"), `Dica de ${rotulo} (${largura} px, ${tema})`);
        }
        await semRolagemLateral(page, { referencia: "janela", mensagem: `rolagem lateral (${largura} px, ${tema})` });
      }, { larguras: hasTouch ? [tamanho.width] : [1366, 1920], altura: tamanho.height });
      await page.setViewportSize(tamanho);
    });

    await test.step("a API recusa o intervalo e a 1.ª parcela: o erro fica debaixo de cada campo", async () => {
      await page.route("**/v1/financeiro/formas-pagamento", (r) => (r.request().method() === "POST"
        ? r.fulfill(recusa({ intervalo_dias: "Intervalo fora do permitido.", prazo_primeira_dias: "Prazo fora do permitido." }))
        : r.fallback()));
      await modal.getByTestId("salvar-forma").click();
      await expect(modal.locator("label.f.has-error").filter({ hasText: "Intervalo entre parcelas" })).toContainText("Intervalo fora do permitido.");
      await expect(modal.locator("label.f.has-error").filter({ hasText: "1ª parcela" })).toContainText("Prazo fora do permitido.");
      await page.unroute("**/v1/financeiro/formas-pagamento");
      respostas.length = 0; // a recusa acima foi simulada; daqui em diante só contam as respostas da API de verdade
    });

    await test.step("gravar com 120 parcelas passa sem 422", async () => {
      await modal.getByTestId("salvar-forma").click();
      await expect(modal).toBeHidden();
      const linha = page.getByTestId("linha-forma").filter({ hasText: "Crediário UX21b" });
      await expect(linha).toContainText("até 120 vezes · 365 dias");
    });

    await test.step("0 parcelas e 0 dias gravam o padrão 12 × 30 dias", async () => {
      await page.getByRole("button", { name: "Editar Crediário UX21b", exact: true }).click();
      const editar = page.getByRole("dialog", { name: "Editar forma de pagamento" });
      await editar.getByTestId("forma-max-parcelas").fill("0");
      await editar.getByTestId("forma-intervalo-dias").fill("0");
      await editar.getByTestId("salvar-forma").click();
      await expect(editar).toBeHidden();
      await expect(page.getByTestId("linha-forma").filter({ hasText: "Crediário UX21b" })).toContainText("até 12 vezes · 30 dias");
    });

    expect(respostas.length, "gravações que chegaram à API").toBe(2);
    expect(respostas.filter((s) => s === 422), "nenhuma gravação voltou 422").toEqual([]);
    expect(respostas.every((s) => s < 300), `respostas: ${respostas.join(", ")}`).toBe(true);
  } finally {
    await page.close();
  }
});
