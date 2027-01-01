import { esperarFechamentoDasFolhas } from "./helpers/esperas";
import { competenciaAtual, hoje } from "./datas";
import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";
import { ehCelularFin, itemAcaoFin } from "./helpers/financeiro-celular";

// FIN-01: recibo (pagar e receber, só quitado) e fatura (só receber) com o texto padrão das configurações.
// Roda no computador e nos perfis de toque (mobile-*.spec.ts); a asserção usa isMobile e a largura da janela, não o nome do perfil.

test("recibo e fatura do lançamento: menu, conteúdo, texto padrão e layout A4", async ({ page, isMobile }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const largura = page.viewportSize()?.width ?? 1920;
  const minimo = isMobile || largura < 1100 ? 44 : 0;
  const email = emailUnico("recibo", info);
  await page.addInitScript(() => {
    window.print = () => {
      (window as unknown as { __imprimiu: number }).__imprimiu = ((window as unknown as { __imprimiu?: number }).__imprimiu ?? 0) + 1;
    };
  });
  await cadastrarEmpresa(page, "Recibo Fatura E2E", email, { nome: "Admin Recibo" });
  const { get, post, put } = await apiLogada(page.request, email);
  const conta = await contaBancaria({ get });
  // cada tipo pede uma conta do plano com a mesma movimentação: despesa (Aluguel) paga, receita (Vendas de produtos) recebe
  const planos = { pagar: await planoDeContas({ get }, "despesa"), receber: await planoDeContas({ get }, "receita") };
  const plano = (tipo: "pagar" | "receber") => planos[tipo];
  const boleto = await formaDePagamento({ get }, "boleto");
  const criar = async (tipo: "pagar" | "receber", descricao: string, valor: string) => {
    const r = await post(`/financeiro/contas-a-${tipo}`, { descricao, competencia: competenciaAtual(), vencimento: hoje(), valor, plano_conta_id: plano(tipo), forma_pagamento_id: boleto, conta_bancaria_id: conta });
    return r.id as string;
  };
  const baixar = async (tipo: "pagar" | "receber", id: string) => post(`/financeiro/contas-a-${tipo}/${id}/baixas`, {});
  const quitada = await criar("receber", "Venda do balcão", "1.234,56");
  await baixar("receber", quitada);
  const aberta = await criar("receber", "Venda a prazo", "300,00");
  const paga = await criar("pagar", "Aluguel da loja", "1.000,00");
  await baixar("pagar", paga);
  await put("/financeiro/configuracoes", { texto_fatura: "Pague até o vencimento. Obrigado!" });

  // menu ⋮ do Ver: o que aparece depende do lado e da situação
  const itens = async (rota: string) => {
    await page.goto(rota);
    await page.getByRole("button", { name: "Mais ações" }).click();
  };
  await itens(`/financeiro/contas-a-receber/${quitada}`);
  await expect(itemAcaoFin(page, info, "imprimir-recibo", "Imprimir recibo")).toBeVisible();
  await expect(itemAcaoFin(page, info, "imprimir-fatura", "Imprimir fatura")).toBeVisible();
  await page.keyboard.press("Escape");
  await esperarFechamentoDasFolhas(page);
  await itens(`/financeiro/contas-a-receber/${aberta}`);
  await expect(itemAcaoFin(page, info, "imprimir-fatura", "Imprimir fatura")).toBeVisible();
  await expect(itemAcaoFin(page, info, "imprimir-recibo", "Imprimir recibo")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await esperarFechamentoDasFolhas(page);
  await itens(`/financeiro/contas-a-pagar/${paga}`);
  await expect(itemAcaoFin(page, info, "imprimir-recibo", "Imprimir recibo")).toBeVisible();
  await expect(itemAcaoFin(page, info, "imprimir-fatura", "Imprimir fatura")).toHaveCount(0);

  // o clique abre o documento numa aba nova em qualquer aparelho (imprimirDocumento com URL; a folha de ações é só para imprimir a própria tela)
  const [aba] = await Promise.all([page.waitForEvent("popup"), itemAcaoFin(page, info, "imprimir-recibo", "Imprimir recibo").click()]);
  expect(aba.url()).toContain(`/imprimir/recibo?tipo=pagar&id=${paga}`);
  await aba.close();

  // lista: o ⋮ da linha também tem o recibo (no celular a linha não tem menu ⋮; o recibo fica no detalhe da conta)
  if (!ehCelularFin(info)) {
    await page.goto("/financeiro/contas-a-pagar");
    await page.getByRole("button", { name: /Mais ações do lançamento/ }).first().click();
    await expect(page.getByTestId("imprimir-recibo")).toBeVisible();
    await expect(page.getByTestId("imprimir-fatura")).toHaveCount(0);
    await page.keyboard.press("Escape");
  }

  // recibo: valor, extenso, forma, conta, quem deu a baixa
  await esperarFechamentoDasFolhas(page);
  await page.goto(`/imprimir/recibo?tipo=receber&id=${quitada}`);
  const recibo = page.getByTestId("documento-recibo");
  await expect(recibo).toBeVisible();
  await expect(page.getByTestId("recibo-valor")).toContainText("1.234,56");
  await expect(page.getByTestId("recibo-extenso")).toHaveText("mil, duzentos e trinta e quatro reais e cinquenta e seis centavos");
  await expect(recibo).toContainText("Recebemos de");
  await expect(recibo).toContainText("Venda do balcão");
  await expect(recibo).toContainText("Recebido por: Admin Recibo");
  await expect(recibo.getByRole("columnheader", { name: "Forma de recebimento" })).toBeVisible();
  await verificaLayout(page, { minimo, conteudo: "[data-testid=documento-recibo]" });
  if (!isMobile && largura >= 1100) await expect.poll(() => page.evaluate(() => (window as unknown as { __imprimiu?: number }).__imprimiu ?? 0)).toBeGreaterThan(0);

  // impressão A4: sem barra e sem moldura, e a folha cabe em 210 mm (794 px) sem rolagem lateral
  await page.setViewportSize({ width: 794, height: 1123 });
  await page.emulateMedia({ media: "print" });
  await expect(page.locator(".doc-bar")).toBeHidden();
  const medidas = await page.evaluate(() => {
    const d = document.querySelector("[data-testid=documento-recibo]") as HTMLElement;
    return { borda: getComputedStyle(d).borderTopWidth, direita: d.getBoundingClientRect().right };
  });
  expect(medidas.borda).toBe("0px");
  await semRolagemLateral(page, { referencia: "dispositivo" });
  expect(medidas.direita).toBeLessThanOrEqual(794);
  await page.emulateMedia({ media: "screen" });
  await page.setViewportSize({ width: largura, height: page.viewportSize()?.height ?? 900 });

  // recibo a pagar
  await page.goto(`/imprimir/recibo?tipo=pagar&id=${paga}`);
  await expect(page.getByTestId("documento-recibo")).toContainText("Pagamos a");
  await expect(page.getByTestId("recibo-extenso")).toHaveText("mil reais");
  await expect(page.getByTestId("documento-recibo")).toContainText("Pago por: Admin Recibo");

  // fatura: texto padrão das configurações, editável na própria tela; recibo de conta em aberto é recusado
  await page.goto(`/imprimir/fatura?tipo=receber&id=${aberta}`);
  const fatura = page.getByTestId("documento-fatura");
  await expect(fatura).toBeVisible();
  await expect(page.getByTestId("fatura-obs")).toHaveText("Pague até o vencimento. Obrigado!");
  await expect(page.getByTestId("fatura-saldo")).toContainText("300,00");
  await page.getByTestId("fatura-texto").fill("Pix na chave da loja.");
  await expect(page.getByTestId("fatura-obs")).toHaveText("Pix na chave da loja.");
  await verificaLayout(page, { minimo, conteudo: "[data-testid=documento-fatura]" });
  await page.goto(`/imprimir/recibo?tipo=receber&id=${aberta}`);
  await expect(page.getByTestId("documento-erro")).toContainText("quitado");
});
