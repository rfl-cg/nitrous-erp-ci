import { expect, test } from "@playwright/test";
import { CERT_TESTE as CERT, CHAVE_TESTE as CHAVE, emitirBoletoNaContaAReceber, empresaDeBanco, gerarPixDinamico, prepararBoletoPorApi, prepararContaBancaria } from "./helpers/banco-api";
import { entrar } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";

// F-20: «Conectar pela API do Inter» na conta bancária, boleto com Pix emitido pela API e Pix dinâmico. O banco é o simulado em memória
// do servidor (NITROUS_BANCOS_API_SIMULADO=1): nenhuma chamada real. O certificado de fixtures/ é só de teste. O roteiro comum (empresa por token,
// conta bancária, forma «Boleto», boleto na conta a receber e Pix dinâmico) está em helpers/banco-api.ts; aqui fica só a conexão do Inter.
// Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os cinco).

test("Inter pela API: conectar a conta, emitir boleto com Pix e gerar Pix dinâmico", async ({ page, request }, info) => {
  const api = await empresaDeBanco(request, { prefixo: "inter", empresa: "Inter E2E", nome: "Operador Inter" }, info);
  const contaId = await prepararContaBancaria(api, { nome: "Inter PJ", banco: "Banco Inter", agencia: "0001", conta: "1234567-8" });
  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // 1) conectar a conta: nada do que foi enviado volta na tela
  await page.goto("/financeiro/auxiliares");
  await page.getByTestId("linha-conta").filter({ hasText: "Inter PJ" }).getByRole("button", { name: /Editar/ }).click();
  const secao = page.getByTestId("banco-api");
  await expect(secao).toBeVisible();
  await secao.getByTestId("banco-api-client-id").fill("e2e-client-WXYZ");
  await secao.getByTestId("banco-api-client-secret").fill("e2e-segredo-que-nao-pode-voltar");
  await secao.getByTestId("banco-api-crt").setInputFiles(CERT);
  await secao.getByTestId("banco-api-key").setInputFiles(CHAVE);
  await secao.getByTestId("banco-api-salvar").click();
  const status = secao.getByTestId("banco-api-status");
  await expect(status).toContainText("…WXYZ");
  await expect(status).toContainText("Integracao Nitrous E2E");
  await expect(secao).not.toContainText("e2e-segredo-que-nao-pode-voltar");
  await expect(secao.getByTestId("banco-api-client-secret")).toHaveValue("");
  await secao.getByTestId("banco-api-testar").click();
  await expect(status).toContainText("Conectada");
  await secao.getByTestId("banco-api-webhook-registrar").click();
  await expect(secao.getByTestId("banco-api-webhook")).toContainText("Registrado no banco");
  if (info.project.use.hasTouch) await semRolagemLateral(page);
  await page.keyboard.press("Escape");

  // 2) a forma de pagamento «Boleto» passa a emitir pela API
  const ctx = await prepararBoletoPorApi(page, api, { contaId, nomeConta: "Inter PJ", banco: "077", formaNome: "Boleto Inter", soApi: true });

  // 3) emitir o boleto a partir de uma conta a receber
  const emitido = await emitirBoletoNaContaAReceber(page, api, ctx, "inter", info);

  // 4) Pix dinâmico pelo banco, no recebimento (vence hoje: aparece na lista do mês)
  await gerarPixDinamico(page, api, emitido, info);
  if (info.project.use.hasTouch) await semRolagemLateral(page);
});
