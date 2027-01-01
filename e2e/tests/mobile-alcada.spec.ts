import { confirmarNoCelular, provarPergunta } from "./helpers/acesso";
import { competenciaAtual, hoje, somarMeses } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { expect, test } from "@playwright/test";
import { entrar, SENHA } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { aprovarPedido, botaoDeAprovar } from "./helpers/pedido-celular";
import { ehCelularFin } from "./helpers/financeiro-celular";

// OE-19: alçada de compra e de pagamento. A configuração, a caixa de aprovação na gaveta da compra e na conta a pagar.
// Roda no computador e nos perfis de celular e tablet.

test("alçada: configurar, pedir e aprovar a compra e rejeitar o pagamento", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.medio);
  const sufixo = `${Date.now().toString(36)}.${info.project.name}`;
  const { email, get, post } = await empresaPorApi(request, { prefixo: "alcada", empresa: "Alçada E2E", nome: "Dono Alçada", base }, info);

  // dados de preparo
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const prod = (await post("/produtos", { nome: "Arroz alçada", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "5" }] })).id as string;
  const forn = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Alçada", razao_social: "Fornecedor Alçada Ltda", documento: "04221987000125", email: "forn@nitrous.test" })).id as string;
  const sits = await get("/situacoes-compra");
  const compra = (await post("/compras-produtos", { fornecedor_id: forn, data_emissao: hoje(), situacao_id: sits[0].id, itens: [{ item_id: prod, quantidade: "12", custo_unit: "10,00" }] })).id as string;
  const conta = (await post("/financeiro/contas-a-pagar", { descricao: "Aluguel alçada", competencia: competenciaAtual(), vencimento: somarMeses(hoje(), 1), valor: "1.000,00", plano_conta_id: await planoDeContas({ get }, "despesa"), forma_pagamento_id: await formaDePagamento({ get }, "boleto"), conta_bancaria_id: await contaBancaria({ get }) })).id as string;

  // o aprovador: outra pessoa, com a permissão de aprovar
  const grupo = (await post("/grupos-acesso", { nome: "Aprovadores", permissoes: ["alcada.aprovar", "alcada.ver", "estoque.compras.ver", "financeiro.pagar.ver"] })).id as string;
  const emailAp = `aprovador.${sufixo}@nitrous.test`;
  await post("/funcionarios", {
    nome: "Gerente Aprovador",
    email: emailAp,
    lojas: [lojas[0].id],
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: true, grupo_id: grupo, senha: SENHA },
  });

  // sem regra a conta a pagar não mostra nada
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto(`/financeiro/contas-a-pagar/${conta}`);
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Aluguel alçada");
  await expect(page.getByTestId("aprovacao-caixa")).toHaveCount(0);

  // configurar a alçada pela tela
  await page.goto("/configuracoes/alcada");
  await expect(page.getByTestId("alcada-vazia")).toBeVisible();
  await page.getByRole("region", { name: "Nova regra" }).getByLabel("Tipo").selectOption("compra");
  await page.getByLabel("Valor da alçada").fill("100,00");
  await provarPergunta(page, () => page.getByTestId("salvar-alcada").click(), "Salvar alçada", () => get("/config/alcada"));
  await expect(page.getByTestId("alcada-regra")).toHaveCount(1);
  await page.getByRole("region", { name: "Nova regra" }).getByLabel("Tipo").selectOption("pagamento");
  await page.getByLabel("Valor da alçada").fill("500,00");
  await page.getByTestId("salvar-alcada").click();
  await confirmarNoCelular(page, "Salvar alçada");
  await expect(page.getByTestId("alcada-regra")).toHaveCount(2);
  await expect(page.getByTestId("alcada-regra").first()).toContainText("A partir de R$");

  // a compra de R$ 120 precisa de aprovação: o dono pede e vê "Aguardando aprovação", sem poder aprovar
  await page.goto("/estoque/compras-produtos");
  await page.getByTestId("linha-compra").first().click();
  await expect(page.getByTestId("aprovacao-badge")).toContainText("Precisa de aprovação");
  await page.getByTestId("solicitar-aprovacao").click();
  await expect(page.getByTestId("aprovacao-badge")).toContainText("Aguardando aprovação");
  await expect(page.getByTestId("aprovar")).toHaveCount(0);

  // o aprovador (outra pessoa, outro navegador) vê o pedido e aprova
  const ctxAp = await contextoDoPerfil(browser, info);
  try {
    const ap = await ctxAp.newPage();
    await entrar(ap, emailAp, { exato: true, aguardarSaida: true });
    await ap.goto("/estoque/compras-produtos");
    await ap.getByTestId("linha-compra").first().click();
    await expect(ap.getByTestId("aprovacao-badge")).toContainText("Aguardando aprovação");
    await ap.getByTestId("aprovar").click();
    await expect(ap.getByTestId("aprovacao-badge")).toContainText("Aprovada");

    // o pagamento de R$ 1.000: o dono pede, o aprovador rejeita com o motivo
    await page.goto(`/financeiro/contas-a-pagar/${conta}`);
    await expect(page.getByTestId("aprovacao-badge")).toContainText("Precisa de aprovação");
    await page.getByTestId("solicitar-aprovacao").click();
    await expect(page.getByTestId("aprovacao-badge")).toContainText("Aguardando aprovação");
    await ap.goto(`/financeiro/contas-a-pagar/${conta}`);
    if (ehCelularFin(info)) {
      const analisar = ap.getByTestId("analisar-aprovacao");
      await expect(analisar).not.toHaveAttribute("aria-disabled", "true");
      await analisar.click();
      await ap.getByRole("button", { name: "Rejeitar", exact: true }).click();
    } else {
      await ap.getByTestId("rejeitar").click();
    }
    await expect(ap.getByTestId("confirmar-rejeicao")).toBeDisabled();
    await ap.getByTestId("motivo-rejeicao").fill("Sem orçamento este mês");
    await ap.getByTestId("confirmar-rejeicao").click();
    await expect(ap.getByTestId("aprovacao-badge")).toContainText("Aprovação rejeitada");
  } finally {
    await ctxAp.close();
  }

  // de volta ao dono: a compra aprovada pode mudar para a situação que lança; o pagamento rejeitado mostra o motivo
  await page.goto(`/financeiro/contas-a-pagar/${conta}`);
  await expect(page.getByTestId("aprovacao-caixa")).toContainText("Sem orçamento este mês");
  await page.goto("/estoque/compras-produtos");
  await page.getByTestId("linha-compra").first().click();
  await expect(page.getByTestId("aprovacao-badge")).toContainText("Aprovada");
  await page.getByLabel("Alterar situação").selectOption({ label: "Confirmada" });
  await expect.poll(async () => (await get(`/compras-produtos/${compra}`)).estoque_lancado).toBe(true);
});

