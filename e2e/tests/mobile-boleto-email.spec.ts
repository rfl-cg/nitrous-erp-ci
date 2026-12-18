import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { destinatarioUnico, emailsPara, textoDoEmail } from "./helpers/mailpit";

// BOL-01: «Enviar boleto» no detalhe da conta a receber e, no computador, em lote pela lista. O e-mail chega ao Mailpit com a linha digitável.
// Roda no computador e nos perfis de celular e tablet (no toque só o envio individual: a seleção em lote mora na lista de cartões).

const run = Date.now().toString(36);

test("envia o boleto por e-mail, pede confirmação para reenviar e mostra o resultado de cada conta", async ({ page, isMobile, viewport }, info) => {
  const destino = destinatarioUnico("boleto");
  const email = emailUnico("boleto-email", info);
  await cadastrarEmpresa(page, `Mercado Boleto Email ${run}`, email, { nome: "Admin Boleto" });
  const api = await apiLogada(page.request, email);

  const conta = await contaBancaria(api);
  const forma = await formaDePagamento(api, "boleto");
  const plano = await planoDeContas(api, "receita");
  // api:ok boleto-config: a conta, a forma e a configuração do boleto do banco não têm helper próprio
  await api.put(`/financeiro/contas-bancarias/${conta}`, { nome: "Banco do Brasil PJ", banco: "Banco do Brasil", agencia: "1234-5", conta: "12345-6" });
  await api.put(`/financeiro/formas-pagamento/${forma}`, { nome: "Boleto Banco do Brasil", tipo: "boleto", conta_bancaria_id: conta, emite_boleto: true });
  await api.put(`/financeiro/formas-pagamento/${forma}/boleto`, { conta_bancaria_id: conta, banco: "001", formato: "cnab240", carteira: "17", variacao: "019", convenio: "1234567", especie: "DM", dias_protesto: 5 });
  const cliente = await api.post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", email: destino, enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "120", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }] });
  const nova = async (descricao: string) =>
    (await api.post("/financeiro/contas-a-receber", { descricao, competencia: "2026-11-01", vencimento: "2027-01-10", valor: "500,00", pessoa_id: cliente.id, plano_conta_id: plano, forma_pagamento_id: forma, conta_bancaria_id: conta })) as { id: string; numero: number };
  const [a, b] = [await nova("Venda A"), await nova("Venda B")];
  await api.post("/financeiro/boletos", { lancamento_ids: [a.id, b.id] });
  const linha = ((await api.get("/financeiro/boletos?per_page=50&de=2020-01-01&ate=2099-12-31")).items as { lancamento_id: string; linha_digitavel: string }[]).find((x) => x.lancamento_id === a.id)!;

  if (!isMobile && (viewport?.width ?? 0) >= 1024) {
    // lote pela lista: seleciona as duas contas e envia
    await page.goto("/financeiro/contas-a-receber");
    await page.getByRole("checkbox", { name: `Selecionar lançamento ${a.numero}` }).check();
    await page.getByRole("checkbox", { name: `Selecionar lançamento ${b.numero}` }).check();
    await page.getByTestId("enviar-boleto-lote").click();
    await page.getByTestId("enviar-boleto-confirmar").click();
    await expect(page.getByTestId("enviar-boleto-resumo")).toContainText("2 enviado(s), 0 já enviado(s), 0 com erro");
    await expect.poll(async () => (await emailsPara(page.request, destino)).length).toBe(2);
  } else {
    // no toque: o envio individual pelo detalhe da conta
    await page.goto(`/financeiro/contas-a-receber/${a.id}`);
    await page.getByRole("button", { name: /Mais ações/ }).first().click();
    await page.getByTestId("enviar-boleto").click();
    await page.getByTestId("enviar-boleto-confirmar").click();
    await expect(page.getByTestId("enviar-boleto-resumo")).toContainText("1 enviado(s)");
    await expect.poll(async () => (await emailsPara(page.request, destino)).length).toBe(1);
  }
  const mensagens = await emailsPara(page.request, destino);
  expect(mensagens[0].Subject).toContain("Boleto bancário");
  const texto = await textoDoEmail(page.request, mensagens.find((m) => m.Subject.includes(String(a.numero)))?.ID ?? mensagens[0].ID);
  expect(texto).toContain("Linha digitável");
  expect(texto).toContain(linha.linha_digitavel);

  // reenvio: a conta volta como «Já enviado» e só sai de novo depois de marcada
  await page.goto(`/financeiro/contas-a-receber/${a.id}`);
  await page.getByRole("button", { name: /Mais ações/ }).first().click();
  await page.getByTestId("enviar-boleto").click();
  await page.getByTestId("enviar-boleto-confirmar").click();
  await expect(page.getByTestId("enviar-boleto-resultado")).toContainText("Já enviado");
  const antes = (await emailsPara(page.request, destino)).length;
  await page.getByRole("checkbox", { name: `Reenviar a conta ${a.numero}` }).check();
  await page.getByTestId("enviar-boleto-reenviar").click();
  await expect(page.getByTestId("enviar-boleto-resumo")).toContainText("1 enviado(s)");
  await expect.poll(async () => (await emailsPara(page.request, destino)).length).toBe(antes + 1);
});
