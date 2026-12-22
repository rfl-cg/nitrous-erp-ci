import { expect, test } from "@playwright/test";
import { competenciaAtual, hoje } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// PERM-18b e GRUPOS-01. A negação de «.imprimir» vem de /auth/me (permissoes_negadas); o servidor é conferido nos testes Go.
// Roda no computador e nos perfis de toque.
test.use({ serviceWorkers: "block" });

test("impressão negada some da tela e os logs de acesso saem em português", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("imprimir", info);
  await cadastrarEmpresa(page, "Imprimir E2E", email, { nome: "Admin Imprimir" });
  const { get, post } = await apiLogada(page.request, email);
  const plano = await planoDeContas({ get }, "receita");
  const forma = await formaDePagamento({ get }, "boleto");
  const conta = await contaBancaria({ get });
  const id = (await post("/financeiro/contas-a-receber", { descricao: "Venda a prazo", competencia: competenciaAtual(), vencimento: hoje(), valor: "300,00", plano_conta_id: plano, forma_pagamento_id: forma, conta_bancaria_id: conta })).id as string; // data-real: o lançamento aberto precisa ser de hoje; nada aqui depende do calendário
  await post("/acesso/redes", { nome: "Loja Centro", cidrs: ["203.0.113.0/24"] });

  const menu = async () => {
    await page.goto(`/financeiro/contas-a-receber/${id}`);
    await page.getByRole("button", { name: "Mais ações" }).click();
  };
  await menu();
  await expect(page.getByTestId("imprimir-fatura")).toBeVisible();

  await page.route("**/v1/auth/me", async (rota) => {
    const r = await rota.fetch();
    await rota.fulfill({ response: r, json: { ...(await r.json()), permissoes_negadas: ["financeiro.receber.imprimir"] } });
  });
  await menu();
  // o menu abriu (flutuante no mouse, folha no toque): os outros itens estão lá, só a impressão saiu
  await expect(page.locator("button.it:visible").first()).toBeVisible();
  await expect(page.getByTestId("imprimir-fatura")).toHaveCount(0);
  await semRolagemLateral(page, { referencia: "janela" });

  // na lista de marcar do grupo não há «Imprimir» (desmarcar não impediria nada): a tela diz onde negar
  await post("/grupos-acesso", { nome: "Caixa impressão", permissoes: ["financeiro.receber.ver", "financeiro.receber.imprimir"] });
  await page.goto("/configuracoes/grupos");
  const linha = page.getByRole("row").filter({ hasText: "Caixa impressão" }).or(page.locator(".lista-cartoes article").filter({ hasText: "Caixa impressão" }));
  await linha.getByRole("button", { name: "Editar" }).click();
  const modal = page.getByRole("dialog");
  await expect(modal.getByTestId("dica-imprimir")).toBeVisible();
  await expect(modal.locator("label.ck").first()).toBeVisible();
  await expect(modal.locator("label.ck").filter({ hasText: /imprimir/i })).toHaveCount(0);
  await semRolagemLateral(page);

  await page.goto("/relatorios/logs/logs");
  const tabela = page.getByTestId("rel-tabela");
  await expect(tabela).toContainText("Rede conhecida · Rede cadastrada");
  await expect(tabela).not.toContainText("rede_conhecida");
  await semRolagemLateral(page, { referencia: "janela" });
});
