import { competenciaAtual, hoje } from "./datas";
import { expect, test } from "@playwright/test";
import { conferirAlturaDeToque, verificaLayout } from "./helpers/layout";
import { emailsPara } from "./helpers/mailpit";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { TEMPO } from "./helpers/tempos";
import { abrirSecaoFin, itemAcaoFin } from "./helpers/financeiro-celular";

// FIN-06: aba «Envios» da ficha do lançamento (a mesma tabela dos envios da nota fiscal).
// Roda no computador e nos perfis de toque; a asserção usa isMobile e a largura da janela, não o nome do perfil.

test("aba Envios do lançamento: vazia, com o e-mail do Pix enviado e sem rolagem lateral", async ({ page, isMobile }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const largura = page.viewportSize()?.width ?? 1920;
  const minimo = isMobile || largura < 1100 ? 44 : 0;
  const email = emailUnico("envios", info);
  await cadastrarEmpresa(page, "Envios Lancamento E2E", email, { nome: "Admin Envios" });
  const { get, post, put } = await apiLogada(page.request, email);
  const contas = (await get("/financeiro/contas-bancarias")).items; // a lista inteira: o spec lê o nome da conta
  const conta = await contaBancaria({ get });
  const plano = await planoDeContas({ get }, "receita"); // conta de recebimento (1.1.1 é de pagamento)
  const boleto = await formaDePagamento({ get }, "boleto");
  await put(`/financeiro/contas-bancarias/${conta}`, { nome: contas[0].nome, pix_tipo: "cnpj", pix_chave: "42407426000104" });
  const criar = async (descricao: string) =>
    (await post("/financeiro/contas-a-receber", { descricao, competencia: competenciaAtual(), vencimento: hoje(), valor: "250,00", plano_conta_id: plano, forma_pagamento_id: boleto, conta_bancaria_id: conta })).id as string;
  const semEnvio = await criar("Sem nenhum envio");
  const comEnvio = await criar("Com Pix enviado");
  const envio = await post(`/financeiro/contas-a-receber/${comEnvio}/enviar-pix`, { para: "cliente.envios@nitrous.test" });
  expect(envio.enviado).toBe(true);

  // sem envios: o texto da referência
  await page.goto(`/financeiro/contas-a-receber/${semEnvio}`);
  await abrirSecaoFin(page, info, "Envios");
  await expect(page.getByText("Ainda não há envios.")).toBeVisible();
  await expect(page.getByText("O histórico de envios para este lançamento será exibido aqui")).toBeVisible();
  await verificaLayout(page, { minimo });

  // com o Pix enviado: documento, canal, destinatário e estado
  await page.goto(`/financeiro/contas-a-receber/${comEnvio}`);
  await abrirSecaoFin(page, info, "Envios");
  const lista = page.getByTestId("lista-envios");
  await expect(lista).toBeVisible();
  await expect(lista.locator("li")).toHaveCount(1);
  await expect(lista).toContainText("Pix");
  await expect(lista).toContainText("E-mail");
  await expect(lista).toContainText("cliente.envios@nitrous.test");
  await expect(lista).toContainText("Enviado");
  await verificaLayout(page, { minimo, conteudo: "[data-testid=lista-envios]" });

  // FIN-07: fatura e recibo por e-mail pelo menu da ficha; o Mailpit recebe e a aba mostra os três envios
  await post(`/financeiro/contas-a-receber/${comEnvio}/baixas`, { data: hoje() });
  await page.goto(`/financeiro/contas-a-receber/${comEnvio}`);
  const enviarPeloMenu = async (item: string, nomeCel: string, destino: string) => {
    await page.getByRole("button", { name: "Mais ações" }).click();
    await itemAcaoFin(page, info, item, nomeCel).click();
    const campo = page.getByTestId("documento-para");
    await expect(campo).toBeVisible();
    if (minimo) conferirAlturaDeToque((await campo.boundingBox())?.height ?? 0);
    await campo.fill(destino);
    await page.getByTestId("documento-enviar").click();
    await expect(campo).toBeHidden();
  };
  await enviarPeloMenu("enviar-fatura", "Enviar fatura por e-mail", "fatura.envios@nitrous.test");
  await enviarPeloMenu("enviar-recibo", "Enviar recibo por e-mail", "recibo.envios@nitrous.test");
  await abrirSecaoFin(page, info, "Envios");
  await expect(lista.locator("li")).toHaveCount(3);
  await expect(lista).toContainText("Recibo");
  await expect(lista).toContainText("Fatura");
  await expect(lista).toContainText("recibo.envios@nitrous.test");
  await verificaLayout(page, { minimo, conteudo: "[data-testid=lista-envios]" });
  // o e-mail chegou ao Mailpit
  await expect.poll(async () => (await emailsPara(page.request, "recibo.envios@nitrous.test")).length, { timeout: 15_000 }).toBeGreaterThanOrEqual(1);
});
