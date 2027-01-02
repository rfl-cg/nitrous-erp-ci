import { provarPergunta } from "./helpers/acesso";
import { expect, test } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { sqlNoBanco } from "./helpers/banco";
import { apiLogada, entrar, SENHA } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { botaoDeAprovar, gerarVenda } from "./helpers/pedido-celular";
import { escolherOpcaoToque } from "./helpers/campos";
import { verificarTelaResponsiva } from "./helpers/layout";

test("vendedor envia orçamento acima do limite e converte depois da aprovação", async ({ page, request }, info) => {
  const dono = await empresaPorApi(request, { prefixo: "limites", empresa: "Limites E2E", nome: "Dona Limites" }, info);
  const loja = (await dono.get("/lojas"))[0].id;
  const grupo = await dono.post("/grupos-acesso", { nome: "Venda com limite", permissoes: [
    "vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.orcamentos.editar", "vendas.vendas.criar", "vendas.vendas.ver", "itens.produtos.ver",
  ] });
  const email = "v." + dono.email;
  await dono.post("/funcionarios", { nome: "Vera Limites", email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  const cliente = await dono.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Limites" });
  const item = await dono.post("/produtos", { nome: "Arroz", custo: "10", lojas: [{ loja_id: loja, atual: "8" }] });
  await dono.put("/acesso/limites", { sujeito_tipo: "grupo", sujeito_id: grupo.id, limites: [
    { chave: "vendas.desconto_mensal_valor", papel_regra: "valor", livre_ate: "100", teto: "200" },
    { chave: "vendas.desconto_item_pct", papel_regra: "valor", livre_ate: "5", teto: "20" },
  ] });
  const ativo = sqlNoBanco(`UPDATE acesso_config SET modo = '{"vendas":"ativo"}' WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${dono.email}')`, process.env.E2E_DB_LIMITES);
  const vendedor = await apiLogada(request, email);
  const pedido = await vendedor.post("/orcamentos", { cliente_id: cliente.id, data: "2026-11-08", condicao: "avista",
    itens: [{ item_id: item.id, quantidade: "2", desconto: "10", desconto_tipo: "percentual" }] });
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/orcamentos/" + pedido.id);
  const converter = () => gerarVenda(page, info);
  if (ativo) {
    expect(pedido.aviso_aprovacao).toContain("exigirá aprovação");
    await converter();
    await expect(page.getByTestId("texto-codigo-gerente")).toContainText("Item 1");
    const ap = await vendedor.post("/aprovacoes", { tipo: "venda", alvo_id: pedido.id, motivo: "Desconto comercial" });
    await dono.post(`/aprovacoes/${ap.id}/aprovar`, {});
    await page.reload();
  } else {
    expect(pedido.aviso_aprovacao).toBeFalsy();
  }
  const saldo = async () => (await vendedor.get("/campo/regras")).limites.find((l: { chave: string }) => l.chave === "vendas.desconto_mensal_valor").texto;
  const antes = ativo ? await saldo() : "";
  await converter();
  await expect(page).toHaveURL("/vendas/" + pedido.id);
  if (ativo) {
    expect(antes).toContain("Saldo em");
    expect(await saldo()).not.toBe(antes);
    const cancelada = (await dono.get("/situacoes-pedido")).find((s: { etapa: string; nome: string }) => s.etapa === "venda" && s.nome === "Cancelada");
    await dono.put(`/vendas/${pedido.id}/situacao`, { situacao_id: cancelada.id });
    expect(await saldo()).toBe(antes);
    sqlNoBanco(`DO $$ BEGIN IF (SELECT count(*) FROM audit_log WHERE entidade_id='${pedido.id}' AND acao='limite_consumo') <> 2 THEN RAISE EXCEPTION 'Faltou consumo ou estorno'; END IF; END $$`, process.env.E2E_DB_LIMITES);
  }
});

// PERM-32: conferência visual de Limites, Alçada (fluxo + substitutos/delegações), Aprovações de agentes e AprovacaoCaixa nos 7 tamanhos e 2 temas.
test("PERM-32: conferência visual de Limites, Alçada, Aprovações de agentes e caixa de aprovação", async ({ page, request }, info) => {
  const dono = await empresaPorApi(request, { prefixo: "perm32-lim", empresa: "PERM32 Limites", nome: "Dona Limites" }, info);
  const loja = (await dono.get("/lojas"))[0].id;
  const grupo = await dono.post("/grupos-acesso", {
    nome: "Vendedor aprovação",
    permissoes: ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.orcamentos.editar", "vendas.vendas.criar", "vendas.vendas.ver", "itens.produtos.ver", "alcada.ver", "alcada.solicitar"],
  });
  const emailVend = "v." + dono.email;
  await dono.post("/funcionarios", { nome: "Vendedora Aprov", email: emailVend, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  const pessoa = ((await dono.get("/acesso/pessoas")) as { id: string; email: string }[]).find((p) => p.email === emailVend)!;
  const cliente = await dono.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Aprov Visual" });
  const item = await dono.post("/produtos", { nome: "Produto Aprov", custo: "10", lojas: [{ loja_id: loja, atual: "5" }] });
  await dono.put("/config/alcada", { versao: "0001-01-01T00:00:00Z", tipo: "venda", limite: "100", ativo: true });
  const vendedor = await apiLogada(request, emailVend);
  const pedido = await vendedor.post("/orcamentos", { cliente_id: cliente.id, data: "2026-11-08", condicao: "avista", itens: [{ item_id: item.id, quantidade: "1", valor_unit: "500,00" }] });
  await vendedor.post("/aprovacoes", { tipo: "venda", alvo_id: pedido.id, motivo: "Conferência visual PERM-32" });

  await entrar(page, dono.email, { exato: true, titulo: "Dona" });

  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "Limites" }).click();
  await expect(page.getByTestId("lim-editor")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-limites-empresa");

  await page.getByTestId("lim-tipo-usuario").click();
  await page.getByTestId("lim-sujeito").selectOption(pessoa.id);
  await expect(page.getByTestId("lim-efetivo")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-limites-pessoa");

  await page.goto("/configuracoes/alcada");
  await expect(page.getByTestId("alcada-regra")).toBeVisible();
  await page.getByTestId("alcada-fluxo-abrir").click();
  await expect(page.getByTestId("alcada-fluxo-editor")).toBeVisible();
  await expect(page.getByTestId("alcada-substitutos")).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-alcada-fluxo-substitutos");

  await page.goto("/configuracoes/aprovacoes-mcp");
  await expect(page.getByRole("heading", { name: /Aprovações/ }).first()).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-aprovacoes-mcp");

  await page.goto(`/orcamentos/${pedido.id}`);
  await expect(page.getByTestId("aprovacao-caixa")).toBeVisible();
  await expect(botaoDeAprovar(page, info)).toBeVisible();
  await verificarTelaResponsiva(page, info, "acesso-aprovacao-caixa");
  if (perfil(info).celular) {
    await botaoDeAprovar(page, info).click();
    await expect(page.getByTestId("rodape-tarefa").getByRole("button", { name: "Aprovar", exact: true })).toBeVisible();
  }
});

// limites-56: o administrador define os tetos de pagamento e de compra e o gasto de IA (em dólares); quem passa do livre é barrado na
// baixa e no recebimento até o gerente digitar o código.
test("tetos de pagamento e de compra pedem o código do gerente; o gasto de IA se define em dólares", async ({ page, request }, info) => {
  const dono = await empresaPorApi(request, { prefixo: "tetos56", empresa: "Tetos E2E", nome: "Dona Tetos" }, info);
  const loja = (await dono.get("/lojas"))[0].id;
  await dono.post("/funcionarios", { nome: "Gerente Teto", email: "g." + dono.email, lojas: [loja], codigo_gerente: "7070", acesso: { permitir: false } });
  const grupo = await dono.post("/grupos-acesso", { nome: "Paga e compra", permissoes: [
    "financeiro.pagar.ver", "financeiro.pagar.criar", "financeiro.baixar", "financeiro.auxiliares.ver",
    "estoque.compras.ver", "estoque.compras.criar", "estoque.compras.editar", "estoque.auxiliares.ver", "itens.produtos.ver", "cadastros.fornecedores.ver",
  ] });
  const email = "p." + dono.email;
  await dono.post("/funcionarios", { nome: "Paula Tetos", email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  const pessoa = ((await dono.get("/acesso/pessoas")) as { id: string; email: string }[]).find((p) => p.email === email)!;

  await entrar(page, dono.email, { exato: true, titulo: "Dona" });
  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "Limites" }).click();
  await page.getByTestId("lim-tipo-usuario").click();
  await page.getByTestId("lim-sujeito").selectOption(pessoa.id);
  for (const chave of ["financeiro.pagamentos_dia_valor", "compras.mensal_valor"]) {
    await page.getByTestId(`lim-livre-${chave}-valor`).fill("60");
    await page.getByTestId(`lim-teto-${chave}-valor`).fill("100");
  }
  await page.getByTestId("lim-livre-ia.gasto_dia-valor").fill("1,50");
  await expect(page.getByTestId("lim-teto-ia.gasto_dia-valor")).toHaveCount(0);
  await verificarTelaResponsiva(page, info, "acesso-limites-tetos");
  await provarPergunta(page, () => page.getByTestId("lim-salvar").click(), "Alterar limites", () => dono.get(`/acesso/limites?sujeito_tipo=usuario&sujeito_id=${pessoa.id}`));
  await expect(page.getByText("Limites salvos.")).toBeVisible();
  const salvos = (await dono.get(`/acesso/limites?sujeito_tipo=usuario&sujeito_id=${pessoa.id}`)).limites as { chave: string; livre_ate: string }[];
  expect(Number(salvos.find((l) => l.chave === "ia.gasto_dia")!.livre_ate)).toBe(1_500_000);
  await page.reload();
  await page.getByRole("tab", { name: "Limites" }).click();
  await page.getByTestId("lim-tipo-usuario").click();
  await page.getByTestId("lim-sujeito").selectOption(pessoa.id);
  await expect(page.getByTestId("lim-livre-ia.gasto_dia-valor")).toHaveValue("1,5");
  await expect(page.getByTestId("lim-efetivo-ia.gasto_dia-teto")).toContainText("US$ 1,50");

  const ativo = sqlNoBanco(`UPDATE acesso_config SET modo = '{"financeiro":"ativo","compras":"ativo"}' WHERE tenant_id = (SELECT tenant_id FROM users WHERE email = '${dono.email}')`, process.env.E2E_DB_LIMITES);
  const forma = await formaDePagamento(dono, "dinheiro");
  const conta = await contaBancaria(dono);
  const plano = await planoDeContas(dono, "despesa");
  const lanc = await dono.post("/financeiro/contas-a-pagar", { descricao: "Fornecedor do teto", competencia: "2026-11-01", vencimento: "2026-12-10", valor: "80,00", plano_conta_id: plano, forma_pagamento_id: forma, conta_bancaria_id: conta });
  const fornecedor = await dono.post("/fornecedores", { tipo_pessoa: "PJ", nome: "Distribuidora Teto", razao_social: "Distribuidora Teto Ltda", documento: "04221987000125" });
  const item = await dono.post("/produtos", { nome: "Produto do teto", custo: "10", lojas: [{ loja_id: loja, atual: "0" }] });
  const situacoes = await dono.get("/situacoes-compra");

  await entrar(page, email, { exato: true, aguardarSaida: true });
  const liberar = async (oque: string) => {
    if (!ativo) return;
    await expect(page.getByTestId("texto-codigo-gerente")).toContainText(oque);
    await page.getByTestId("codigo-gerente").fill("7070");
    await page.getByTestId("confirmar-codigo-gerente").click();
  };
  await page.goto("/financeiro/contas-a-pagar/" + lanc.id);
  await page.getByTestId("baixar").click();
  await page.getByTestId("confirmar-baixa").click();
  await liberar("Pagamentos no dia");
  await expect(page.getByTestId("saldo")).toHaveText("R$ 0,00");

  const vendedora = await apiLogada(request, email);
  const compra = await vendedora.post("/compras-produtos", { fornecedor_id: fornecedor.id, data_emissao: "2026-11-12", situacao_id: situacoes[0].id, itens: [{ item_id: item.id, quantidade: "8", custo_unit: "10,00" }] });
  // pelo endereço da compra: a lista abre no mês corrente e a emissão é uma data fixa
  await page.goto("/estoque/compras-produtos?compra=" + compra.id);
  await page.getByTestId("receber-compra").click();
  await page.getByLabel("Quantidade recebida de Produto do teto").fill("8");
  if (perfil(info).celular) {
    await page.getByTestId("conferir-itens").click();
    await expect(page.getByTestId("confirmar-recebimento")).not.toHaveAttribute("aria-disabled", "true");
  }
  await page.getByTestId("confirmar-recebimento").click();
  await liberar("Teto mensal de compras");
  await expect(page.getByTestId("recebimento-feito")).toBeVisible();

  // o adiantamento ao fornecedor também é pagamento do dia e tem onde digitar o código (80 já pagos, livre 60)
  await page.goto("/financeiro/adiantamentos");
  await escolherOpcaoToque(page, !!info.project.use.hasTouch, "Buscar fornecedor", "Distribuidora", "Distribuidora Teto");
  await page.getByTestId("adiantamento-valor").fill("10,00");
  await page.getByTestId("adiantamento-salvar").click();
  await liberar("Pagamentos no dia");
  await expect(page.getByTestId("linha-adiantamento").filter({ hasText: "Distribuidora Teto" })).toContainText("Com saldo");
});

// tetos-57: os tetos de compras no mês e de pagamentos no dia também se liberam por aprovação remota, na mesma caixa e na mesma fila.
test("tetos de compra e de pagamento se liberam por aprovação, sem o código do gerente", async ({ page, request, browser }, info) => {
  const dono = await empresaPorApi(request, { prefixo: "tetos57", empresa: "Tetos Aprovação E2E", nome: "Dona Aprova" }, info);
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
  test.skip(!ativo, "sem acesso ao banco não há como ligar o motor");
  const conta = await dono.post("/financeiro/contas-a-pagar", { descricao: "Conta do teto", competencia: "2026-11-01", vencimento: "2026-12-10", valor: "80,00",
    plano_conta_id: await planoDeContas(dono, "despesa"), forma_pagamento_id: await formaDePagamento(dono, "dinheiro"), conta_bancaria_id: await contaBancaria(dono) });
  const fornecedor = await dono.post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor do Teto", razao_social: "Fornecedor do Teto Ltda", documento: "04221987000125" });
  const item = await dono.post("/produtos", { nome: "Item do teto", custo: "10", lojas: [{ loja_id: loja, atual: "0" }] });
  const situacoes = await dono.get("/situacoes-compra");
  const compradora = await apiLogada(request, email);
  const compra = await compradora.post("/compras-produtos", { fornecedor_id: fornecedor.id, data_emissao: "2026-11-12", situacao_id: situacoes[0].id,
    itens: [{ item_id: item.id, quantidade: "8", custo_unit: "10,00" }] });

  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/estoque/compras-produtos?compra=" + compra.id);
  await expect(page.getByTestId("aprovacao-caixa")).toContainText("excede o seu teto mensal de compras");
  await page.getByTestId("solicitar-aprovacao").click();
  await expect(page.getByTestId("aprovacao-badge")).toContainText("Aguardando aprovação");
  await expect(page.getByTestId("aprovacao-caixa")).toContainText("Aprovar libera: Teto mensal de compras");
  await expect(page.getByTestId("aprovacao-teto-resumo")).toContainText("já usado R$ 0,00 · livre R$ 60,00 · máximo R$ 1.000,00 · com esta fica R$ 80,00");
  // só a caixa, que é o que mudou nesta tela
  await verificarTelaResponsiva(page, info, "acesso-tetos-caixa-compra", { escopo: '[data-testid="aprovacao-caixa"]' });

  const ctxDono = await contextoDoPerfil(browser, info);
  try {
    const tela = await ctxDono.newPage();
    await entrar(tela, dono.email, { exato: true, titulo: "Dona" });
    await tela.goto("/configuracoes/aprovacoes-mcp");
    const linha = tela.getByTestId("am-linha-alcada");
    await expect(linha).toContainText("Libera: Teto mensal de compras");
    // no tablet a tabela repete as colunas recolhidas dentro da primeira célula: o resumo aparece duas vezes no DOM
    await expect(linha.getByTestId("am-teto-resumo").first()).toContainText("máximo R$ 1.000,00");
    await verificarTelaResponsiva(tela, info, "acesso-tetos-fila");
    await linha.getByRole("link").first().click();
    await tela.getByTestId("aprovar").click();
    await expect(tela.getByTestId("aprovacao-badge")).toContainText("Aprovada");
  } finally {
    await ctxDono.close();
  }
  await compradora.put(`/compras-produtos/${compra.id}/situacao`, { situacao_id: situacoes[2].id });

  // o pagamento do dia, na tela da conta: pede, o dono aprova e a baixa passa sem o código
  await page.goto("/financeiro/contas-a-pagar/" + conta.id);
  await expect(page.getByTestId("aprovacao-caixa")).toContainText("excede o seu teto de pagamentos no dia");
  await page.getByTestId("solicitar-aprovacao").click();
  await expect(page.getByTestId("aprovacao-badge")).toContainText("Aguardando aprovação");
  const pendente = (await dono.get("/aprovacoes?estado=pendente&tipo=pagamento")).items[0];
  expect(pendente.teto).toBe("Pagamentos no dia");
  await dono.post(`/aprovacoes/${pendente.id}/aprovar`, {});
  await page.reload();
  await expect(page.getByTestId("aprovacao-badge")).toContainText("Aprovada");
  await page.getByTestId("baixar").click();
  await page.getByTestId("confirmar-baixa").click();
  await expect(page.getByTestId("saldo")).toHaveText("R$ 0,00");
  await expect(page.getByTestId("texto-codigo-gerente")).toHaveCount(0);

  // a compra paga no ato pede os dois: o teto do mês e, na própria tela, o do pagamento
  const pix = await formaDePagamento(dono, "pix");
  await dono.put("/financeiro/formas-pagamento/" + pix, { nome: "Pix", tipo: "pix", confirmacao_automatica: "sempre" });
  const paga = await compradora.post("/compras-produtos", { fornecedor_id: fornecedor.id, data_emissao: "2026-11-12", situacao_id: situacoes[0].id,
    forma_pagamento: "avista", parcelas: [{ vencimento: "2026-11-12", valor: "80,00", forma: "pix" }],
    itens: [{ item_id: item.id, quantidade: "8", custo_unit: "10,00" }] });
  await page.goto("/estoque/compras-produtos?compra=" + paga.id);
  const pagamento = page.getByTestId("aprovacao-caixa-pagamento");
  await expect(pagamento).toContainText("excede o seu teto de pagamentos no dia");
  await pagamento.getByTestId("solicitar-aprovacao").click();
  await expect(pagamento.getByTestId("aprovacao-badge")).toContainText("Aguardando aprovação");
  await expect(pagamento.getByTestId("aprovacao-teto-resumo")).toContainText("com esta fica R$ 160,00");
  await verificarTelaResponsiva(page, info, "acesso-tetos-caixa-pagamento", { escopo: '[data-testid="aprovacao-caixa-pagamento"]' });
});
