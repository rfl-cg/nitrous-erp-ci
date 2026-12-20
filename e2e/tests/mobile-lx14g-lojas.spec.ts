import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, clienteApi, emailUnico, SENHA } from "./helpers/empresa";
import { semEstouroEmTodas } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { hoje as hojeBrasilia, somarMeses } from "./datas";

// LX-14g: relatório Comparar lojas (Relatórios > Vendas), em todos os perfis.

test("LX-14g compara as lojas lado a lado e só mostra as permitidas", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.medio);
  const ctx = await contextoDoPerfil(browser, testInfo);
  const page = await ctx.newPage();
  try {
    const email = emailUnico("lx14g", testInfo);
    await cadastrarEmpresa(page, "Lojas LX14G", email, { nome: "Admin LX14G" });
    const api = await apiLogada(page.request, email, { verificarGet: true });
    const { post } = api;
    const me = await api.get("/auth/me");
    const filial = await post("/lojas", { nome: "Filial LX14G", cnpj: "11222333000181" });
    const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente LX14G", documento: "52998224725" });
    const lojasServico = [{ loja_id: me.loja_atual.id }, { loja_id: filial.id }];
    const s100 = await post("/servicos", { nome: "Serviço 100 LX14G", custo: "0", valor_venda: "100", lojas: lojasServico });
    const s50 = await post("/servicos", { nome: "Serviço 50 LX14G", custo: "0", valor_venda: "50", lojas: lojasServico });
    const situacoes = await api.get("/situacoes-pedido");
    const situacao = situacoes.find((x: { etapa: string; nome: string }) => x.etapa === "venda" && x.nome === "Concretizada");
    // data-real: o servidor calcula «hoje» e o período de comparação pelo relógio dele (Brasília); as vendas do preparo são relativas a ele, pela API
    const hoje = hojeBrasilia();
    const mesPassado = somarMeses(`${hoje.slice(0, 7)}-15`, -1); // dentro do período anterior do mês atual (os 28 a 31 dias antes)
    const loginB = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA, loja_id: filial.id } });
    const apiB = clienteApi(page.request, { Authorization: `Bearer ${(await loginB.json()).access_token}` });
    const vender = (a: typeof api, data: string, servico: { id: string }) =>
      a.post("/vendas", { cliente_id: cliente.id, data, situacao_id: situacao.id, itens: [{ item_id: servico.id, quantidade: "1" }] });
    // Loja principal: 50 no mês passado e 100 agora (+100,0%). Filial: 100 no mês passado e 50 agora (-50,0%).
    await vender(api, mesPassado, s50);
    await vender(api, hoje, s100);
    await vender(apiB, mesPassado, s100);
    await vender(apiB, hoje, s50);

    await page.goto("/relatorios/vendas");
    await page.getByTestId("relatorio-lojas").click();
    await expect(page.getByRole("heading", { name: "Comparar lojas", exact: true })).toBeVisible();
    await expect(page.getByTestId("rel-cartoes")).toContainText("Receita");
    await expect(page.getByTestId("rel-cartoes")).toContainText("R$ 150,00");
    await expect(page.getByTestId("rel-tabela")).toContainText("Filial LX14G");
    // Variação sobre o período anterior: sinal de + na alta; a queda sai em vermelho (rel-neg).
    await expect(page.getByTestId("rel-tabela")).toContainText("+100,0%");
    await expect(page.getByTestId("rel-tabela")).toContainText("-50,0%");
    await expect(page.getByTestId("rel-tabela").locator(".rel-neg", { hasText: "-50,0%" })).toHaveCount(2); // a receita e a sobra (serviço sem custo) caem juntas

    // A API traz as duas lojas, cada uma com os próprios números.
    const rel = await api.get(`/relatorios/lojas?de=${hoje}&ate=${hoje}`);
    expect(rel.total).toBe(2);

    await semEstouroEmTodas(page, { larguras: [1920, 1366, 1180, 1024, 820, 390, 360] });

    // Quem só tem a loja principal vê só ela.
    const grupo = await post("/grupos-acesso", { nome: "LX14G loja única", permissoes: ["vendas.vendas.ver", "relatorios.vendas.ver"] });
    const emailU = emailUnico("lx14gu", testInfo);
    await post("/funcionarios", {
      nome: "Usuário LX14G", email: emailU, lojas: [me.loja_atual.id],
      horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
      acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA },
    });
    const apiU = await apiLogada(page.request, emailU, { verificarGet: true });
    const relU = await apiU.get(`/relatorios/lojas?de=${hoje}&ate=${hoje}`);
    expect(relU.total).toBe(1);
    expect((await apiU.resposta("GET", `/relatorios/lojas?loja_id=${filial.id}`)).status()).toBe(403);
  } finally {
    await ctx.close();
  }
});
