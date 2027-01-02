import { expect, test } from "@playwright/test";
import { CERT_TESTE as CERT, CHAVE_TESTE as CHAVE, emitirBoletoNaContaAReceber, empresaDeBanco, prepararBoletoPorApi, prepararContaBancaria } from "./helpers/banco-api";
import { entrar } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";

// CON-02c: «Conectar pela API» do Bradesco (237) na conta bancária e boleto com Pix emitido pela API: o mesmo fluxo dos outros bancos
// (mobile-banco-sicoob.spec.ts). O Bradesco pede o CNPJ do beneficiário e o produto da cobrança, só emite boleto com Pix (sem Pix avulso, extrato
// nem aviso de Pix) e a conexão nasce desligada até a pessoa conferir o contrato com o banco. O banco é o simulado em memória do servidor
// (NITROUS_BANCOS_API_SIMULADO=1): nenhuma chamada real. O certificado de fixtures/ é só de teste.
// O roteiro comum (empresa por token, conta bancária, forma «Boleto» e boleto na conta a receber) está em helpers/banco-api.ts; aqui fica só a conexão.
// Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os cinco).

test("Bradesco pela API: conectar a conta (nasce desligada), emitir boleto com Pix e consultar no banco", async ({ page, request }, info) => {
  const api = await empresaDeBanco(request, { prefixo: "237", empresa: "Bradesco E2E", nome: "Operador Bradesco" }, info);
  const contaId = await prepararContaBancaria(api, { nome: "Bradesco PJ", banco: "Bradesco", agencia: "1234", conta: "123456-7" });
  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // 1) conectar a conta: o banco vem do nome da conta; sem client_secret; nada do que foi enviado volta na tela
  await page.goto("/financeiro/auxiliares");
  await page.getByTestId("linha-conta").filter({ hasText: "Bradesco PJ" }).getByRole("button", { name: /Editar/ }).click();
  const secao = page.getByTestId("banco-api");
  await expect(secao).toBeVisible();
  await expect(secao.getByTestId("banco-api-banco")).toHaveValue("237");
  await expect(secao).toContainText("Conectar pela API do Bradesco");
  await expect(secao.getByTestId("banco-api-app-key")).toHaveCount(0);
  await expect(secao.getByTestId("banco-api-variacao")).toHaveCount(0);
  // só boleto com Pix: sem Pix avulso, extrato nem aviso de pagamentos
  await expect(secao.getByLabel("Cobrança Pix (QR dinâmico)")).toHaveCount(0);
  await expect(secao.getByTestId("banco-api-webhook-registrar")).toHaveCount(0);
  await secao.getByTestId("banco-api-client-id").fill("e2e-client-WXYZ");
  await secao.getByTestId("banco-api-client-secret").fill("e2e-segredo");
  await secao.getByTestId("banco-api-crt").setInputFiles(CERT);
  await secao.getByTestId("banco-api-key").setInputFiles(CHAVE);
  // sem o CNPJ do beneficiário o servidor recusa e a tela mostra o motivo; CNPJ com dígito errado também
  await secao.getByTestId("banco-api-salvar").click();
  await expect(secao.getByRole("alert")).toBeVisible();
  await expect(secao.getByTestId("banco-api-beneficiario")).toBeFocused();
  await secao.getByTestId("banco-api-beneficiario").fill("11222333000180");
  await secao.getByTestId("banco-api-carteira").fill("9");
  await secao.getByTestId("banco-api-salvar").click();
  await expect(secao.getByTestId("banco-api-salvar")).toHaveText("Conectar");
  await expect(secao.getByRole("alert")).toBeVisible();
  await expect(secao.getByTestId("banco-api-beneficiario")).toBeFocused();
  await secao.getByTestId("banco-api-beneficiario").fill("11222333000181");
  await secao.getByTestId("banco-api-salvar").click();
  const status = secao.getByTestId("banco-api-status");
  await expect(status).toContainText("…WXYZ");
  await expect(status).toContainText("Integracao Nitrous E2E");
  await expect(secao.getByTestId("banco-api-banco")).toBeDisabled();
  await expect(secao.getByTestId("banco-api-beneficiario")).toHaveValue("11222333000181");
  await expect(secao.getByTestId("banco-api-carteira")).toHaveValue("9");
  await expect(secao).toContainText("Agência e conta: 1234 / 123456-7");
  // nasce desligada: a pessoa liga depois de conferir o contrato com o banco
  await expect(status).toContainText("Desativada");
  await secao.getByLabel("Conexão ativa").check();
  await secao.getByTestId("banco-api-salvar").click();
  await expect(status).not.toContainText("Desativada");
  await secao.getByTestId("banco-api-testar").click();
  await expect(status).toContainText("Conectada");
  if (info.project.use.hasTouch) await semRolagemLateral(page);
  await page.keyboard.press("Escape");

  // 2) a forma de pagamento «Boleto» passa a emitir pela API do banco
  const ctx = await prepararBoletoPorApi(page, api, { contaId, nomeConta: "Bradesco PJ", banco: "237", formaNome: "Boleto Bradesco" });

  // 3) emitir o boleto a partir de uma conta a receber
  await emitirBoletoNaContaAReceber(page, api, ctx, "237", info);

  if (info.project.use.hasTouch) await semRolagemLateral(page);
});
