import { expect, test } from "@playwright/test";
import { hoje } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { clienteApi, entrar, SENHA } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { respostaProblema } from "./helpers/falhar-rota";
import { TEMAS, aplicarTema, verificaLayout } from "./helpers/layout";
import { ehCelular } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

// CEL-03: o Início do celular mostra o dia por permissão e cada bloco abre a lista já filtrada; o painel inteiro fica em `/painel`.
// Computador e tablet seguem no Painel de sempre, e `/painel` neles abre o mesmo Painel, sem redirecionar.

const DIA = hoje(); // data-real: a conta «vence hoje» e o Início usa o dia do servidor
const VENCIDA = "2026-01-10";
const LAYOUT = { navegacao: ".inicio-cel, .cel-barra" };

test("o Início mostra o dia, abre as listas filtradas e leva ao painel completo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const api = await empresaPorApi(request, { prefixo: "iniciocel", empresa: "Inicio Celular E2E", nome: "Dora Dona", base }, info);
  const conta = await contaBancaria(api);
  const forma = await formaDePagamento(api, "boleto");
  const pessoa = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Mercadinho Nossa Senhora da Conceição do Alto da Boa Vista" })).id as string;
  const lancar = async (tela: "receber" | "pagar", descricao: string, vencimento: string, valor: string) =>
    api.post(`/financeiro/contas-a-${tela}`, {
      descricao, competencia: vencimento, vencimento, valor, forma_pagamento_id: forma, conta_bancaria_id: conta,
      plano_conta_id: await planoDeContas(api, tela === "receber" ? "receita" : "despesa"), ...(tela === "receber" ? { pessoa_id: pessoa } : {}),
    });
  await lancar("receber", "Boleto que vence hoje", DIA, "1234567,89");
  await lancar("receber", "Boleto para depois", "2099-01-10", "50,00");
  await lancar("pagar", "Aluguel atrasado", VENCIDA, "860,00");
  const loja = (await api.get("/lojas"))[0].id as string;
  await api.post("/produtos", { nome: "Café torrado abaixo do mínimo", custo: "10,00", lojas: [{ loja_id: loja, minimo: "10", atual: "2" }] });
  // uma visão padrão salva em Vendas: o período pedido pelo Início tem de valer mais que o dela
  const antigo = { de: "2026-01-01", ate: "2026-01-31", periodo_rotulo: "Janeiro de 2026" };
  const visao = (await api.post("/eu/visoes", { tela: "vendas", nome: "Período antigo", compartilhada: false, config: { filtros: antigo, colunas: [] } })).id as string;
  await api.chamar("PUT", "/eu/preferencias/visoes_padrao", { telas: { vendas: visao } });
  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  const pedidosDeCargas: string[] = [];
  page.on("request", (r) => {
    const u = new URL(r.url());
    if (u.pathname.includes("/v1/entregas")) pedidosDeCargas.push(`${u.pathname}?per_page=${u.searchParams.get("per_page")}`);
  });
  await page.goto("/");

  if (!(await ehCelular(page))) {
    await expect(page.getByRole("button", { name: "Personalizar" })).toBeVisible();
    await expect(page.getByTestId("inicio-celular")).toHaveCount(0);
    await page.goto("/painel");
    await expect(page.getByRole("button", { name: "Personalizar" })).toBeVisible();
    await expect(page).toHaveURL(/\/painel$/);
    await expect(page.getByTestId("inicio-celular")).toHaveCount(0);
    return;
  }

  const inicio = page.getByTestId("inicio-celular");
  await expect(inicio.getByRole("heading", { level: 1, name: /Dora/ })).toBeVisible();
  await expect(inicio.getByTestId("inicio-vendas-valor")).toContainText(/R\$\s0,00/);
  await expect(inicio.getByTestId("inicio-receber-valor")).toContainText(/R\$\s1\.234\.567,89/);
  await expect(inicio.getByTestId("inicio-receber")).toContainText("1 conta");
  await expect(inicio.getByTestId("inicio-pagar")).toContainText("Nenhuma conta");
  await expect(inicio.getByTestId("inicio-pagar-vencidas")).toContainText("1 conta a pagar vencida");
  await expect(inicio.getByTestId("inicio-pagar-vencidas")).toContainText(/R\$\s860,00/);
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await verificaLayout(page, LAYOUT);
    await info.attach(`inicio-${tema}`, { body: await page.screenshot({ fullPage: true }), contentType: "image/png" });
  }
  await aplicarTema(page, "light");
  // o Início só conta as cargas: não baixa a lista nem cada carga
  await expect.poll(() => pedidosDeCargas.length).toBeGreaterThan(0);
  expect([...new Set(pedidosDeCargas)]).toEqual(["/v1/entregas?per_page=1"]);

  await inicio.getByRole("link", { name: "A receber hoje" }).click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-receber\?status=vencem_hoje$/);
  await expect(page.getByText("Boleto que vence hoje").first()).toBeVisible();
  await expect(page.getByText("Boleto para depois")).toHaveCount(0);

  await page.goto("/");
  await page.getByTestId("inicio-pagar-vencidas").click();
  await expect(page).toHaveURL(/\/financeiro\/contas-a-pagar\?status=atrasado$/);
  await expect(page.getByText("Aluguel atrasado").first()).toBeVisible(); // vencida em outro mês: a lista abre em todo o período

  await page.goto("/");
  await page.getByTestId("inicio-estoque").click();
  await expect(page).toHaveURL(/\/itens\/produtos\?.*situacao_estoque=abaixo_minimo/);
  await expect(page.getByText("Café torrado abaixo do mínimo").first()).toBeVisible();

  await page.goto("/");
  await page.getByRole("link", { name: "Vendas de hoje", exact: true }).click();
  await expect(page).toHaveURL(/\/vendas(\?de=.*)?$/); // a lista do celular usa o pedido e limpa o endereço
  await expect(page.getByTestId("visoes-botao")).toBeVisible();
  const periodo = page.getByTestId("lista-celular").locator(".cel-topo-sub");
  await expect(periodo).toHaveText("Hoje");
  // controle: sem o pedido no endereço, a visão padrão continua abrindo
  await page.goto("/vendas");
  await expect(periodo).toContainText("Janeiro de 2026");

  await page.goto("/");
  await page.getByTestId("inicio-painel").click();
  await expect(page).toHaveURL(/\/painel$/);
  await expect(page.getByRole("button", { name: "Personalizar" })).toBeVisible();

  // erro na consulta do painel: mostra «Tentar novamente» e não afirma «Nenhuma pendência.»
  await page.route("**/v1/painel/dados", (r) => r.fulfill(respostaProblema(500, "Falha simulada")));
  await page.goto("/");
  await page.reload();
  await expect(page.getByRole("button", { name: "Tentar novamente" }).first()).toBeVisible();
  await expect(page.getByTestId("inicio-sem-pendencias")).toHaveCount(0);
  await page.unroute("**/v1/painel/dados");
  await page.getByRole("button", { name: "Tentar novamente" }).first().click();
  await expect(page.getByTestId("inicio-receber-valor")).toContainText(/R\$\s1\.234\.567,89/);

  // sem conexão: aviso visível na tela
  await page.context().setOffline(true);
  await expect(page.getByTestId("inicio-sem-conexao")).toBeVisible();
  await page.context().setOffline(false);
});

