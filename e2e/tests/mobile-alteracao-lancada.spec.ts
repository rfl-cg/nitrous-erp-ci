import { expect, test, type APIRequestContext, type Browser, type Page, type TestInfo } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar, SENHA } from "./helpers/empresa";
import { formaDePagamento } from "./helpers/financeiro-api";
import { escolherCliente, irAoPasso } from "./helpers/pedido-passos";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { aprovarPedido } from "./helpers/pedido-celular";

// edicao-58: compra lançada ou venda concretizada que muda de fornecedor, cliente ou itens pede aprovação de novo, sem desfazer o
// lançamento: recusa, pedido da alteração, aprovação por outra pessoa e a mesma gravação de novo.
const DIA = "2026-11-12";

async function preparar(request: APIRequestContext, info: TestInfo, permissoes: string[]) {
  const sufixo = `${Date.now().toString(36)}.${info.project.name}`;
  const api = await empresaPorApi(request, { prefixo: "alterlanc", empresa: "Alteração E2E", nome: "Dono Alteração", base }, info);
  const lojas = await api.get("/lojas");
  const unidades = await api.get("/unidades");
  const tabela = (await api.get("/tabelas-preco"))[0].id as string;
  const produto = (await api.post("/produtos", { nome: "Arroz alteração", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", precos: [{ tabela_id: tabela, valor: "20,00" }], lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] })).id as string;
  const grupo = (await api.post("/grupos-acesso", { nome: "Aprovadores alteração", permissoes: ["alcada.aprovar", "alcada.ver", ...permissoes] })).id as string;
  const emailAp = `aprovador.${sufixo}@nitrous.test`;
  await api.post("/funcionarios", {
    nome: "Gerente Aprovador",
    email: emailAp,
    lojas: [lojas[0].id],
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: true, grupo_id: grupo, senha: SENHA },
  });
  return { ...api, produto, emailAp };
}

// o aprovador (outra pessoa, outro navegador) abre o documento, vê o que muda e aprova
async function aprovar(browser: Browser, info: TestInfo, email: string, abrir: (p: Page) => Promise<void>, mudou: string) {
  const ctx = await contextoDoPerfil(browser, info);
  try {
    const ap = await ctx.newPage();
    await entrar(ap, email, { exato: true, aguardarSaida: true });
    await abrir(ap);
    await expect(ap.getByTestId("aprovacao-mudancas")).toContainText(mudou);
    await aprovarPedido(ap, info);
    await expect(ap.getByTestId("aprovacao-badge")).toContainText("Alteração aprovada");
  } finally {
    await ctx.close();
  }
}

async function pedir(page: Page, mudou: string) {
  const caixa = page.getByTestId("aprovacao-alteracao");
  await expect(caixa).toContainText(mudou);
  await page.getByTestId("solicitar-alteracao").click();
  await expect(caixa).toContainText("Pedido enviado");
}

test("compra lançada: mudar a quantidade pede a aprovação da alteração e grava depois de aprovada", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.medio);
  const { email, get, post, put, produto, emailAp } = await preparar(request, info, ["estoque.compras.ver"]);
  const forn = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Alteração", razao_social: "Fornecedor Alteração Ltda", documento: "04221987000125", email: "forn@nitrous.test" })).id as string;
  const sits = await get("/situacoes-compra");
  const compra = (await post("/compras-produtos", { fornecedor_id: forn, data_emissao: DIA, situacao_id: sits[0].id, itens: [{ item_id: produto, quantidade: "20", custo_unit: "10,00" }] })).id as string;
  await put(`/compras-produtos/${compra}/situacao`, { situacao_id: sits[2].id });
  await put("/config/alcada", { tipo: "compra", limite: "100,00", ativo: true });

  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto(`/estoque/compras-produtos/${compra}/editar`);
  await page.getByLabel("Quantidade de Arroz alteração").fill("15");
  await page.getByTestId("salvar-compra").click();
  await pedir(page, "itens");
  expect(Number((await get(`/compras-produtos/${compra}`)).itens[0].quantidade.replace(",", "."))).toBe(20);

  await aprovar(browser, info, emailAp, async (ap) => {
    await ap.goto(`/estoque/compras-produtos?compra=${compra}`); // o link do aviso: a lista filtra por período
  }, "quantidade 20 → 15");

  await page.getByTestId("salvar-compra").click();
  await expect.poll(async () => Number((await get(`/compras-produtos/${compra}`)).itens[0].quantidade.replace(",", "."))).toBe(15);
});

