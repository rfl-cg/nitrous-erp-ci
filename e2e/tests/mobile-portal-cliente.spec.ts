import { empresaPorApi } from "./helpers/api-empresa";
import { destinatarioUnico, emailsPara, textoDoEmail } from "./helpers/mailpit";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { contextoDoPerfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { acaoDaFicha } from "./helpers/cadastro";

// CLI-01: portal do cliente. A empresa envia o link pela ficha do cliente (e-mail para o Mailpit, nada real), o cliente abre o
// portal sem login, vê e imprime a 2ª via do boleto; depois a empresa revoga e o link vira 404. Roda no computador e nos perfis de toque.

test("portal do cliente: enviar pela ficha, abrir sem login, 2ª via do boleto e revogar", async ({ page, request }, info) => {
  const run = `${Date.now().toString(36)}${info.project.name}`.replace(/[^a-z0-9]/gi, "");
  const api = await empresaPorApi(page.request, { prefixo: "portal", empresa: `Mercado Portal ${run}`, nome: "Operador Portal", cnpj: "11222333000181", base }, info);

  // preparo por API: conta com banco, forma de boleto configurada, cliente com e-mail e um boleto de R$ 500,00
  const conta = await contaBancaria(api);
  await api.chamar("PUT", `/financeiro/contas-bancarias/${conta}`, { nome: "Banco do Brasil PJ", banco: "Banco do Brasil", agencia: "1234-5", conta: "12345-6" });
  const forma = await formaDePagamento(api, "boleto");
  await api.chamar("PUT", `/financeiro/formas-pagamento/${forma}`, { nome: "Boleto Banco do Brasil", tipo: "boleto", conta_bancaria_id: conta, emite_boleto: true, juros_mora_pct: "1,00", juros_multa_pct: "2,00" });
  await api.chamar("PUT", `/financeiro/formas-pagamento/${forma}/boleto`, {
    conta_bancaria_id: conta, banco: "001", formato: "cnab240", carteira: "17", variacao: "019", convenio: "1234567", especie: "DM", dias_protesto: 5,
    instrucao1: "Não receber após o vencimento", instrucao2: "Cobrar juros e multa de mora",
  });
  const destino = destinatarioUnico("cliente-portal");
  const cliente = await api.chamar("POST", "/clientes", {
    tipo_pessoa: "PJ", nome: "Padaria Estrela", razao_social: "Padaria Estrela LTDA", documento: "04221987000125", ie: "203887769", tipo_contribuinte: 1, email: destino, celular: "75999990001",
    enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "120", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }],
  });
  const plano = await planoDeContas(api, "receita");
  const lancamento = await api.chamar("POST", "/financeiro/contas-a-receber", {
    descricao: "Venda a prazo", competencia: "2026-11-01", vencimento: "2026-12-30", valor: "500,00", pessoa_id: cliente.id, plano_conta_id: plano, forma_pagamento_id: forma, conta_bancaria_id: conta,
  });
  await api.chamar("POST", "/financeiro/boletos", { lancamento_ids: [lancamento.id] });

  // a empresa envia o portal pela ficha do cliente
  await page.goto(`/cadastros/clientes/${cliente.id}`);
  await acaoDaFicha(page, page.getByTestId("portal-enviar"), "Enviar portal ao cliente");
  const dlg = page.getByTestId("portal-dialogo");
  await expect(dlg).toBeVisible();
  await expect(dlg.getByText(destino)).toBeVisible();
  await page.getByTestId("portal-confirmar").click();
  await expect(page.getByTestId("portal-feito")).toContainText("enviado por e-mail");
  await expect(page.getByTestId("portal-links")).toContainText("Ativo");
  await semRolagemLateral(page);

  // o e-mail (Mailpit) traz o link; o cliente abre sem login
  await expect.poll(async () => (await emailsPara(request, destino)).length, { timeout: 15_000 }).toBe(1);
  const texto = await textoDoEmail(request, (await emailsPara(request, destino))[0].ID);
  const link = texto.match(/https?:\/\/[^\s]+\/portal\/[A-Za-z0-9_-]{22}/)?.[0];
  expect(link, texto).toBeTruthy();
  const caminho = new URL(link!).pathname;
  const cliente2 = await contextoDoPerfil(page.context().browser()!, info, { viewportPadrao: page.viewportSize() ?? undefined });
  const pub = await cliente2.newPage();
  await pub.goto(caminho);
  await expect(pub.getByTestId("portal-cliente")).toBeVisible();
  await expect(pub.getByRole("heading", { level: 1 })).toContainText("Padaria Estrela");
  await expect(pub.getByTestId("portal-boleto")).toHaveCount(1);
  await expect(pub.getByTestId("portal-boleto")).toContainText("R$");
  await expect(pub.getByTestId("portal-boleto").locator("code").first()).toHaveText(/^\d{5}\.\d{5} \d{5}\.\d{6} \d{5}\.\d{6} \d \d{14}$/);
  await expect(pub.getByTestId("portal-notas")).toContainText("Nenhuma nota fiscal ainda");
  await semRolagemLateral(pub);
  // 2ª via: abre o boleto para imprimir ou salvar em PDF
  await pub.getByTestId("portal-ver-boleto").click();
  const doc = pub.getByTestId("boleto-documento");
  await expect(doc).toContainText("Banco do Brasil");
  await expect(doc).toContainText("Padaria Estrela");
  await expect(pub.getByTestId("portal-imprimir")).toBeVisible();
  await pub.getByRole("button", { name: "Fechar" }).last().click();

  // a empresa revoga; o mesmo link passa a dar a página 404, igual a um endereço que nunca existiu
  await page.getByRole("button", { name: "Revogar", exact: true }).first().click();
  await expect(page.getByTestId("portal-links")).toContainText("Revogado");
  await pub.reload();
  await expect(pub.getByTestId("portal-404")).toContainText("Página não encontrada");
  await pub.goto("/portal/AAAAAAAAAAAAAAAAAAAAAA");
  await expect(pub.getByTestId("portal-404")).toContainText("Página não encontrada");
  await semRolagemLateral(pub);
  await cliente2.close();
});