test("quem não tem o financeiro nem as vendas não vê os valores", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const api = await empresaPorApi(request, { prefixo: "inicioest", empresa: "Inicio Estoque E2E", nome: "Dora Dona", base }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  const grupo = (await api.post("/grupos-acesso", { nome: "Só estoque", permissoes: ["itens.produtos.ver", "relatorios.estoque.ver", "agenda.ver"] })).id as string;
  const email = `estoque.${api.email}`;
  await api.post("/funcionarios", { nome: "Elias Estoque", email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } });
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/");
  if (!(await ehCelular(page))) return; // o Painel por permissão já é coberto pelos specs dele

  const inicio = page.getByTestId("inicio-celular");
  await expect(inicio.getByTestId("inicio-sem-pendencias")).toBeVisible();
  await expect(inicio.getByTestId("inicio-vendas")).toHaveCount(0);
  await expect(inicio.getByTestId("inicio-receber")).toHaveCount(0);
  await expect(inicio.getByTestId("inicio-pagar")).toHaveCount(0);
  await expect(inicio).not.toContainText("R$");
});

test("com duas lojas, o cartão e a lista aberta somam o mesmo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const api = await empresaPorApi(request, { prefixo: "iniciolojas", empresa: "Inicio Lojas E2E", nome: "Dora Dona", base }, info);
  const norte = (await api.post("/lojas", { nome: "Zona Norte" })).id as string;
  // conta criada depois da segunda loja e sem lista de lojas: vale nas duas
  const conta = (await api.post("/financeiro/contas-bancarias", { nome: "Conta das duas lojas", saldo_inicial: "0" })).id as string;
  const forma = await formaDePagamento(api, "boleto");
  const plano = await planoDeContas(api, "receita");
  const pessoa = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Duas Lojas" })).id as string;
  const lancar = (quem: Pick<typeof api, "post">, descricao: string, valor: string) =>
    quem.post("/financeiro/contas-a-receber", { descricao, competencia: DIA, vencimento: DIA, valor, forma_pagamento_id: forma, conta_bancaria_id: conta, plano_conta_id: plano, pessoa_id: pessoa });
  await lancar(api, "Boleto da matriz", "10,00");
  // a conta entra na loja da sessão: outra sessão, trocada para a Zona Norte, lança o segundo
  const sessao = async (rota: "login" | "refresh", data: Record<string, string>) => {
    const r = await request.post(`${base}/v1/auth/${rota}?modo=token`, { data });
    expect(r.ok(), await r.text()).toBeTruthy();
    return (await r.json()) as { access_token: string; refresh_token: string };
  };
  const { refresh_token } = await sessao("login", { email: api.email, senha: SENHA });
  const { access_token } = await sessao("refresh", { refresh_token, loja_id: norte });
  const naNorte = clienteApi(request, { Authorization: `Bearer ${access_token}` }, { base });
  await lancar(naNorte, "Boleto da zona norte", "5,00");
  // uma venda concretizada em cada loja, sem parcelas (não mexe no «A receber hoje»)
  const servico = (await api.post("/servicos", { nome: "Montagem", custo: "1", valor_venda: "10,00", lojas: (await api.get("/lojas") as { id: string }[]).map((l) => ({ loja_id: l.id })) })).id as string;
  const concretizada = ((await api.get("/situacoes-pedido")) as { id: string; etapa: string; nome: string }[]).find((s) => s.etapa === "venda" && s.nome === "Concretizada")!.id;
  for (const [quem, valor] of [[api, "20,00"], [naNorte, "15,00"]] as const) {
    const venda = (await quem.post("/vendas", { cliente_id: pessoa, data: DIA, condicao: "sem", itens: [{ item_id: servico, quantidade: "1", valor_unit: valor }] })).id as string;
    await quem.put(`/vendas/${venda}/situacao`, { situacao_id: concretizada });
  }
  // um produto baixo só na Zona Norte, um baixo só na matriz e um inativo baixo na Zona Norte
  const matriz = ((await api.get("/lojas")) as { id: string }[]).find((l) => l.id !== norte)!.id;
  const estoque = (nome: string, naMatriz: string, naNorte: string, extra: Record<string, unknown> = {}) =>
    api.post("/produtos", { nome, custo: "10,00", lojas: [{ loja_id: matriz, minimo: "10", atual: naMatriz }, { loja_id: norte, minimo: "10", atual: naNorte }], ...extra });
  await estoque("Café baixo na Zona Norte", "50", "2");
  await estoque("Açúcar baixo na matriz", "2", "50");
  await estoque("Filtro inativo baixo na Zona Norte", "50", "2", { ativo: false });

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto("/");
  if (!(await ehCelular(page))) return; // o Painel já tem os specs dele

  const inicio = page.getByTestId("inicio-celular");
  await expect(inicio.getByTestId("inicio-receber-valor")).toContainText(/R\$\s15,00/);
  // LOJAS-76: a lista aceita «todas», então o cartão abre as vendas de hoje das duas lojas (antes abria o painel completo)
  const vendas = inicio.getByRole("link", { name: "Vendas de hoje de todas as lojas", exact: true });
  await expect(vendas).toHaveAttribute("href", /\/vendas\?.*loja=todas/);
  await expect(inicio.getByTestId("inicio-vendas-valor")).toContainText(/R\$\s35,00/);
  await vendas.click();
  await expect(page.getByTestId("lista-celular").locator(".cel-topo-sub")).toHaveText("Hoje · Todas as lojas");
  await expect(page.getByTestId("total-da-lista")).toContainText("Total de 2 vendas");
  await expect(page.getByTestId("total-da-lista")).toContainText(/R\$\s35,00/);
  await page.goto("/");
  await inicio.getByRole("link", { name: "A receber hoje" }).click();
  await expect(page).toHaveURL(/status=vencem_hoje&loja=todas$/);
  await expect(page.getByText("Boleto da matriz").first()).toBeVisible();
  await expect(page.getByText("Boleto da zona norte").first()).toBeVisible();

  await page.goto("/");
  await inicio.getByTestId("inicio-lojas").click();
  await page.getByRole("dialog", { name: "Lojas" }).getByRole("button", { name: "Zona Norte" }).click();
  await expect(inicio.getByTestId("inicio-receber-valor")).toContainText(/R\$\s5,00/);
  await inicio.getByRole("link", { name: "A receber hoje" }).click();
  await expect(page.getByText("Boleto da zona norte").first()).toBeVisible();
  await expect(page.getByText("Boleto da matriz")).toHaveCount(0);

  // o aviso de estoque baixo abre a lista da loja escolhida no Início, só com os produtos ativos dela
  await page.goBack(); // voltar (sem recarregar) mantém a loja escolhida no Início
  await expect(inicio.getByTestId("inicio-receber-valor")).toContainText(/R\$\s5,00/);
  await inicio.getByTestId("inicio-estoque").click();
  await expect(page).toHaveURL(/situacao_estoque=abaixo_minimo/);
  await expect(page).toHaveURL(/loja=/);
  await expect(page.getByTestId("produtos-escopo-estoque")).toHaveText("Estoque na loja Zona Norte");
  await expect(page.getByTestId("produto-lista-item")).toHaveCount(1);
  await expect(page.getByTestId("produto-lista-item")).toContainText("Café baixo na Zona Norte");
});

