import { expect, test, type Page } from "@playwright/test";
import { hoje, somarDias } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico, entrar, SENHA } from "./helpers/empresa";
import { adicionarAoPedido, botaoEnviar, escolherCliente, escolherClienteCelular, folhaCliente, montarPedido, noCelular, revisarCelular } from "./helpers/pedido-passos";
import { respostaProblema } from "./helpers/falhar-rota";
import { formaDePagamento } from "./helpers/financeiro-api";
import { ehCelular } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

// PRECO-76: o crédito mostrado ao montar o pedido conta a venda aprovada ainda sem financeiro (a conta do servidor); no celular, a
// folha de parcelas respeita o máximo do vendedor (D12) e a recusa do envio é avisada e levada à vista (D6). VENDA-77: a barra de
// crédito da ficha usa a mesma conta, e os atalhos de parcelas informam o máximo do vendedor. Dados inventados.

const PRODUTO = "Café Preço 76";
const CLIENTE = "Mercearia Limite 76";

async function preparar(page: Page, email: string, vendedor: string) {
  await cadastrarEmpresa(page, "Mercado Crédito 76", email, { nome: "Admin Crédito" });
  const { get, post, cabecalho } = await apiLogada(page.request, email);
  const loja = (await get("/lojas"))[0].id;
  const tabela = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const produto = (await post("/produtos", { nome: PRODUTO, custo: "5,00", precos: [{ tabela_id: tabela, valor: "100.00" }], lojas: [{ loja_id: loja, atual: "50" }] })).id;
  const cliente = (await post("/clientes", { tipo_pessoa: "PF", nome: CLIENTE, documento: "52998224725", limite_credito: "1000.00" })).id;
  // venda aprovada que baixa o estoque e ainda não lança financeiro: ocupa o limite sem ser conta em aberto
  const situacao = (await post("/situacoes-pedido/venda", { nome: "Aprovada a faturar", cor: "verde", lanca_estoque: true })).id;
  const boleto = await formaDePagamento({ get }, "boleto", "/formas-pagamento");
  const venda = await post("/vendas", {
    cliente_id: cliente,
    data: hoje(), // data-real: a venda é de hoje para o crédito comprometido valer como na operação
    situacao_id: situacao,
    itens: [{ item_id: produto, quantidade: "6", valor_unit: "100.00" }],
    parcelas: [{ vencimento: somarDias(hoje(), 30), valor: "600.00", forma_id: boleto }], // data-real: a parcela precisa vencer no futuro
  });
  const grupo = ((await get("/grupos-acesso")) as { id: string; nome: string }[]).find((g) => g.nome === "Vendedor")!.id;
  const funcionario = (await post("/funcionarios", { nome: "Vendedor Crédito", email: vendedor, lojas: [loja], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } })).id;
  const r = await page.request.put(`/v1/funcionarios/${funcionario}/regras-venda`, { headers: cabecalho, data: { max_parcelas: 2, formas: [], tabelas: [] } });
  expect(r.status()).toBe(200);
  return { venda: venda.id as string, cliente: cliente as string };
}