test("venda concretizada: trocar o cliente pede a aprovação da alteração e grava depois de aprovada", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.medio);
  const { email, get, post, put, produto, emailAp } = await preparar(request, info, ["vendas.vendas.ver"]);
  const cliente = async (nome: string, n: number) => (await post("/clientes", { tipo_pessoa: "PF", nome, email: `cliente${n}.alteracao@nitrous.test` })).id as string;
  const alfa = await cliente("Cliente Alfa", 1);
  const beta = await cliente("Cliente Beta", 2);
  const sits = (await get("/situacoes-pedido")) as { id: string; nome: string; etapa: string }[];
  const concretizada = sits.find((s) => s.etapa === "venda" && s.nome === "Concretizada")!.id;
  const venda = (await post("/vendas", { cliente_id: alfa, data: DIA, situacao_id: concretizada, itens: [{ item_id: produto, quantidade: "5" }], parcelas: [{ vencimento: DIA, valor: "100,00", forma_id: await formaDePagamento({ get }, "dinheiro") }] })).id as string;
  await put("/config/alcada", { tipo: "venda", limite: "70,00", ativo: true });

  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto(`/vendas/${venda}/editar`);
  await irAoPasso(page, 1);
  await page.getByRole("button", { name: "Alterar cliente" }).click();
  await escolherCliente(page, "Cliente Beta", /Cliente Beta/);
  await page.getByTestId("salvar-pedido").click();
  await pedir(page, "cliente");
  expect((await get(`/vendas/${venda}`)).cliente_id).toBe(alfa);

  await aprovar(browser, info, emailAp, async (ap) => {
    await ap.goto(`/vendas/${venda}`);
  }, "Cliente Alfa → Cliente Beta");

  await page.getByTestId("salvar-pedido").click();
  await expect.poll(async () => (await get(`/vendas/${venda}`)).cliente_id).toBe(beta);
});

test("muitas mudanças: quem aprova vê quantas são e a lista inteira, sem corte", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.medio);
  const api = await preparar(request, info, ["estoque.compras.ver", "mcp.aprovar", "mcp.aprovacoes.ver"]);
  const { get, post, put, emailAp } = api;
  const unidades = await get("/unidades");
  const tabela = (await get("/tabelas-preco"))[0].id as string;
  const lojas = await get("/lojas");
  const produtos = [api.produto];
  for (let i = 1; i <= 8; i++) {
    produtos.push((await post("/produtos", { nome: `Molho de tomate tradicional temperado ${i} de 340 g`, unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", precos: [{ tabela_id: tabela, valor: "20,00" }], lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] })).id as string);
  }
  const fornecedor = async (nome: string, documento: string, n: number) => (await post("/fornecedores", { tipo_pessoa: "PJ", nome, razao_social: `${nome} Ltda`, documento, email: `forn${n}.muitas@nitrous.test` })).id as string;
  const primeiro = await fornecedor("Atacadão do Vale", "04221987000125", 1);
  const segundo = await fornecedor("Distribuidora Serra Azul", "11444777000161", 2);
  const sits = await get("/situacoes-compra");
  const itens = (qtd: string) => produtos.map((item_id) => ({ item_id, quantidade: qtd, custo_unit: "10,00" }));
  const compra = (await post("/compras-produtos", { fornecedor_id: primeiro, data_emissao: DIA, situacao_id: sits[0].id, itens: itens("10") })).id as string;
  await put(`/compras-produtos/${compra}/situacao`, { situacao_id: sits[2].id });
  await put("/config/alcada", { tipo: "compra", limite: "100,00", ativo: true });
  const recusa = await request.put(`${base}/v1/compras-produtos/${compra}`, { headers: api.cabecalho, data: { fornecedor_id: segundo, data_emissao: DIA, situacao_id: sits[2].id, itens: itens("3") } });
  expect(recusa.status()).toBe(409);
  await post("/aprovacoes", { tipo: "compra", alvo_id: compra, alteracao: true });

  const ctx = await contextoDoPerfil(browser, info);
  try {
    const ap = await ctx.newPage();
    await entrar(ap, emailAp, { exato: true, aguardarSaida: true });
    // o fornecedor e as nove linhas
    for (const destino of [`/estoque/compras-produtos?compra=${compra}`, "/configuracoes/aprovacoes-mcp"]) {
      await ap.goto(destino);
      const lista = ap.getByTestId("aprovacao-mudancas").filter({ visible: true }).first();
      await expect(ap.getByTestId("aprovacao-mudancas-total").filter({ visible: true }).first()).toHaveText("10 alterações");
      await expect.poll(() => lista.evaluate((e) => e.scrollHeight - e.clientHeight)).toBeLessThanOrEqual(1);
    }
  } finally {
    await ctx.close();
  }
});
