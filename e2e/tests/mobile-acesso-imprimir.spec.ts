import { expect, test } from "@playwright/test";
import { competenciaAtual, hoje } from "./datas";
import { CNPJ_DESTINATARIO, destinatarioFiscal } from "./helpers/destinatario";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { semRolagemLateral } from "./helpers/layout";
import { configFiscal, enderecoFiscal } from "./helpers/nfse";
import { TEMPO } from "./helpers/tempos";
import { abrirEnvio } from "./helpers/pedido-celular";
import { itemAcaoFin } from "./helpers/financeiro-celular";
import { perfil } from "./helpers/perfil";
import { compartilharNota } from "./helpers/nota-celular";

// PERM-18b e GRUPOS-01. A negação de «.imprimir» vem de /auth/me (permissoes_negadas); o servidor é conferido nos testes Go.
// Roda no computador e nos perfis de toque.
test.use({ serviceWorkers: "block" });

test("impressão negada some da tela e os logs de acesso saem em português", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("imprimir", info);
  await cadastrarEmpresa(page, "Imprimir E2E", email, { nome: "Admin Imprimir" });
  const { get, post, put } = await apiLogada(page.request, email);
  const plano = await planoDeContas({ get }, "receita");
  const forma = await formaDePagamento({ get }, "boleto");
  const conta = await contaBancaria({ get });
  const id = (await post("/financeiro/contas-a-receber", { descricao: "Venda a prazo", competencia: competenciaAtual(), vencimento: hoje(), valor: "300,00", plano_conta_id: plano, forma_pagamento_id: forma, conta_bancaria_id: conta })).id as string; // data-real: o lançamento aberto precisa ser de hoje; nada aqui depende do calendário
  // uma venda, um rascunho de NF-e e um boleto, para conferir um botão de impressão de cada
  const lojaId = (await get("/lojas"))[0].id as string;
  await put(`/lojas/${lojaId}/empresa`, { ...(await get(`/lojas/${lojaId}/empresa`)), cnpj: "11222333000181" });
  // api:ok boleto-config: a conta, a forma e a configuração do boleto do banco não têm helper próprio
  await put(`/financeiro/contas-bancarias/${conta}`, { nome: "Banco do Brasil PJ", banco: "Banco do Brasil", agencia: "1234-5", conta: "12345-6" });
  await put(`/financeiro/formas-pagamento/${forma}`, { nome: "Boleto Banco do Brasil", tipo: "boleto", conta_bancaria_id: conta, emite_boleto: true });
  await put(`/financeiro/formas-pagamento/${forma}/boleto`, { conta_bancaria_id: conta, banco: "001", formato: "cnab240", carteira: "17", variacao: "019", convenio: "1234567", especie: "DM", dias_protesto: 5 });
  const cliente = await post("/clientes", { tipo_pessoa: "PJ", nome: "Mercado Serra", razao_social: "Comercial Serra Ltda", documento: "11444777000161", enderecos: [{ cep: "44001-000", logradouro: "Rua das Flores", numero: "120", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" }] });
  const cobrar = await post("/financeiro/contas-a-receber", { descricao: "Cobrança", competencia: competenciaAtual(), vencimento: hoje(), valor: "500,00", pessoa_id: cliente.id, plano_conta_id: plano, forma_pagamento_id: forma, conta_bancaria_id: conta }); // data-real: a lista de boletos abre no período atual
  const gerou = await post("/financeiro/boletos", { lancamento_ids: [cobrar.id] });
  expect(gerou.erros, "o boleto não foi gerado: " + JSON.stringify(gerou.erros)).toEqual([]);
  const precos = (await get("/tabelas-preco"))[0].id as string;
  const unidade = (await get("/unidades")).find((u: { sigla: string }) => u.sigla === "UN").id as string;
  const produto = await post("/produtos", { nome: "Arroz", ncm: "10063021", origem: 0, unidade_id: unidade, custo: "10,00", precos: [{ tabela_id: precos, valor: "20,00" }], lojas: [{ loja_id: lojaId, atual: "10" }] });
  const venda = await post("/vendas", { cliente_id: cliente.id, data: "2026-11-08", itens: [{ item_id: produto.id, quantidade: "1" }] });
  await put("/fiscal/config", configFiscal("Mercado Imprimir Ltda", "Mercado Imprimir"));
  const natureza = (await get("/fiscal/naturezas?per_page=100")).items.find((n: { nome: string }) => n.nome === "Venda de mercadoria").id as string;
  const nota = await post("/fiscal/nfe", { natureza_id: natureza, destinatario: destinatarioFiscal("Cliente Exemplo", CNPJ_DESTINATARIO, enderecoFiscal), itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "20,00" }] });

  await post("/acesso/redes", { nome: "Loja Centro", cidrs: ["203.0.113.0/24"] });

  const menu = async () => {
    await page.goto(`/financeiro/contas-a-receber/${id}`);
    await page.getByRole("button", { name: "Mais ações" }).click();
  };
  await menu();
  await expect(itemAcaoFin(page, info, "imprimir-fatura", "Imprimir fatura")).toBeVisible();

  const { celular } = perfil(info);
  const item = (texto: string) => page.locator("button.it:visible, .cel-acoes button:visible").filter({ hasText: texto });
  const botoes = async (quer: 0 | 1) => {
    await page.goto(`/vendas/${venda.id}`);
    await abrirEnvio(page, info);
    await expect(item("Copiar link")).toBeVisible();
    await expect(item("Imprimir (A4)")).toHaveCount(quer);
    await page.goto(`/fiscal/nfe/${nota.id}`);
    await compartilharNota(page);
    await expect(item("Copiar link do DANFE")).toBeVisible();
    await expect(page.getByTestId("imprimir-danfe")).toHaveCount(quer);
    await page.goto("/financeiro/boletos");
    if (celular) {
      const linhaBol = page.getByTestId("linha-boleto").filter({ hasText: "Mercado Serra" }).first();
      await expect(linhaBol).toBeVisible();
      await linhaBol.click();
      await expect(page.getByTestId("folha-boleto-detalhe")).toBeVisible();
      await expect(page.getByTestId("imprimir")).toHaveCount(quer);
      if (quer === 0) await expect(page.getByTestId("boleto-sem-impressao")).toBeVisible();
      await semRolagemLateral(page, { referencia: "janela" });
      await page.keyboard.press("Escape");
    } else {
      await expect(page.getByRole("row").filter({ hasText: "Mercado Serra" }).or(page.locator(".lista-cartoes article").filter({ hasText: "Mercado Serra" })).first()).toBeVisible();
      await expect(page.getByTestId("imprimir-boleto")).toHaveCount(quer);
    }
  };
  await botoes(1);

  await page.route("**/v1/auth/me", async (rota) => {
    const r = await rota.fetch();
    await rota.fulfill({ response: r, json: { ...(await r.json()), permissoes_negadas: ["financeiro.boletos.imprimir", "financeiro.receber.imprimir", "fiscal.notas.imprimir", "vendas.vendas.imprimir"] } });
  });
  await menu();
  // o menu abriu (flutuante no mouse, folha no toque): os outros itens estão lá, só a impressão saiu
  await expect(page.locator("button.it:visible, .cel-acoes button:visible").first()).toBeVisible();
  await expect(itemAcaoFin(page, info, "imprimir-fatura", "Imprimir fatura")).toHaveCount(0);
  await semRolagemLateral(page, { referencia: "janela" });
  await botoes(0);
  // MP-04c/PRINT-01: «Ver» o boleto mostra a situação e o histórico, sem o documento (no celular já foi conferido na folha acima)
  if (!celular) {
    await page.getByRole("button", { name: /^Mais ações do boleto/ }).first().click();
    await page.locator("button.it:visible").filter({ hasText: /^Ver$/ }).click();
    await expect(page.getByTestId("boleto-sem-impressao")).toBeVisible();
    await semRolagemLateral(page, { referencia: "janela" });
    await page.keyboard.press("Escape");
  }

  // na lista de marcar do grupo não há «Imprimir» (desmarcar não impediria nada): a tela diz onde negar
  await post("/grupos-acesso", { nome: "Caixa impressão", permissoes: ["financeiro.receber.ver", "financeiro.receber.imprimir"] });
  await page.goto("/configuracoes/grupos");
  const linha = page.getByRole("row").filter({ hasText: "Caixa impressão" }).or(page.locator(".lista-cartoes article").filter({ hasText: "Caixa impressão" }));
  await linha.getByRole("button", { name: "Editar" }).click();
  const modal = page.getByRole("dialog");
  await expect(modal.getByTestId("dica-imprimir")).toBeVisible();
  // CEL-17A: no celular as caixas ficam por área, uma aberta por vez
  if (page.viewportSize()!.width < 768) await modal.locator(".cfg-cel-area > summary").first().click();
  await expect(modal.locator("label.ck").first()).toBeVisible();
  await expect(modal.locator("label.ck").filter({ hasText: /imprimir/i })).toHaveCount(0);
  await semRolagemLateral(page);

  await page.goto("/relatorios/logs/logs");
  const tabela = page.getByTestId("rel-tabela");
  await expect(tabela).toContainText("Rede conhecida · Rede cadastrada");
  await expect(tabela).not.toContainText("rede_conhecida");
  await semRolagemLateral(page, { referencia: "janela" });
});
