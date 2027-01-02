import { expect, test } from "@playwright/test";
import { CERT_TESTE as CERT, CHAVE_TESTE as CHAVE, emitirBoletoNaContaAReceber, empresaDeBanco, gerarPixDinamico, prepararBoletoPorApi, prepararContaBancaria } from "./helpers/banco-api";
import { entrar } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";

// F-21: «Conectar pela API» do Itaú (341) e do C6 (336) na conta bancária, boleto com Pix emitido pela API e Pix dinâmico: o mesmo
// fluxo do Inter (mobile-banco-inter.spec.ts), um teste por banco. O banco é o simulado em memória do servidor
// (NITROUS_BANCOS_API_SIMULADO=1): nenhuma chamada real. O certificado de fixtures/ é só de teste. O roteiro comum está em helpers/banco-api.ts.
// Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os cinco).

const BANCOS = [
  { codigo: "341", nome: "Itaú", conta: "Itau PJ", agencia: "0001", numero: "12345-6", carteira: true },
  { codigo: "336", nome: "C6 Bank", conta: "C6 PJ", agencia: "0001", numero: "7654321-0", carteira: false },
];

for (const bk of BANCOS) {
  test(`${bk.nome} pela API: conectar a conta, emitir boleto com Pix e gerar Pix dinâmico`, async ({ page, request }, info) => {
    const api = await empresaDeBanco(request, { prefixo: bk.codigo, empresa: `${bk.nome} E2E`, nome: `Operador ${bk.nome}` }, info);
    const contaId = await prepararContaBancaria(api, { nome: bk.conta, banco: bk.nome, agencia: bk.agencia, conta: bk.numero });
    await entrar(page, api.email, { exato: true, titulo: "Operador" });

    // 1) conectar a conta: o banco vem do nome da conta; nada do que foi enviado volta na tela
    await page.goto("/financeiro/auxiliares");
    await page.getByTestId("linha-conta").filter({ hasText: bk.conta }).getByRole("button", { name: /Editar/ }).click();
    const secao = page.getByTestId("banco-api");
    await expect(secao).toBeVisible();
    await expect(secao.getByTestId("banco-api-banco")).toHaveValue(bk.codigo);
    await expect(secao).toContainText(`Conectar pela API do ${bk.codigo === "341" ? "Itaú" : "C6"}`);
    await secao.getByTestId("banco-api-client-id").fill("e2e-client-WXYZ");
    await secao.getByTestId("banco-api-client-secret").fill("e2e-segredo-que-nao-pode-voltar");
    await secao.getByTestId("banco-api-crt").setInputFiles(CERT);
    await secao.getByTestId("banco-api-key").setInputFiles(CHAVE);
    if (bk.carteira) {
      // o Itaú exige a carteira: sem ela o servidor recusa e a tela mostra o motivo
      await secao.getByTestId("banco-api-salvar").click();
      await expect(secao.getByText(/carteira de cobrança do Itaú/)).toBeVisible();
      await secao.getByTestId("banco-api-carteira").fill("109");
    } else {
      await expect(secao.getByTestId("banco-api-carteira")).toHaveCount(0);
    }
    await secao.getByTestId("banco-api-salvar").click();
    const status = secao.getByTestId("banco-api-status");
    await expect(status).toContainText("…WXYZ");
    await expect(status).toContainText("Integracao Nitrous E2E");
    await expect(secao).not.toContainText("e2e-segredo-que-nao-pode-voltar");
    await expect(secao.getByTestId("banco-api-client-secret")).toHaveValue("");
    await expect(secao.getByTestId("banco-api-banco")).toBeDisabled();
    if (bk.carteira) await expect(secao.getByTestId("banco-api-carteira")).toHaveValue("109");
    await secao.getByTestId("banco-api-testar").click();
    await expect(status).toContainText("Conectada");
    await secao.getByTestId("banco-api-webhook-registrar").click();
    await expect(secao.getByTestId("banco-api-webhook")).toContainText("Registrado no banco");
    if (info.project.use.hasTouch) await semRolagemLateral(page);
    await page.keyboard.press("Escape");

    // 2) a forma de pagamento «Boleto» passa a emitir pela API do banco (o Itaú também tem o arquivo CNAB: o layout «API» é escolhido; o C6 só tem a API)
    const ctx = await prepararBoletoPorApi(page, api, { contaId, nomeConta: bk.conta, banco: bk.codigo, formaNome: `Boleto ${bk.nome}` });

    // 3) emitir o boleto a partir de uma conta a receber
    const emitido = await emitirBoletoNaContaAReceber(page, api, ctx, bk.codigo, info);

    // 4) Pix dinâmico pelo banco, no recebimento (vence hoje: aparece na lista do mês)
    await gerarPixDinamico(page, api, emitido, info);
    if (info.project.use.hasTouch) await semRolagemLateral(page);
  });
}