test("crédito do pedido conta a venda aprovada; no celular, parcelas no máximo do vendedor e recusa avisada", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("preco76", info);
  const vendedor = emailUnico("preco76-vend", info);
  const { venda, cliente } = await preparar(page, email, vendedor);
  const celular = noCelular(page);

  if (!celular) {
    await entrar(page, email, { aguardarSaida: true });
    await page.goto("/vendas/novo");
    await escolherCliente(page, CLIENTE);
    await expect(page.getByTestId("cliente-escolhido")).toContainText(/Crédito livre: R\$\s400,00/);
    // N2: editando essa venda, ela não conta duas vezes
    await page.goto(`/vendas/${venda}/editar`);
    await page.getByRole("button", { name: /Passo 1: Cliente/ }).click(); // a edição abre na revisão
    await expect(page.getByTestId("cliente-escolhido")).toContainText(/Crédito livre: R\$\s1\.000,00/);
  }
  if (!celular) {
    // VENDA-77: a venda aprovada ocupa o limite também na barra da ficha. No celular a ficha não é aberta: sem nada a esperar nela, a
    // troca de usuário logo depois disputaria o cookie com a renovação da sessão ainda em andamento
    await entrar(page, email, { aguardarSaida: true });
    await page.goto(`/cadastros/clientes/${cliente}`);
    await expect(page.getByTestId("barra-limite").locator("xpath=following-sibling::small[1]")).toContainText(/Em uso R\$\s600,00 de R\$\s1\.000,00/);
  }

  await entrar(page, vendedor, { aguardarSaida: true });
  await page.goto("/campo");
  await adicionarAoPedido(page, PRODUTO);
  if (!celular) {
    await page.goto("/campo/pedido");
    await page.getByTestId("campo-cliente-card").click();
    await folhaCliente(page).getByRole("option", { name: new RegExp(CLIENTE) }).click();
    await expect(folhaCliente(page).getByTestId("campo-cliente-ficha")).toContainText(/em uso R\$\s600,00 · disponível R\$\s400,00/);
    await page.keyboard.press("Escape");
    await page.getByTestId("campo-pagamento-card").click();
    const pag = page.getByRole("dialog", { name: "Forma e prazo de pagamento" });
    await expect(pag.getByRole("radiogroup", { name: "Forma de pagamento" }).getByRole("radio").first()).toBeVisible();
    if (await pag.getByTestId("campo-pag-forma-boleto").count()) await pag.getByTestId("campo-pag-forma-boleto").click();
    else {
      await pag.getByTestId("campo-pag-outra-forma").click();
      await page.getByRole("option", { name: /Boleto/ }).click();
    }
    await pag.getByTestId("campo-pag-quando-parcelado").click();
    await expect(page.getByTestId("campo-pag-limite")).toContainText("O máximo permitido é de 2 parcelas. Acima disso, é necessária a autorização do gerente.");
    return;
  }

  await page.goto("/campo/pedido?passo=cliente");
  await escolherClienteCelular(page, CLIENTE);
  await expect(page.locator(".cc-pagamento [data-testid=campo-cliente-ficha]")).toContainText(/em uso R\$\s600,00 · disponível R\$\s400,00/);

  // D12: a folha informa o máximo do vendedor e deixa escolher acima dele; quem autoriza é o código de gerente
  await page.getByTestId("campo-pag-forma-boleto").click();
  // VENDA-77: os atalhos de prazo informam o máximo antes de abrir a folha
  await expect(page.getByTestId("campo-pag-limite")).toContainText("O máximo permitido é de 2 parcelas");
  await page.getByTestId("campo-pag-alterar").click();
  const folha = page.getByRole("dialog", { name: "Parcelas do boleto" });
  await expect(folha.getByTestId("campo-parcelas-limite")).toContainText("O máximo permitido é de 2 parcelas. Acima disso, é necessária a autorização do gerente.");
  const qtd = folha.getByTestId("campo-parcelas-qtd");
  await qtd.fill("3");
  await expect(qtd).toHaveValue("3");
  await folha.getByTestId("campo-parcelas-confirmar").click();
  await expect(folha).toHaveCount(0);

  // D6: o servidor recusa o envio; quem tocou no rodapé é avisado e os pontos aparecem na tela
  await revisarCelular(page);
  await expect(page.getByTestId("campo-pontos")).toContainText("3 parcelas: o seu máximo é 2.");
  await expect(page.getByTestId("campo-codigo-gerente")).toBeVisible();
  await page.route(/\/v1\/(orcamentos|vendas)(\?.*)?$/, async (rota) => {
    if (rota.request().method() !== "POST") return rota.fallback();
    await rota.fulfill(respostaProblema(422, "Dados inválidos", { detail: "Revise o pedido.", errors: [{ location: "body.parcelas", message: "Pagamento recusado pelo sistema." }] }));
  });
  await page.getByTestId("campo-mais-opcoes").scrollIntoViewIfNeeded();
  await botaoEnviar(page).click();
  await expect(page.getByText("Pedido não enviado: confira os pontos indicados na revisão")).toBeVisible();
  await expect(page.getByTestId("campo-pontos")).toContainText("Pagamento recusado pelo sistema.");
  await expect(page.getByTestId("campo-pontos")).toBeInViewport();
});

test("ficha do produto mostra o preço da loja atual e o da tabela padrão", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("preco76-ficha", info);
  await cadastrarEmpresa(page, "Mercado Ficha 76", email, { nome: "Admin Ficha" });
  const { get, post } = await apiLogada(page.request, email);
  const loja = (await get("/lojas"))[0].id;
  const padrao = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  // preço próprio da loja: tabela de uso por regras, de uma loja só, com a regra geral de 0% na menor prioridade
  const balcao = (await post("/tabelas-preco", { nome: "Balcão 76", lucro_pct: "0", forma_utilizacao: "regras", lojas: [loja] })).id;
  await post(`/tabelas-preco/${balcao}/regras`, { escopo: "geral", tipo_ajuste: "percentual", valor: "0", prioridade: -1000 });
  const produto = (await post("/produtos", { nome: PRODUTO, custo: "5,00", lojas: [{ loja_id: loja }], precos: [{ tabela_id: padrao, valor: "100,00" }, { tabela_id: balcao, valor: "87,00" }] })).id;

  await entrar(page, email, { aguardarSaida: true });
  await page.goto(`/itens/produtos/${produto}`);
  const doPreco = page.getByTestId("ficha-preco-loja").or(page.locator(".it-ficha-bloco").filter({ hasText: "Preço na loja" }));
  await expect(doPreco).toContainText(/Preço na loja[^]*R\$\s87,00/);
  await expect(page.locator(".it-ficha-bloco, .stat").filter({ hasText: /R\$\s100,00/ }).first()).toBeVisible();
});

