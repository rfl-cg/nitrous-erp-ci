import { expect, test } from "@playwright/test";
import { CERT_TESTE as CERT, CHAVE_TESTE as CHAVE, emitirBoletoNaContaAReceber, empresaDeBanco, gerarPixDinamico, prepararBoletoPorApi, prepararContaBancaria } from "./helpers/banco-api";
import { entrar } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";

// CON-02b: «Conectar pela API» do Sicoob (756) na conta bancária, boleto com Pix emitido pela API, Pix dinâmico e extrato da conta: o
// mesmo fluxo dos outros bancos (mobile-banco-inter.spec.ts e mobile-banco-itau-c6.spec.ts). O Sicoob pede o número do cliente e a modalidade, não
// pede client_secret, e começa só com a cobrança ligada (Pix e extrato pedem escopos próprios). O banco é o simulado em memória do servidor
// (NITROUS_BANCOS_API_SIMULADO=1): nenhuma chamada real. O certificado de fixtures/ é só de teste. O roteiro comum está em helpers/banco-api.ts.
// Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os cinco).

test("Sicoob pela API: conectar a conta, emitir boleto com Pix, gerar Pix dinâmico e buscar o extrato", async ({ page, request }, info) => {
  const api = await empresaDeBanco(request, { prefixo: "756", empresa: "Sicoob E2E", nome: "Operador Sicoob" }, info);
  const contaId = await prepararContaBancaria(api, { nome: "Sicoob PJ", banco: "Sicoob", agencia: "3001", conta: "12345-6" });
  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // 1) conectar a conta: o banco vem do nome da conta; sem client_secret; nada do que foi enviado volta na tela
  await page.goto("/financeiro/auxiliares");
  await page.getByTestId("linha-conta").filter({ hasText: "Sicoob PJ" }).getByRole("button", { name: /Editar/ }).click();
  const secao = page.getByTestId("banco-api");
  await expect(secao).toBeVisible();
  await expect(secao.getByTestId("banco-api-banco")).toHaveValue("756");
  await expect(secao).toContainText("Conectar pela API do Sicoob");
  await expect(secao.getByTestId("banco-api-app-key")).toHaveCount(0);
  await expect(secao.getByTestId("banco-api-variacao")).toHaveCount(0);
  await secao.getByTestId("banco-api-client-id").fill("e2e-client-WXYZ");
  await secao.getByTestId("banco-api-crt").setInputFiles(CERT);
  await secao.getByTestId("banco-api-key").setInputFiles(CHAVE);
  // sem o número do cliente o servidor recusa e a tela mostra o motivo
  await secao.getByTestId("banco-api-salvar").click();
  await expect(secao.getByText(/número do cliente de cobrança do Sicoob/).first()).toBeVisible();
  await secao.getByTestId("banco-api-cliente").fill("25546454");
  await secao.getByLabel("Cobrança Pix (QR dinâmico)").check();
  await secao.getByLabel("Extrato da conta para a conciliação").check();
  await secao.getByTestId("banco-api-salvar").click();
  const status = secao.getByTestId("banco-api-status");
  await expect(status).toContainText("…WXYZ");
  await expect(status).toContainText("Integracao Nitrous E2E");
  await expect(secao.getByTestId("banco-api-banco")).toBeDisabled();
  await expect(secao.getByTestId("banco-api-cliente")).toHaveValue("25546454");
  await expect(secao.getByTestId("banco-api-carteira")).toHaveValue("1"); // modalidade padrão: simples com registro
  await expect(secao).toContainText("Cooperativa e conta: 3001 / 12345-6");
  await secao.getByTestId("banco-api-testar").click();
  await expect(status).toContainText("Conectada");
  await secao.getByTestId("banco-api-webhook-registrar").click();
  await expect(secao.getByTestId("banco-api-webhook")).toContainText("Registrado no banco");
  await secao.getByTestId("banco-api-extrato").click();
  await expect(page.getByText("Nenhum lançamento novo")).toBeVisible();
  if (info.project.use.hasTouch) await semRolagemLateral(page);
  await page.keyboard.press("Escape");

  // 2) a forma de pagamento «Boleto» passa a emitir pela API do banco
  const ctx = await prepararBoletoPorApi(page, api, { contaId, nomeConta: "Sicoob PJ", banco: "756", formaNome: "Boleto Sicoob" });

  // 3) emitir o boleto a partir de uma conta a receber
  const emitido = await emitirBoletoNaContaAReceber(page, api, ctx, "756", info);

  // 4) Pix dinâmico pelo banco, no recebimento (vence hoje: aparece na lista do mês)
  await gerarPixDinamico(page, api, emitido, info);
  if (info.project.use.hasTouch) await semRolagemLateral(page);
});