// LOJAS-76: «Minhas vendas de hoje» soma só as do vendedor, e a lista aberta por ele usa o mesmo filtro.
test("o cartão «Minhas vendas de hoje» abre a lista filtrada pelo vendedor", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const api = await empresaPorApi(request, { prefixo: "inicioseu", empresa: "Inicio Vendedor E2E", nome: "Dora Dona", base }, info);
  const loja = (await api.get("/lojas"))[0].id as string;
  const grupo = (await api.post("/grupos-acesso", { nome: "Vendedores", permissoes: ["vendas.vendas.ver", "relatorios.vendas.ver"] })).id as string;
  const email = `vendedor.${api.email}`;
  const vendedor = (await api.post("/funcionarios", { nome: "Vera Vendedora", email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } })).id as string;
  const servico = (await api.post("/servicos", { nome: "Montagem", custo: "1", valor_venda: "10,00", lojas: [{ loja_id: loja }] })).id as string;
  const cliente = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente do Balcão" })).id as string;
  const concretizada = ((await api.get("/situacoes-pedido")) as { id: string; etapa: string; nome: string }[]).find((s) => s.etapa === "venda" && s.nome === "Concretizada")!.id;
  for (const [dono, valor] of [[vendedor, "12,00"], [undefined, "30,00"]] as const) {
    const venda = (await api.post("/vendas", { cliente_id: cliente, data: DIA, condicao: "sem", vendedor_id: dono, itens: [{ item_id: servico, quantidade: "1", valor_unit: valor }] })).id as string;
    await api.put(`/vendas/${venda}/situacao`, { situacao_id: concretizada });
  }

  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/");
  if (!(await ehCelular(page))) return; // o Painel já tem os specs dele

  const inicio = page.getByTestId("inicio-celular");
  await expect(inicio.getByTestId("inicio-vendas-valor")).toContainText(/R\$\s12,00/);
  await inicio.getByRole("link", { name: "Minhas vendas de hoje", exact: true }).click();
  const total = page.getByTestId("total-da-lista");
  await expect(total).toContainText("Total de 1 venda");
  await expect(total).toContainText(/R\$\s12,00/);
  // o filtro aparece com o nome da pessoa, mesmo sem a permissão de listar funcionários
  await page.getByRole("button", { name: "Filtros (1)" }).click();
  await expect(page.getByRole("dialog", { name: "Filtrar vendas" }).getByRole("combobox", { name: "Vendedor" }).locator("option:checked")).toHaveText("Vera Vendedora");
});