// Revisão do VENDA-77: limite cadastrado zero. Sem a política de venda que o aplique é «sem limite»; com ela, a ficha mostra R$ 0,00. A
// barra nunca divide por zero.
test("ficha do cliente com limite zero não mostra barra sem política e não divide por zero com ela", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("preco76-zero", info);
  await cadastrarEmpresa(page, "Mercado Limite Zero", email, { nome: "Admin Zero" });
  const { post } = await apiLogada(page.request, email);
  const cliente = (await post("/clientes", { tipo_pessoa: "PF", nome: CLIENTE, documento: "52998224725", limite_credito: "0.00" })).id;

  await entrar(page, email, { aguardarSaida: true });
  await page.goto(`/cadastros/clientes/${cliente}`);
  if (await ehCelular(page)) {
    await expect(page.getByText("Sem limite de crédito")).toBeVisible();
    return;
  }
  const kpi = page.locator(".ficha-card .kpis > div").filter({ hasText: "Limite de crédito" });
  await expect(kpi.locator("b")).toHaveText("Sem limite de crédito");
  await expect(page.getByTestId("barra-limite")).toHaveCount(0);

  // a política ativa é conferida no servidor (teste Go); aqui a ficha recebe o aviso dele de que o zero vale
  await page.route(new RegExp(`/v1/clientes/${cliente}$`), async (rota) => {
    if (rota.request().method() !== "GET") return rota.fallback();
    const resposta = await rota.fetch();
    await rota.fulfill({ response: resposta, json: { ...(await resposta.json()), limite_zero_vale: true } });
  });
  await page.reload();
  await expect(kpi.locator("b")).toHaveText(/R\$\s0,00/);
  await expect(kpi).toContainText(/Em uso R\$\s0,00 de R\$\s0,00/);
  await expect(page.getByTestId("barra-limite").locator("i")).toHaveAttribute("style", /width:\s*0%/);
});

// VALOR-78: o limite zero que vale aparece igual na venda, na revisão do pedido e no Cliente 360.
test("limite zero que vale aparece na venda, na revisão do pedido e no Cliente 360", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("valor78-zero", info);
  await cadastrarEmpresa(page, "Mercado Zero Telas", email, { nome: "Admin Telas" });
  const { get, post, cabecalho } = await apiLogada(page.request, email);
  const me = await (await page.request.get("/v1/auth/me", { headers: cabecalho })).json();
  const loja = (await get("/lojas"))[0].id;
  await post("/produtos", { nome: PRODUTO, custo: "5,00", valor_venda: "10,00", lojas: [{ loja_id: loja, atual: "50" }] });
  const cliente = (await post("/clientes", { tipo_pessoa: "PF", nome: CLIENTE, documento: "52998224725", limite_credito: "0.00", vendedor_id: me.funcionario_id })).id;
  // a rota é a do dia em que a tela abre; com a de amanhã também montada, a virada da meia-noite não a esvazia
  for (const dia of [hoje(), somarDias(hoje(), 1)]) await post("/rotas-visita", { vendedor_id: me.funcionario_id, data: dia, nome: "Centro", paradas: [{ cliente_id: cliente }] }); // data-real: a rota é a de hoje

  await entrar(page, email, { aguardarSaida: true });
  // a política ativa é conferida no servidor (teste Go); aqui as telas recebem as respostas dele para um limite zero que vale
  await page.route(new RegExp(`/v1/clientes/${cliente}$`), async (rota) => {
    if (rota.request().method() !== "GET") return rota.fallback();
    const resposta = await rota.fetch();
    await rota.fulfill({ response: resposta, json: { ...(await resposta.json()), limite_zero_vale: true } });
  });
  await page.route(new RegExp(`/v1/crm-campo/clientes/${cliente}/360`), async (rota) => {
    const resposta = await rota.fetch();
    const corpo = await resposta.json();
    await rota.fulfill({ response: resposta, json: { ...corpo, credito: { ...corpo.credito, limite: "0.00", disponivel: "0.00", uso_pct: null } } });
  });

  if (!noCelular(page)) {
    await page.goto("/vendas/novo");
    await escolherCliente(page, CLIENTE);
    await expect.soft(page.getByTestId("cliente-escolhido")).toContainText(/Crédito livre: R\$\s0,00/);
  }

  await page.goto("/campo/rota");
  await page.getByTestId("campo-parada").filter({ hasText: CLIENTE }).getByTestId("campo-parada-360").click();
  await expect.soft(page.getByTestId("crm-credito")).toContainText(/de R\$\s0,00 · em uso: R\$\s0,00/);

  await montarPedido(page, CLIENTE, PRODUTO);
  await expect.soft(page.getByTestId("campo-pontos")).toContainText(/Limite de crédito:\s*disponível R\$\s0,00 para um pedido de R\$\s10,00/);
});
