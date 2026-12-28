import { expect, request as playwrightRequest, test, type APIRequestContext, type BrowserContext, type Locator, type Page, type TestInfo } from "@playwright/test";
import { semRolagemLateral, verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { cartaoRascunho, clienteDoCache, escolherClienteCelular, folhaCliente, guardado, irDentroDoApp, linhaCat, noCelular, rodapeDoPedido } from "./helpers/pedido-passos";
import { entrar, emailsUnicos, cadastrarEmpresa, apiLogada, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { gtin } from "./helpers/leitor";
import { hoje, somarDias } from "./datas";
import { abaDoCampo, abrirMaisDoCampo, abrirPedidoDoCampo } from "./helpers/navegacao";

// VU-21, VU-18 e VU-11: «Repetir o último pedido», «Repetir» e «Pôr N» na ficha do cliente e as três opções do pedido vazio.
// O que vem é o item e a quantidade; preço, saldo e o que ainda se vende são os de hoje, e a tela diz o que mudou.

// data-real-arquivo: as compras e a rota são relativas a hoje (a ficha só olha os últimos 180 dias e a rota é a do dia); as asserções saem da mesma base
const PWA = process.env.E2E_PWA_URL;
const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-st, .cp-cta-pedido, .cp-op, .cp-rep-ac .btn, .cp-cd, .cp-stp button, .cp-ib-rm" };
const br = (iso: string) => iso.split("-").reverse().join("/");

type Api = Awaited<ReturnType<typeof apiLogada>>;

/** A empresa, o vendedor, os produtos, os clientes e as compras antigas; depois delas os preços mudam e dois produtos saem de linha. */
async function preparar(page: Page, request: APIRequestContext, info: TestInfo, prefixo: string) {
  const emails = emailsUnicos(prefixo, info);
  await cadastrarEmpresa(page, `Repetir ${prefixo} ${run} ${info.project.name}`, emails("admin"), { nome: "Admin Repetir" });
  const api: Api = await apiLogada(request, emails("admin"), { verificarGet: true });
  const loja = (await api.get("/lojas"))[0].id as string;
  const tabela = ((await api.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const dados = (nome: string, valor: string, extra: Record<string, unknown> = {}) => ({ nome, custo: "1,00", precos: [{ tabela_id: tabela, valor }], lojas: [{ loja_id: loja, atual: "500" }], ...extra });
  const produto = async (nome: string, valor: string) => (await api.post("/produtos", dados(nome, valor))).id as string;

  const nomes = {
    arroz: `Arroz Rep ${run}`, feijao: `Feijao Rep ${run}`, sal: `Sal Rep ${run}`, oleo: `Oleo Rep ${run}`,
    longo: `Biscoito recheado sabor chocolate com avelã embalagem econômica família ${run}`,
    baseA: `Farinha Rep ${run}`, baseB: `Acucar Rep ${run}`, fim: `Vinagre Rep ${run}`,
  };
  const id = {} as Record<keyof typeof nomes, string>;
  const precos = { arroz: "10.00", feijao: "20.00", sal: "5.00", oleo: "6.00", longo: "7.50", baseA: "4.00", baseB: "3.00", fim: "2.00" } as const;
  for (const k of Object.keys(nomes) as (keyof typeof nomes)[]) id[k] = await produto(nomes[k], precos[k]);
  const muitos: { id: string; nome: string }[] = [];
  for (let i = 1; i <= 30; i++) {
    const nome = `Mercadoria de nome bem comprido para conferir a quebra de linha numero ${String(i).padStart(2, "0")} ${run}`;
    muitos.push({ id: await produto(nome, "2.00"), nome });
  }

  const grupo = await api.post("/grupos-acesso", { nome: "Vendedor Repetir", permissoes: ["rotas.visitar", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "cadastros.clientes.ver"] });
  const vendedor = (await api.post("/funcionarios", { nome: "Rita Repete", email: emails("vend"), lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } })).id as string;

  const clientes = {
    toques: `Toques Rep ${run}`, novo: `Novato Rep ${run}`, compra: `Mercadinho Rep ${run}`, outro: `Padaria Rep ${run}`,
    zero: `Emporio Rep ${run}`, grande: `Atacarejo e Distribuidora de Secos e Molhados Irmaos Sobrinhos ${run}`,
  };
  const cli = {} as Record<keyof typeof clientes, string>;
  for (const k of Object.keys(clientes) as (keyof typeof clientes)[]) cli[k] = (await api.post("/clientes", { tipo_pessoa: "PF", nome: clientes[k], vendedor_id: vendedor })).id;
  const vende = (cliente: string, dias: number, itens: [string, string][]) => api.post("/vendas", { cliente_id: cliente, vendedor_id: vendedor, data: somarDias(hoje(), -dias), itens: itens.map(([item_id, quantidade]) => ({ item_id, quantidade })) });
  await vende(cli.toques, 8, [[id.baseA, "10"], [id.baseB, "20"]]);
  await vende(cli.compra, 30, [[id.arroz, "2"], [id.oleo, "4"]]);
  await vende(cli.compra, 20, [[id.oleo, "2"], [id.feijao, "1"]]);
  await vende(cli.compra, 10, [[id.arroz, "2"], [id.feijao, "3"], [id.sal, "1"], [id.longo, "4"]]);
  await vende(cli.outro, 9, [[id.baseA, "1"]]);
  await vende(cli.zero, 9, [[id.fim, "6"]]);
  await vende(cli.grande, 9, muitos.map((m) => [m.id, "2"] as [string, string]));
  await api.post("/rotas-visita", { vendedor_id: vendedor, data: hoje(), nome: "Centro", paradas: [{ cliente_id: cli.compra }, { cliente_id: cli.outro }, { cliente_id: cli.zero }] });

  // depois das compras: o arroz e oito mercadorias sobem; o sal e o vinagre saem de linha
  await api.put(`/produtos/${id.arroz}`, dados(nomes.arroz, "12.00"));
  for (const m of muitos.slice(0, 8)) await api.put(`/produtos/${m.id}`, dados(m.nome, "2.50"));
  await api.put(`/produtos/${id.sal}`, dados(nomes.sal, "5.00", { ativo: false }));
  await api.put(`/produtos/${id.fim}`, dados(nomes.fim, "2.00", { ativo: false }));
  return { emails, nomes, clientes, muitos };
}

/** Começa um pedido do zero (descarta o que houver). */
async function pedidoVazio(p: Page) {
  if (noCelular(p)) {
    // no celular (CEL-05) o descarte fica na folha dos itens, e o pedido começa pela etapa do cliente
    await p.goto("/campo/pedido?passo=cliente");
    await expect(p.getByRole("textbox", { name: "Buscar cliente por nome, CNPJ ou telefone" })).toBeVisible();
    await verItens(p);
    const botao = folhaDosItens(p).locator(".cp-descartar");
    await botao.waitFor({ timeout: 2_000 }).catch(() => undefined);
    if (await botao.count()) {
      await botao.click();
      await p.getByRole("dialog", { name: "Descartar o pedido?" }).getByRole("button", { name: "Descartar", exact: true }).click();
      await expect(folhaDosItens(p)).toHaveCount(0);
    } else await fecharItens(p);
    return;
  }
  await p.goto("/campo/pedido");
  await expect(p.getByTestId("campo-cliente-card")).toBeVisible();
  const descartar = p.locator(".cp-descartar");
  // o rascunho é lido do aparelho depois de a tela abrir: espera um instante por ele antes de decidir que não há
  await descartar.and(p.locator(":enabled")).waitFor({ timeout: 2_000 }).catch(() => undefined);
  if (await descartar.isEnabled()) {
    await descartar.click();
    await p.getByRole("dialog").getByRole("button", { name: "Descartar", exact: true }).click();
    await expect(descartar).toBeDisabled();
  }
}

async function escolherCliente(p: Page, nome: string) {
  if (noCelular(p)) {
    await p.goto("/campo/pedido?passo=cliente");
    await escolherClienteCelular(p, nome);
    return;
  }
  await p.getByTestId("campo-cliente-card").click();
  await folhaCliente(p).getByPlaceholder("Nome, CNPJ ou telefone").fill(nome);
  await folhaCliente(p).getByRole("option", { name: new RegExp(nome) }).click();
  await p.getByTestId("campo-cliente-usar").click();
  await expect(folhaCliente(p)).toHaveCount(0);
}

async function abrirFicha(p: Page, nome: string): Promise<Locator> {
  await p.goto("/campo/rota");
  await p.getByTestId("campo-parada").filter({ hasText: nome }).getByTestId("campo-parada-360").click();
  const ficha = p.getByTestId("crm-360");
  await expect(ficha).toBeVisible();
  return ficha;
}

/** Onde estão as linhas do pedido: no computador e no tablet, a própria tela; no celular (CEL-05), a folha dos itens. */
const area = (p: Page) => (noCelular(p) ? folhaDosItens(p) : p.getByTestId("campo-pedido"));
const folhaDosItens = (p: Page) => p.getByRole("dialog", { name: "Itens do pedido" });
/** A etapa em que o celular mostra o aviso e as sugestões (a folha dos itens os repete por cima). */
const etapa = (p: Page) => (noCelular(p) ? p.locator(".cc-pagamento") : p.locator("body"));
const avisoRepeticao = (p: Page) => etapa(p).getByTestId("campo-repeticao");
const comecoDoPedido = (p: Page) => etapa(p).getByTestId("campo-comeco");
const clienteNaTela = (p: Page) => (noCelular(p) ? p.locator(".cc-pagamento [data-testid=campo-cliente-ficha]") : p.getByTestId("campo-cliente-card"));
const quantidade = (p: Page, produto: string) => area(p).getByRole("group", { name: `Quantidade de ${produto}` }).locator("b");
const linhas = (p: Page) => area(p).getByTestId("campo-linha");

/** No celular, abre a folha dos itens pelo carrinho do topo (se já não estiver aberta); nas outras telas não há o que abrir. */
async function verItens(p: Page) {
  if (!noCelular(p)) return;
  if (!(await folhaDosItens(p).isVisible())) await p.getByRole("button", { name: /^Itens do pedido/ }).first().click();
  await expect(folhaDosItens(p)).toBeVisible();
}

async function fecharItens(p: Page) {
  if (!noCelular(p)) return;
  await folhaDosItens(p).getByRole("button", { name: "Fechar", exact: true }).click();
  await expect(folhaDosItens(p)).toHaveCount(0);
}

test.describe.serial("Modo vendedor: repetir o pedido", () => {
  let ctx: BrowserContext;
  let page: Page;
  let toque = false;
  let d: Awaited<ReturnType<typeof preparar>>;

  test.beforeAll(async ({ browser }, info) => {
    test.setTimeout(TEMPO.fluxoMuitoLongo);
    toque = perfil(info).toque;
    ctx = await contextoDoPerfil(browser, info, { permissions: ["geolocation"], geolocation: { latitude: -12.97, longitude: -38.5 } });
    page = await ctx.newPage();
    d = await preparar(page, page.request, info, "rep");
    await ctx.clearCookies();
    await entrar(page, d.emails("vend"), { aguardarSaida: true });
  });

  test.afterAll(async () => {
    await ctx?.close();
  });

  test("o pedido repetido custa 1 toque; o mesmo pedido pelo catálogo custa mais de dez", async ({}, info) => {
    let toques = 0;
    const tocar = async (l: Locator) => { await l.click(); toques++; };

    // antes: catálogo, produto a produto, com os atalhos de quantidade da folha
    await pedidoVazio(page);
    await escolherCliente(page, d.clientes.toques);
    await tocar(page.getByTestId("campo-comeco-catalogo"));
    await expect(page.getByTestId("campo-catalogo")).toBeVisible();
    for (const [produto, atalhos] of [[d.nomes.baseA, ["Mais 5"]], [d.nomes.baseB, ["Mais 5", "Mais 10"]]] as const) {
      const linha = linhaCat(page, produto);
      const grupos = page.getByTestId("campo-grupo");
      await expect(linha.or(grupos.first()).first()).toBeVisible();
      if (!(await linha.isVisible())) await tocar(noCelular(page) ? grupos.first() : grupos.first().locator("button").first());
      await linha.scrollIntoViewIfNeeded();
      if (noCelular(page)) {
        // no celular não há atalho de quantidade (CEL-05): «Adicionar» e o «+» na própria linha
        await tocar(linha.getByRole("button", { name: `Adicionar ${produto}` }));
        for (let i = 1; i < (produto === d.nomes.baseA ? 10 : 20); i++) await tocar(linha.getByRole("button", { name: `Mais ${produto}` }));
        continue;
      }
      await tocar(linha.getByRole("button", { name: `Abrir ${produto}` }));
      const folha = page.getByRole("dialog");
      for (const a of atalhos) await tocar(folha.getByRole("button", { name: a, exact: true }));
      for (let i = 0; i < 4; i++) await tocar(folha.getByRole("button", { name: `Mais ${produto}` }));
      await tocar(page.getByTestId("campo-folha-adicionar"));
      await expect(folha).toHaveCount(0);
    }
    const antes = toques;
    await page.goto("/campo/pedido");
    await verItens(page);
    await expect(quantidade(page, d.nomes.baseA)).toHaveText("10");
    await expect(quantidade(page, d.nomes.baseB)).toHaveText("20");

    // depois: «Repetir o último pedido»
    await pedidoVazio(page);
    await escolherCliente(page, d.clientes.toques);
    toques = 0;
    await tocar(page.getByTestId("campo-repetir-ultimo"));
    await verItens(page);
    await expect(quantidade(page, d.nomes.baseA)).toHaveText("10");
    await expect(quantidade(page, d.nomes.baseB)).toHaveText("20");
    console.log(`[${info.project.name}] toques para repetir o pedido: antes=${antes} depois=${toques}`);
    expect(toques).toBe(1);
    expect(antes).toBeGreaterThan(10);
  });

  test("quem nunca comprou vê a sugestão e o catálogo, sem «Repetir»", async () => {
    await pedidoVazio(page);
    await verItens(page);
    await expect(page.getByText("Nenhum item no pedido")).toBeVisible(); // sem cliente, o de sempre
    await fecharItens(page);
    await escolherCliente(page, d.clientes.novo);
    const comeco = comecoDoPedido(page);
    await expect(comeco.getByTestId("campo-sugestao-link")).toBeVisible();
    await expect(comeco.getByTestId("campo-comeco-catalogo")).toBeVisible();
    await expect(page.getByTestId("campo-repetir-carregando")).toHaveCount(0);
    await expect(page.getByTestId("campo-repetir-ultimo")).toHaveCount(0);
    await expect(page.getByTestId("campo-repetir-sem-sinal")).toHaveCount(0);
  });

  test("repetir traz itens e quantidades com o preço de hoje, e diz o que ficou de fora e o que subiu", async () => {
    await pedidoVazio(page);
    await escolherCliente(page, d.clientes.compra);
    const botao = page.getByTestId("campo-repetir-ultimo");
    await expect(botao).toContainText("4 itens");
    await expect(botao).toContainText(br(somarDias(hoje(), -10)).slice(0, 5));
    await expect(comecoDoPedido(page).getByTestId("campo-sugestao-link")).toBeVisible();
    if (toque) await verificaLayout(page, LAYOUT);
    await botao.click();

    await expect(page).toHaveURL(/\/campo\/pedido$/);
    await verItens(page);
    await expect(linhas(page)).toHaveCount(3);
    await expect(quantidade(page, d.nomes.arroz)).toHaveText("2");
    await expect(quantidade(page, d.nomes.feijao)).toHaveText("3");
    await expect(quantidade(page, d.nomes.longo)).toHaveText("4");
    await expect(page.getByTestId("campo-total")).toHaveText(/R\$\s*114,00/); // 2×12 (hoje) + 3×20 + 4×7,50
    await fecharItens(page);
    const aviso = avisoRepeticao(page);
    await expect(aviso).toContainText("1 não foi incluído");
    await expect(aviso.getByTestId("repeticao-fora")).toContainText(d.nomes.sal);
    await expect(aviso.getByTestId("repeticao-fora")).toContainText("não incluído");
    await expect(aviso.getByTestId("repeticao-preco")).toContainText(d.nomes.arroz);
    await expect(aviso.getByTestId("repeticao-preco")).toContainText(/subiu de R\$\s*10,00 para R\$\s*12,00/);
    await semRolagemLateral(page);
    if (toque) await verificaLayout(page, LAYOUT);

    // o aviso fica até «Entendi», também depois de recarregar; o pedido fica
    await page.reload();
    await expect(avisoRepeticao(page)).toBeVisible();
    await avisoRepeticao(page).getByTestId("repeticao-entendi").click();
    await expect(page.getByTestId("campo-repeticao")).toHaveCount(0);
    // nada é enviado sozinho: o pagamento continua por escolher
    if (noCelular(page)) await expect(rodapeDoPedido(page).getByRole("button", { name: "Selecione o pagamento" })).toBeVisible();
    else await expect(page.getByTestId("campo-pagamento-card")).toContainText("Toque para selecionar");
    await verItens(page);
    await expect(linhas(page)).toHaveCount(3);
  });

  test("na ficha: «Pôr N» soma o que faltou, e «Repetir» de uma compra anterior junta linhas iguais", async () => {
    await pedidoVazio(page);
    const ficha = await abrirFicha(page, d.clientes.compra);
    const falta = ficha.locator("li").filter({ hasText: d.nomes.oleo });
    const por = falta.getByTestId("crm-por");
    await expect(por).toHaveText("Adicionar 3");
    await por.click();
    await expect(falta).toContainText("No pedido: 3");
    await expect(page.getByText(`Incluído no pedido: 3 de ${d.nomes.oleo}.`)).toBeVisible();
    await por.click();
    await expect(falta).toContainText("No pedido: 6");
    await expect(ficha.getByTestId("crm-ver-pedido")).toContainText("1 item");
    if (toque) await verificaLayout(page, { navegacao: ".modal .crm-acao, .modal .crm-ver-pedido", conteudo: ".modal" });

    await ficha.locator("li").filter({ hasText: br(somarDias(hoje(), -30)).slice(0, 5) }).getByTestId("crm-repetir").click();
    await expect(page).toHaveURL(/\/campo\/pedido$/);
    await verItens(page);
    await expect(quantidade(page, d.nomes.oleo)).toHaveText("10"); // 6 que já estavam + 4 daquela compra
    await expect(quantidade(page, d.nomes.arroz)).toHaveText("2");
    await expect(page.getByTestId("campo-total")).toHaveText(/R\$\s*84,00/);
    await expect(avisoRepeticao(page)).toContainText("Quantidades somadas ao que já estava no pedido");
    await expect(clienteNaTela(page)).toContainText(d.clientes.compra);
  });

  test("com pedido aberto de outro cliente, ele vai para os Rascunhos e nada se perde", async () => {
    // o pedido em andamento ficou do teste anterior, do cliente da compra
    const ficha = await abrirFicha(page, d.clientes.outro);
    await ficha.getByTestId("crm-repetir").first().click();
    await expect(page).toHaveURL(/\/campo\/pedido$/);
    await expect(clienteNaTela(page)).toContainText(d.clientes.outro);
    await verItens(page);
    await expect(linhas(page)).toHaveCount(1);
    await expect(avisoRepeticao(page)).toContainText(`O pedido de ${d.clientes.compra} foi salvo em Rascunhos`);
    await page.goto("/campo/rascunhos");
    await expect(cartaoRascunho(page, d.clientes.compra)).toBeVisible();
  });

  test("sem nada disponível a tela diz o porquê, não tira o pedido de outro cliente e os outros caminhos continuam", async () => {
    // há o pedido da padaria aberto: repetir o que não tem nada para vender não mexe nele
    const ficha = await abrirFicha(page, d.clientes.zero);
    await ficha.getByTestId("crm-repetir").first().click();
    await expect(page.getByText(/Nada daquela compra pode ser vendido hoje/)).toBeVisible();
    await page.goto("/campo/pedido");
    await expect(clienteNaTela(page)).toContainText(d.clientes.outro);
    await verItens(page);
    await expect(linhas(page)).toHaveCount(1);


    await pedidoVazio(page);
    await escolherCliente(page, d.clientes.zero);
    await page.getByTestId("campo-repetir-ultimo").click();
    const aviso = avisoRepeticao(page);
    await expect(aviso).toContainText("pode ser vendido hoje");
    await expect(aviso.getByTestId("repeticao-fora")).toContainText(d.nomes.fim);
    await verItens(page);
    await expect(linhas(page)).toHaveCount(0);
    await fecharItens(page);
    await expect(comecoDoPedido(page).getByTestId("campo-comeco-catalogo")).toBeVisible();
    if (toque) await verificaLayout(page, LAYOUT);
  });

  test("30 itens de nome comprido: tudo entra, o aviso se resume e nada estoura a tela", async () => {
    await pedidoVazio(page);
    await escolherCliente(page, d.clientes.grande);
    await expect(page.getByTestId("campo-repetir-ultimo")).toContainText("30 itens");
    await semRolagemLateral(page);
    await page.getByTestId("campo-repetir-ultimo").click();
    await verItens(page);
    await expect(linhas(page)).toHaveCount(30);
    await semRolagemLateral(page);
    await fecharItens(page);
    const aviso = avisoRepeticao(page);
    await expect(aviso.getByTestId("repeticao-preco")).toHaveCount(5);
    await aviso.getByTestId("repeticao-ver-todas").click();
    await expect(aviso.getByTestId("repeticao-preco")).toHaveCount(8);
    await semRolagemLateral(page);
    if (toque) await verificaLayout(page, LAYOUT);
  });
});

// Revisão do pacote: o repetido custa o mesmo que o digitado à mão (caixa, promoção, tabela do cliente, regra de preço), o pedido que
// muda enquanto «Repetir» carrega não é mexido, e a compra cancelada não é «o último pedido».
async function prepararPrecos(page: Page, request: APIRequestContext, info: TestInfo) {
  const emails = emailsUnicos("repprec", info);
  await cadastrarEmpresa(page, `Repetir precos ${run} ${info.project.name}`, emails("admin"), { nome: "Admin Repetir" });
  const api: Api = await apiLogada(request, emails("admin"), { verificarGet: true });
  const loja = (await api.get("/lojas"))[0].id as string;
  const padrao = ((await api.get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const vip = (await api.post("/tabelas-preco", { nome: "Cliente VIP", lucro_pct: "10", forma_utilizacao: "ilimitada", lojas: [loja] })).id as string;
  const atacado = (await api.post("/tabelas-preco", { nome: "Atacado por regras", lucro_pct: "10", forma_utilizacao: "regras", lojas: [loja] })).id as string;
  const nomes = { cafe: `Cafe Par ${run}`, leite: `Leite Par ${run}`, acucar: `Acucar Par ${run}`, oleo: `Oleo Par ${run}`, farinha: `Farinha Par ${run}`, feijao: `Feijao Par ${run}` };
  const precos = { cafe: ["10.00"], leite: ["15.00"], acucar: ["5.00"], oleo: ["8.00", "7.00"], farinha: ["6.00"], feijao: ["9.00", "", "12.00"] } as const;
  const id = {} as Record<keyof typeof nomes, string>;
  for (const k of Object.keys(nomes) as (keyof typeof nomes)[]) {
    const [p, v, a] = precos[k] as readonly string[];
    const tabelas = [{ tabela_id: padrao, valor: p }, ...(v ? [{ tabela_id: vip, valor: v }] : []), ...(a ? [{ tabela_id: atacado, valor: a }] : [])];
    id[k] = (await api.post("/produtos", { nome: nomes[k], custo: "1,00", precos: tabelas, lojas: [{ loja_id: loja, atual: "500" }] })).id;
  }
  const barras = gtin(`7895${String(Date.now()).slice(-8)}`);
  const caixa = ((await api.post(`/produtos/${id.leite}/embalagens`, { nome: "Caixa com 12", sigla: "CX", fator: "12", codigo_barras: barras, preco_venda: "100,00", uso: "ambos" })).embalagens as { id: string; sigla: string }[]).find((e) => e.sigla === "CX")!.id;
  const regra = (item_id: string, valor: string) => api.post(`/tabelas-preco/${atacado}/regras`, { escopo: "item", item_id, qtd_minima: "12", tipo_ajuste: "valor", valor });
  await regra(id.feijao, "8,00"); // já vale na compra: a linha dela guarda a tabela da regra

  const grupo = await api.post("/grupos-acesso", { nome: "Vendedor Precos", permissoes: ["rotas.visitar", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "cadastros.clientes.ver"] });
  const vendedor = (await api.post("/funcionarios", { nome: "Rita Preco", email: emails("vend"), lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } })).id as string;
  const clientes = { paridade: `Paridade Par ${run}`, corrida: `Corrida Par ${run}`, outro: `Outro Par ${run}`, anulado: `Anulado Par ${run}` };
  const cli = {} as Record<keyof typeof clientes, string>;
  for (const k of Object.keys(clientes) as (keyof typeof clientes)[]) cli[k] = (await api.post("/clientes", { tipo_pessoa: "PF", nome: clientes[k], vendedor_id: vendedor })).id;
  const vende = (cliente: string, dias: number, itens: Record<string, unknown>[]) => api.post("/vendas", { cliente_id: cliente, vendedor_id: vendedor, data: somarDias(hoje(), -dias), itens });
  await vende(cli.paridade, 9, [
    { item_id: id.cafe, quantidade: "3" }, { item_id: id.leite, embalagem_id: caixa, quantidade: "2" }, { item_id: id.acucar, quantidade: "2" },
    { item_id: id.oleo, quantidade: "2", tabela_id: vip }, { item_id: id.farinha, quantidade: "12" }, { item_id: id.feijao, quantidade: "12" },
  ]);
  await vende(cli.corrida, 9, [{ item_id: id.acucar, quantidade: "4" }]);
  await vende(cli.anulado, 20, [{ item_id: id.cafe, quantidade: "2" }]);
  const anulada = await vende(cli.anulado, 3, [{ item_id: id.cafe, quantidade: "99" }]);
  const situacao = await api.post("/situacoes-pedido/venda", { nome: "Anulada", cor: "vermelho", cancela: true });
  await api.put(`/vendas/${anulada.id}/situacao`, { situacao_id: situacao.id });
  await api.post("/rotas-visita", { vendedor_id: vendedor, data: hoje(), nome: "Centro", paradas: [{ cliente_id: cli.paridade }, { cliente_id: cli.corrida }, { cliente_id: cli.anulado }] });

  // depois das compras: uma regra por quantidade e uma promoção
  await regra(id.farinha, "5,00");
  await api.post("/promocoes", { nome: `Acucar ${run}`, tipo: "percentual", escopo: "item", valor: "10", alvos: [{ item_id: id.acucar }] });
  return { emails, nomes, clientes, barras };
}

test.describe.serial("Modo vendedor: repetir com os preços de hoje, como à mão", () => {
  let ctx: BrowserContext;
  let page: Page;
  let d: Awaited<ReturnType<typeof prepararPrecos>>;

  test.beforeAll(async ({ browser }, info) => {
    test.setTimeout(TEMPO.fluxoMuitoLongo);
    ctx = await contextoDoPerfil(browser, info, { permissions: ["geolocation"], geolocation: { latitude: -12.97, longitude: -38.5 } });
    page = await ctx.newPage();
    d = await prepararPrecos(page, page.request, info);
    await ctx.clearCookies();
    await entrar(page, d.emails("vend"), { aguardarSaida: true });
  });

  test.afterAll(async () => {
    await ctx?.close();
  });

  /** Abre o produto no catálogo e soma a quantidade dada (na tabela dada, se houver). */
  async function somar(produto: string, qtd: number, tabela?: string) {
    const linha = linhaCat(page, produto);
    await page.getByLabel("Buscar produto").fill(produto);
    await linha.getByRole("button", { name: `Abrir ${produto}` }).click();
    const folha = page.getByRole("dialog");
    if (tabela) await folha.getByTestId("campo-tabela").filter({ hasText: tabela }).click();
    let n = 1;
    // no celular não há atalho de quantidade na folha (CEL-05): só o «+»
    if (!noCelular(page)) for (; n + 10 <= qtd; n += 10) await folha.getByRole("button", { name: "Mais 10", exact: true }).click();
    for (; n < qtd; n++) await folha.getByRole("button", { name: `Mais ${produto}` }).click();
    await page.getByTestId("campo-folha-adicionar").click();
    await expect(folha).toHaveCount(0);
  }

  test("o repetido custa o mesmo que o digitado à mão: normal, caixa, promoção, tabela do cliente e regra", async () => {
    await pedidoVazio(page);
    await escolherCliente(page, d.clientes.paridade);
    await page.getByTestId("campo-comeco-catalogo").click();
    await expect(page.getByTestId("campo-catalogo")).toBeVisible();
    await somar(d.nomes.cafe, 3);
    await somar(d.nomes.acucar, 2);
    await somar(d.nomes.oleo, 2, "Cliente VIP");
    await somar(d.nomes.farinha, 12);
    await somar(d.nomes.feijao, 12);
    for (let i = 0; i < 2; i++) {
      await page.getByTestId("campo-leitor").click();
      await page.getByTestId("leitor-manual").fill(d.barras);
      await page.getByTestId("leitor-manual").press("Enter");
      // no modo simples a tela fecha ao ler; no contínuo, fecha-se à mão
      const leitor = page.getByTestId("leitor");
      await leitor.waitFor({ state: "detached", timeout: 3_000 }).catch(() => page.keyboard.press("Escape"));
      await expect(leitor).toHaveCount(0);
    }
    await page.goto("/campo/pedido");
    await verItens(page);
    await expect(linhas(page)).toHaveCount(6);
    // 3×10 + 2 caixas × 100 + 2×5 −10% + 2×7 (VIP) + 12×6 + 12×9
    const total = /R\$\s*433,00/;
    await expect(page.getByTestId("campo-total")).toHaveText(total);

    await pedidoVazio(page);
    await escolherCliente(page, d.clientes.paridade);
    await page.getByTestId("campo-repetir-ultimo").click();
    await verItens(page);
    await expect(linhas(page)).toHaveCount(6);
    await expect(page.getByTestId("campo-total")).toHaveText(total);
    await expect(quantidade(page, d.nomes.leite)).toHaveText("24");
  });

  /** Segura a resposta do catálogo que «Repetir» espera, até `soltar()`. */
  async function segurarCatalogo() {
    let soltar = () => {};
    const espera = new Promise<void>((r) => (soltar = r));
    let pedidos = 0;
    await page.route("**/v1/campo/catalogo?*ids=*", async (rota) => {
      pedidos++;
      await espera;
      await rota.continue();
    });
    return { soltar: () => soltar(), pedidos: () => pedidos };
  }

  /** Vai à rota e abre a ficha sem recarregar o aplicativo (o pedido à espera continua vivo). */
  async function fichaSemRecarregar(nome: string) {
    // no celular, o pedido e o catálogo com itens não têm a barra de baixo (CEL-05): navega por dentro do app
    if (noCelular(page)) await irDentroDoApp(page, "/campo/rota");
    else {
      await abrirMaisDoCampo(page);
      await page.getByTestId("campo-minha-rota").click();
    }
    await page.getByTestId("campo-parada").filter({ hasText: nome }).getByTestId("campo-parada-360").click();
    await expect(page.getByTestId("crm-360")).toBeVisible();
    return page.getByTestId("crm-360");
  }

  test("se o pedido muda enquanto «Repetir» carrega, nada é trocado e a tela diz", async () => {
    await pedidoVazio(page);
    await escolherCliente(page, d.clientes.outro);
    await page.getByTestId("campo-comeco-catalogo").click();
    await page.getByLabel("Buscar produto").fill(d.nomes.cafe);
    await page.getByRole("button", { name: `Adicionar ${d.nomes.cafe}` }).click();
    const preso = await segurarCatalogo();
    const ficha = await fichaSemRecarregar(d.clientes.corrida);
    await ficha.getByTestId("crm-repetir").first().click();
    await expect.poll(preso.pedidos).toBe(1);
    await page.keyboard.press("Escape");
    await expect(ficha).toHaveCount(0);
    await abaDoCampo(page, "/campo").click();
    await page.getByLabel("Buscar produto").fill(d.nomes.cafe);
    await linhaCat(page, d.nomes.cafe).getByRole("button", { name: `Mais ${d.nomes.cafe}` }).click();
    preso.soltar();
    await expect(page.getByText(/O pedido foi alterado durante a busca/)).toBeVisible();
    await abrirPedidoDoCampo(page);
    await expect(noCelular(page) ? folhaDosItens(page).locator(".cp-sub") : page.getByTestId("campo-cliente-card")).toContainText(d.clientes.outro);
    await expect(linhas(page)).toHaveCount(1);
    await expect(quantidade(page, d.nomes.cafe)).toHaveText("2");
    await page.unroute("**/v1/campo/catalogo?*ids=*");
  });

  test("tocar duas vezes, mesmo fechando e reabrindo a ficha, não soma duas vezes", async () => {
    await pedidoVazio(page);
    const preso = await segurarCatalogo();
    let ficha = await fichaSemRecarregar(d.clientes.corrida);
    await ficha.getByTestId("crm-repetir").first().click();
    await expect.poll(preso.pedidos).toBe(1);
    await page.keyboard.press("Escape");
    await expect(ficha).toHaveCount(0);
    await page.getByTestId("campo-parada").filter({ hasText: d.clientes.corrida }).getByTestId("campo-parada-360").click();
    ficha = page.getByTestId("crm-360");
    await ficha.getByTestId("crm-repetir").first().click();
    preso.soltar();
    await expect(page).toHaveURL(/\/campo\/pedido$/);
    await verItens(page);
    await expect(quantidade(page, d.nomes.acucar)).toHaveText("4");
    // o segundo toque nem chegou a pedir o catálogo: não há segunda resposta para somar depois
    expect(preso.pedidos()).toBe(1);
    await page.unroute("**/v1/campo/catalogo?*ids=*");
  });

  test("a compra cancelada não é oferecida: repete a anterior, pela data", async () => {
    await pedidoVazio(page);
    await escolherCliente(page, d.clientes.anulado);
    const botao = page.getByTestId("campo-repetir-ultimo");
    await expect(botao).toContainText(`Repetir pedido de ${br(somarDias(hoje(), -20)).slice(0, 5)}`);
    await botao.click();
    await verItens(page);
    await expect(quantidade(page, d.nomes.cafe)).toHaveText("2");
  });
});

test.describe.serial("Modo vendedor: repetir sem sinal", () => {
  test.skip(!PWA, "defina E2E_PWA_URL (build de produção servido por vite preview)");
  let ctx: BrowserContext;
  let page: Page;
  let api: APIRequestContext;
  let d: Awaited<ReturnType<typeof preparar>>;

  test.beforeAll(async ({ browser }, info) => {
    test.setTimeout(TEMPO.fluxoMuitoLongo);
    ctx = await contextoDoPerfil(browser, info, { baseURL: PWA, permissions: ["geolocation"], geolocation: { latitude: -12.97, longitude: -38.5 } });
    page = await ctx.newPage();
    api = await playwrightRequest.newContext({ baseURL: PWA });
    d = await preparar(page, api, info, "repoff");
    await ctx.clearCookies();
    await entrar(page, d.emails("vend"), { aguardarSaida: true });
  });

  test.afterAll(async () => {
    await ctx?.close();
    await api?.dispose();
  });

  test("com a rota baixada o pedido se repete sem sinal; sem ela, a tela explica e sobram os outros caminhos", async () => {
    await page.goto("/campo");
    await expect(page.getByTestId("campo-catalogo")).toBeVisible();
    await expect.poll(async () => (await guardado(page, "catalogo")).length, { timeout: 60_000 }).toBeGreaterThanOrEqual(30);
    await expect.poll(async () => (await guardado(page, "clientes")).length, { timeout: 30_000 }).toBeGreaterThanOrEqual(6);
    await page.goto("/campo/rota");
    await expect(page.getByTestId("campo-parada")).toHaveCount(3);
    await expect.poll(async () => JSON.stringify(await guardado(page, "meta")), { timeout: 30_000 }).toContain("clientes_360");
    await page.goto("/campo/pedido");
    await ctx.setOffline(true);
    await page.reload();
    // no celular o pedido é tela de tarefa, sem o cabeçalho do catálogo: quem avisa é a faixa da fila
    await expect(page.getByTestId(noCelular(page) ? "campo-faixa-sem-sinal" : "campo-sem-sinal")).toContainText("Sem conexão");

    // cliente fora da rota: não há de onde tirar as compras
    await clienteDoCache(page, d.clientes.grande);
    await expect(page.getByTestId("campo-repetir-sem-sinal")).toContainText("Sem conexão");
    await expect(comecoDoPedido(page).getByTestId("campo-comeco-catalogo")).toBeVisible();

    // cliente da rota: a ficha veio junto, e o catálogo do aparelho dá o preço
    await clienteDoCache(page, d.clientes.compra);
    await page.getByTestId("campo-repetir-ultimo").click();
    await expect(avisoRepeticao(page).getByTestId("repeticao-fora")).toContainText(d.nomes.sal);
    await verItens(page);
    await expect(linhas(page)).toHaveCount(3);
    await expect(page.getByTestId("campo-total")).toHaveText(/R\$\s*114,00/);
    await ctx.setOffline(false);
  });
});
