import { expect, test } from "@playwright/test";
import { contextoDoPerfil } from "./helpers/perfil";
import { LARGURAS_COMPLETAS, semEstouroEmTodas } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { abrirSecao, primeiraSecao, secaoDaPagina } from "./helpers/pedido-celular";

// LX-02: alíquotas da loja, relatório Sobra por pedido e Conta da venda, em todos os perfis.

// Contexto com as opções do perfil do projeto (baseURL, viewport, toque), como em mobile-navegacao.
test("LX-02 configura alíquotas, vê a sobra por pedido e a Conta da venda", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.medio);
  const ctx = await contextoDoPerfil(browser, testInfo);
  const page = await ctx.newPage();
  try {
    const email = emailUnico("lx02", testInfo);
    await cadastrarEmpresa(page, "Sobra LX02", email, { nome: "Admin LX02" });
    const { get, post } = await apiLogada(page.request, email);
    const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente LX02", documento: "52998224725" });
    const me = await get("/auth/me");
    const servico = await post("/servicos", { nome: "Serviço LX02", custo: "60", valor_venda: "100", lojas: [{ loja_id: me.loja_atual.id }] });
    const situacoes = await get("/situacoes-pedido");
    const situacao = situacoes.find((x: { etapa: string; nome: string }) => x.etapa === "venda" && x.nome === "Concretizada");
    const hoje = hojeBR();
    const venda = await post("/vendas", { cliente_id: cliente.id, data: hoje, situacao_id: situacao.id, itens: [{ item_id: servico.id, quantidade: "1" }] });

    // Alíquotas da loja pela tela de configuração.
    await page.goto("/configuracoes/impostos-loja");
    await expect(page.getByRole("heading", { name: "Impostos da loja" })).toBeVisible();
    await page.getByTestId("nova-aliquota").click();
    const linha = page.getByTestId("aliquota-linha").first();
    await linha.locator("input").nth(0).fill("ICMS");
    await linha.locator("input").nth(1).fill("10");
    await expect(page.getByTestId("aliquotas-total")).toContainText("10,00%");
    await page.getByTestId("salvar-aliquotas").click();
    await expect(page.getByText("Alíquotas salvas.")).toBeVisible();
    await page.reload();
    await expect(page.getByTestId("aliquota-linha")).toHaveCount(1);

    // Relatório Sobra por pedido (Relatórios > Vendas).
    await page.goto("/relatorios/vendas");
    await page.getByTestId("relatorio-sobra").click();
    await expect(page.getByRole("heading", { name: "Margem por pedido", exact: true })).toBeVisible();
    await expect(page.getByTestId("rel-tabela")).toContainText("Cliente LX02");
    await expect(page.getByTestId("rel-cartoes")).toContainText("Margem");
    await expect(page.getByTestId("rel-cartoes")).toContainText("R$ 10,00");

    // Conta da venda no pedido.
    const api = await get(`/vendas/${venda.id}/conta`);
    expect(api.receita).toBe("100.00");
    expect(api.impostos).toBe("10.00");
    await page.goto(`/vendas/${venda.id}`);
    await abrirSecao(page, testInfo, "Conta da venda");
    await expect(page.getByTestId("conta-venda")).toBeVisible();
    await expect(page.getByTestId("conta-receita")).toContainText("R$ 100,00");
    await expect(page.getByTestId("conta-impostos")).toContainText("R$ 10,00");
    await expect(page.getByTestId("conta-itens")).toContainText("Serviço LX02");

    await semEstouroEmTodas(page, { larguras: LARGURAS_COMPLETAS });

    // Quem não vê custos não encontra a aba nem o relatório, e a API recusa a conta.
    const emailSemCusto = `lx02.sem.${Date.now()}.${testInfo.project.name}@nitrous.test`;
    const grupo = await post("/grupos-acesso", { nome: "LX02 sem custo", permissoes: ["vendas.vendas.ver", "relatorios.vendas.ver"] });
    await post("/funcionarios", {
      nome: "Usuário LX02 sem custo", email: emailSemCusto, lojas: [me.loja_atual.id],
      horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
      acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA },
    });
    const semCusto = await apiLogada(page.request, emailSemCusto);
    expect((await semCusto.resposta("GET", `/vendas/${venda.id}/conta`)).status()).toBe(403);

    const ctxSemCusto = await contextoDoPerfil(browser, testInfo);
    try {
      const outro = await ctxSemCusto.newPage();
      await outro.goto("/login");
      await outro.getByLabel("E-mail").fill(emailSemCusto);
      await outro.getByLabel("Senha").fill(SENHA);
      const entrou = outro.waitForResponse((r) => r.url().endsWith("/v1/auth/login") && r.request().method() === "POST");
      await outro.getByRole("button", { name: "Entrar" }).click(); // roteiro:login:ok espera a resposta de /v1/auth/login armada antes do clique (o `entrar` não expõe a resposta)
      expect((await entrou).ok()).toBeTruthy();
      await expect(outro.getByRole("heading", { name: "Entre na sua empresa", exact: true })).toHaveCount(0);
      await expect(outro.getByRole("heading", { level: 1 })).toBeVisible();

      await outro.goto(`/vendas/${venda.id}`);
      await expect(primeiraSecao(outro, testInfo)).toBeVisible();
      await expect(secaoDaPagina(outro, testInfo, "Conta da venda")).toHaveCount(0);

      await outro.goto("/relatorios/vendas");
      await expect(outro.getByTestId("relatorios-grupo")).toBeVisible();
      await expect(outro.getByTestId("relatorio-sobra")).toHaveCount(0);
      await outro.goto("/relatorios/vendas/sobra");
      await expect(outro.getByText("Relatório não encontrado")).toBeVisible();
    } finally {
      await ctxSemCusto.close();
    }
  } finally {
    await ctx.close();
  }
});