// ALC-02: alçada de venda por desconto médio. Configurada na mesma tela; a caixa aparece no orçamento e o aprovador libera.
test("alçada de venda: desconto médio acima do limite pede aprovação no orçamento", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.medio);
  const sufixo = `${Date.now().toString(36)}.v.${info.project.name}`;
  const { email, get, post } = await empresaPorApi(request, { prefixo: "alcvenda", empresa: "Alçada Venda E2E", nome: "Dono Alçada Venda", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const tabela = (await get("/tabelas-preco"))[0].id as string; // produto: o preço vem da tabela (valor_venda só vale para serviço)
  const prod = (await post("/produtos", { nome: "Arroz alçada venda", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", precos: [{ tabela_id: tabela, valor: "20,00" }], lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] })).id as string;
  const cliente = (await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente alçada venda", email: "cliente.alcada@nitrous.test" })).id as string;
  const orc = (await post("/orcamentos", { cliente_id: cliente, data: hoje(), itens: [{ item_id: prod, quantidade: "2", desconto: "25", desconto_tipo: "percentual" }] })).id as string;
  const grupo = (await post("/grupos-acesso", { nome: "Aprovadores venda", permissoes: ["alcada.aprovar", "alcada.ver", "vendas.orcamentos.ver"] })).id as string;
  const emailAp = `aprovador.${sufixo}@nitrous.test`;
  await post("/funcionarios", {
    nome: "Gerente Aprovador Venda",
    email: emailAp,
    lojas: [lojas[0].id],
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: true, grupo_id: grupo, senha: SENHA },
  });

  // sem regra o orçamento não mostra a caixa
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto(`/orcamentos/${orc}`);
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await expect(page.getByTestId("aprovacao-caixa")).toHaveCount(0);

  // ligar a regra de desconto médio pela tela
  await page.goto("/configuracoes/alcada");
  await page.getByRole("region", { name: "Nova regra" }).getByLabel("Tipo").selectOption("venda");
  await expect(page.getByTestId("salvar-alcada")).toBeDisabled();
  await page.getByTestId("alcada-desconto").fill("10");
  await page.getByTestId("salvar-alcada").click();
  await confirmarNoCelular(page, "Salvar alçada");
  await expect(page.getByTestId("alcada-regra")).toHaveCount(1);
  await expect(page.getByTestId("alcada-regra")).toContainText("desconto médio de 10,00%");

  // o orçamento com 25% de desconto precisa de aprovação; o dono pede e não pode aprovar
  await page.goto(`/orcamentos/${orc}`);
  await expect(page.getByTestId("aprovacao-badge")).toContainText("Precisa de aprovação");
  await expect(page.getByTestId("aprovacao-caixa")).toContainText("25,00%");
  await page.getByTestId("solicitar-aprovacao").click();
  await expect(page.getByTestId("aprovacao-badge")).toContainText("Aguardando aprovação");
  await expect(botaoDeAprovar(page, info)).toHaveCount(0);

  const ctxAp = await contextoDoPerfil(browser, info);
  try {
    const ap = await ctxAp.newPage();
    await entrar(ap, emailAp, { exato: true, aguardarSaida: true });
    await ap.goto(`/orcamentos/${orc}`);
    await aprovarPedido(ap, info);
    await expect(ap.getByTestId("aprovacao-badge")).toContainText("Aprovada");
  } finally {
    await ctxAp.close();
  }
  await page.goto(`/orcamentos/${orc}`);
  await expect(page.getByTestId("aprovacao-badge")).toContainText("Aprovada");
});
