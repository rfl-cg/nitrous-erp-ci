import { expect, test } from "@playwright/test";
import { emitirBoletoNaContaAReceber, empresaDeBanco, prepararBoletoPorApi, prepararContaBancaria } from "./helpers/banco-api";
import { entrar } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";

// CON-02d: «Conectar pela API» do Sicredi (748) na conta bancária e boleto com Pix emitido pela API: o mesmo fluxo do Sicredi
// (mobile-banco-bradesco.spec.ts). O Sicredi não usa certificado: pede a chave da aplicação, o código de acesso, o código do beneficiário e o posto
// (a cooperativa é a agência da conta bancária), só emite boleto com Pix (sem Pix avulso, extrato nem aviso de Pix) e a conexão nasce desligada. O banco é o simulado em memória do servidor
// (NITROUS_BANCOS_API_SIMULADO=1): nenhuma chamada real.
// O roteiro comum (empresa por token, conta bancária, forma «Boleto» e boleto na conta a receber) está em helpers/banco-api.ts; aqui fica só a conexão.
// Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os cinco).

test("Sicredi pela API: conectar a conta (nasce desligada), emitir boleto com Pix e consultar no banco", async ({ page, request }, info) => {
  const api = await empresaDeBanco(request, { prefixo: "748", empresa: "Sicredi E2E", nome: "Operador Sicredi" }, info);
  const contaId = await prepararContaBancaria(api, { nome: "Sicredi PJ", banco: "Sicredi", agencia: "6789", conta: "12345-6" });
  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // 1) conectar a conta: o banco vem do nome da conta; sem client_secret; nada do que foi enviado volta na tela
  await page.goto("/financeiro/auxiliares");
  await page.getByTestId("linha-conta").filter({ hasText: "Sicredi PJ" }).getByRole("button", { name: /Editar/ }).click();
  const secao = page.getByTestId("banco-api");
  await expect(secao).toBeVisible();
  await expect(secao.getByTestId("banco-api-banco")).toHaveValue("748");
  await expect(secao).toContainText("Conectar pela API do Sicredi");
  await expect(secao.getByTestId("banco-api-app-key")).toHaveCount(0);
  await expect(secao.getByTestId("banco-api-variacao")).toHaveCount(0);
  // só boleto com Pix: sem Pix avulso, extrato nem aviso de pagamentos
  await expect(secao.getByLabel("Cobrança Pix (QR dinâmico)")).toHaveCount(0);
  await expect(secao.getByTestId("banco-api-webhook-registrar")).toHaveCount(0);
  // sem certificado: nenhum campo de arquivo
  await expect(secao.getByTestId("banco-api-crt")).toHaveCount(0);
  await expect(secao.getByTestId("banco-api-key")).toHaveCount(0);
  await expect(secao.getByTestId("banco-api-pfx")).toHaveCount(0);
  await secao.getByTestId("banco-api-client-id").fill("e2e-chave-WXYZ");
  await secao.getByTestId("banco-api-client-secret").fill("e2e-acesso");
  // sem o código do beneficiário o servidor recusa e a tela mostra o motivo; código curto também
  const esperarRecusa = async () => {
    const resp = page.waitForResponse((r) => r.request().method() === "PUT" && /\/financeiro\/contas-bancarias\/[^/]+\/api$/.test(new URL(r.url()).pathname));
    await secao.getByTestId("banco-api-salvar").click();
    expect((await resp).status()).toBe(422);
    await expect(secao.getByText(/código do beneficiário/).first()).toBeVisible();
  };
  await esperarRecusa();
  await secao.getByTestId("banco-api-beneficiario").fill("1234");
  await secao.getByTestId("banco-api-carteira").fill("3");
  await esperarRecusa();
  await secao.getByTestId("banco-api-beneficiario").fill("12345");
  await secao.getByTestId("banco-api-salvar").click();
  const status = secao.getByTestId("banco-api-status");
  await expect(status).toContainText("…WXYZ");
  await expect(status).not.toContainText("Certificado");
  await expect(secao.getByTestId("banco-api-banco")).toBeDisabled();
  await expect(secao.getByTestId("banco-api-beneficiario")).toHaveValue("12345");
  await expect(secao.getByTestId("banco-api-carteira")).toHaveValue("3");
  await expect(secao).toContainText("Cooperativa e conta: 6789 / 12345-6");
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
  const ctx = await prepararBoletoPorApi(page, api, { contaId, nomeConta: "Sicredi PJ", banco: "748", formaNome: "Boleto Sicredi" });

  // 3) emitir o boleto a partir de uma conta a receber
  await emitirBoletoNaContaAReceber(page, api, ctx, "748", info);

  if (info.project.use.hasTouch) await semRolagemLateral(page);
});
