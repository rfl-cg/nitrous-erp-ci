import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { destinatarioUnico, emailsPara, textoDoEmail } from "./helpers/mailpit";
import { itemAcaoFin } from "./helpers/financeiro-celular";

// BOL-01: «Enviar boleto» no detalhe da conta a receber e, no computador, em lote pela lista. O e-mail chega ao Mailpit com a linha digitável.
// Roda no computador e nos perfis de celular e tablet (no toque só o envio individual: a seleção em lote mora na lista de cartões).

const run = Date.now().toString(36);

test("envia o boleto por e-mail, pede confirmação para reenviar e mostra o resultado de cada conta", async ({ page, isMobile, viewport }, info) => {
  const destino = destinatarioUnico("boleto");
  const email = emailUnico("boleto-email", info);
  await cadastrarEmpresa(page, `Mercado Boleto Email ${run}`, email, { nome: "Admin Boleto" });
  const api = await apiLogada(page.request, email);

  // o boleto exige o CNPJ da loja (beneficiário): a empresa nasce sem ele
  const lojaId = (await api.get("/lojas"))[0].id as string;
  await api.put(`/lojas/${lojaId}/empresa`, { ...(await api.get(`/lojas/${lojaId}/empresa`)), cnpj: "11222333000181" });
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
  const gerou = await api.post("/financeiro/boletos", { lancamento_ids: [a.id, b.id] });
  expect(gerou.erros, "o boleto não foi gerado: " + JSON.stringify(gerou.erros)).toEqual([]); // recusa vem por conta, com 201
  const linha = ((await api.get("/financeiro/boletos?per_page=50&de=2020-01-01&ate=2099-12-31")).items as { lancamento_id: string; linha_digitavel: string }[]).find((x) => x.lancamento_id === a.id)!;

  if (!isMobile && (viewport?.width ?? 0) >= 1024) {
    // lote pela lista: seleciona as duas contas e envia
    await page.goto("/financeiro/contas-a-receber");
    // a lista abre no mês de hoje e as contas vencem em 2027: abre todo o período
    await page.getByTestId("periodo").click();
    await page.getByRole("button", { name: "Todo o período" }).click();
    await page.getByRole("checkbox", { name: `Selecionar lançamento ${a.numero}` }).check();
    await page.getByRole("checkbox", { name: `Selecionar lançamento ${b.numero}` }).check();
    await page.getByTestId("enviar-boleto-lote").click();
    await page.getByTestId("enviar-boleto-confirmar").click();
    await expect(page.getByTestId("enviar-boleto-resumo")).toContainText("2 enviado(s), 0 já enviado(s), 0 com erro").catch(async (e) => {
      throw new Error(String(e.message).split("\n")[0] + " :: " + (await page.getByTestId("enviar-boleto-resultado").innerText()));
    });
    await expect.poll(async () => (await emailsPara(page.request, destino)).length).toBe(2);
  } else {
    // no toque: o envio individual pelo detalhe da conta
    await page.goto(`/financeiro/contas-a-receber/${a.id}`);
    await page.getByRole("button", { name: /Mais ações/ }).first().click();
    await itemAcaoFin(page, info, "enviar-boleto", "Enviar boleto").click();
    await page.getByTestId("enviar-boleto-confirmar").click();
    await expect(page.getByTestId("enviar-boleto-resumo")).toContainText("1 enviado(s)");
    await expect.poll(async () => (await emailsPara(page.request, destino)).length).toBe(1);
  }
  const mensagens = await emailsPara(page.request, destino);
  expect(mensagens[0].Subject).toContain("Boleto bancário");
  // o assunto leva o número do boleto (não o da conta): confere o corpo de todos os e-mails, e a linha digitável da conta A está em um deles
  const textos = await Promise.all(mensagens.map((m) => textoDoEmail(page.request, m.ID)));
  for (const t of textos) expect(t).toContain("Linha digitável");
  expect(textos.some((t) => t.includes(linha.linha_digitavel)), "a linha digitável da conta A não veio em nenhum e-mail").toBeTruthy();

  // reenvio: a conta volta como «Já enviado» e só sai de novo depois de marcada
  await page.goto(`/financeiro/contas-a-receber/${a.id}`);
  await page.getByRole("button", { name: /Mais ações/ }).first().click();
  await itemAcaoFin(page, info, "enviar-boleto", "Enviar boleto").click();
  await page.getByTestId("enviar-boleto-confirmar").click();
  await expect(page.getByTestId("enviar-boleto-resultado")).toContainText("Já enviado");
  const antes = (await emailsPara(page.request, destino)).length;
  await page.getByRole("checkbox", { name: `Reenviar a conta ${a.numero}` }).check();
  await page.getByTestId("enviar-boleto-reenviar").click();
  await expect(page.getByTestId("enviar-boleto-resumo")).toContainText("1 enviado(s)");
  await expect.poll(async () => (await emailsPara(page.request, destino)).length).toBe(antes + 1);
});
