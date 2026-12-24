import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { sqlNoBanco } from "./helpers/banco";
import { apiLogada, entrar, SENHA } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { contextoDoPerfil } from "./helpers/perfil";
import { aplicarTema } from "./helpers/layout";

// Só para a revisão: fotografa a caixa de aprovação dos tetos. Falha de propósito no fim para o relatório subir.
test("fotos da revisão do tetos-57", async ({ page, request, browser }, info) => {
  test.setTimeout(240_000); // roteiro:tempos:ok revisao
  const dono = await empresaPorApi(request, { prefixo: "rev57", empresa: "Fotos Teto E2E", nome: "Dona Aprova" }, info);
  const loja = (await dono.get("/lojas"))[0].id;
  const grupo = await dono.post("/grupos-acesso", { nome: "Compra e pede", permissoes: [
    "financeiro.pagar.ver", "financeiro.baixar", "financeiro.auxiliares.ver", "alcada.solicitar",
    "estoque.compras.ver", "estoque.compras.criar", "estoque.compras.editar", "estoque.auxiliares.ver", "itens.produtos.ver", "cadastros.fornecedores.ver",
  ] });
  const email = "c." + dono.email;
  await dono.post("/funcionarios", { nome: "Carla Compra", email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  await dono.put("/acesso/limites", { sujeito_tipo: "grupo", sujeito_id: grupo.id, limites: [
    { chave: "compras.mensal_valor", papel_regra: "valor", livre_ate: "60", teto: "1000" },
    { chave: "financeiro.pagamentos_dia_valor", papel_regra: "valor", livre_ate: "60", teto: "1000" },
  ] });
  const ativo = sqlNoBanco(`UPDATE acesso_config SET modo = '{"financeiro":"ativo","compras":"ativo"}' WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${dono.email}')`, process.env.E2E_DB_LIMITES);
  test.skip(!ativo, "sem acesso ao banco");
  const fornecedor = await dono.post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor do Teto", razao_social: "Fornecedor do Teto Ltda", documento: "04221987000125" });
  const item = await dono.post("/produtos", { nome: "Item do teto", custo: "10", lojas: [{ loja_id: loja, atual: "0" }] });
  const situacoes = await dono.get("/situacoes-compra");
  const compradora = await apiLogada(request, email);
  const nova = (q: string, s = 0) => compradora.post("/compras-produtos", { fornecedor_id: fornecedor.id, data_emissao: "2026-11-12", situacao_id: situacoes[s].id,
    itens: [{ item_id: item.id, quantidade: q, custo_unit: "10,00" }] });
  const compra = await nova("8");
  const enorme = await nova("200");
  await dono.post("/financeiro/contas-a-pagar", { descricao: "Conta do teto", competencia: "2026-11-01", vencimento: "2026-12-10", valor: "80,00",
    plano_conta_id: await planoDeContas(dono, "despesa"), forma_pagamento_id: await formaDePagamento(dono, "dinheiro"), conta_bancaria_id: await contaBancaria(dono) });

  const desktop = !info.project.use.hasTouch;
  if (desktop) await page.setViewportSize({ width: 1366, height: 768 });
  const foto = async (p: Page, nome: string) => {
    for (const tema of ["light", "dark"] as const) {
      await aplicarTema(p, tema);
      await p.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => r(null)))));
      await info.attach(`${nome}-${info.project.name}-${tema}.png`, { body: await p.screenshot(), contentType: "image/png" });
    }
    await aplicarTema(p, "light");
  };
  const caixa = async (p: Page) => { await expect(p.getByTestId("aprovacao-caixa")).toBeVisible(); await p.getByTestId("aprovacao-caixa").scrollIntoViewIfNeeded(); };

  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/estoque/compras-produtos?compra=" + compra.id);
  await caixa(page);
  await foto(page, "1-precisa");
  await page.getByTestId("solicitar-aprovacao").click();
  await expect(page.getByTestId("aprovacao-badge")).toContainText("Aguardando aprovação");
  await foto(page, "2-pendente");
  await page.goto("/estoque/compras-produtos?compra=" + enorme.id);
  await expect(page.getByText("Item do teto").first()).toBeVisible();
  await expect(page.getByTestId("aprovacao-caixa").or(page.getByRole("button", { name: /Fechar/ }).first())).toBeVisible();
  await foto(page, "3-acima-do-teto");

  const ctxDono = await contextoDoPerfil(browser, info);
  const tela = await ctxDono.newPage();
  if (desktop) await tela.setViewportSize({ width: 1366, height: 768 });
  await entrar(tela, dono.email, { exato: true, titulo: "Dona" });
  await tela.goto("/configuracoes/aprovacoes-mcp");
  await expect(tela.getByTestId("am-linha-alcada")).toBeVisible();
  await foto(tela, "4-fila-aprovador");
  await tela.getByTestId("am-linha-alcada").getByRole("link").first().click();
  await caixa(tela);
  await foto(tela, "5-caixa-aprovador");
  await ctxDono.close();
  expect("fotos").toBe("relatorio");
});