test("com «Todas as lojas», o aviso de estoque baixo abre a lista com o produto que só soma abaixo do mínimo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const api = await empresaPorApi(request, { prefixo: "iniciotodas", empresa: "Inicio Todas E2E", nome: "Dora Dona", base }, info);
  const norte = (await api.post("/lojas", { nome: "Zona Norte" })).id as string;
  const matriz = ((await api.get("/lojas")) as { id: string }[]).find((l) => l.id !== norte)!.id;
  // na loja atual o saldo está no mínimo; só a soma das duas fica abaixo
  await api.post("/produtos", { nome: "Café baixo na soma", custo: "10,00", lojas: [{ loja_id: matriz, minimo: "10", atual: "10" }, { loja_id: norte, minimo: "10", atual: "2" }] });

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto("/");
  if (!(await ehCelular(page))) return; // o Painel já tem os specs dele

  await page.getByTestId("inicio-celular").getByTestId("inicio-estoque").click();
  await expect(page).toHaveURL(/loja=todas/);
  await expect(page.getByTestId("produtos-escopo-estoque")).toHaveText("Estoque em todas as lojas");
  await expect(page.getByTestId("produto-lista-item")).toHaveCount(1);
  await expect(page.getByTestId("produto-lista-item")).toContainText("Café baixo na soma");
});
