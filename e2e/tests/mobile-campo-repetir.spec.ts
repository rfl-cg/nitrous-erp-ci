import { expect, request as playwrightRequest, test, type APIRequestContext, type BrowserContext, type Locator, type Page, type TestInfo } from "@playwright/test";
import { semRolagemLateral, verificaLayout } from "./helpers/layout";
import { perfil, contextoDoPerfil } from "./helpers/perfil";
import { cartaoRascunho, clienteDoCache, folhaCliente, guardado, linhaCat } from "./helpers/pedido-passos";
import { entrar, emailsUnicos, cadastrarEmpresa, apiLogada, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { hoje, somarDias } from "./datas";

// VU-21, VU-18 e VU-11: «Repetir o último pedido», «Repetir» e «Pôr N» na ficha do cliente e as três opções do pedido vazio.
// O que vem é o item e a quantidade; preço, saldo e o que ainda se vende são os de hoje, e a tela diz o que mudou.

// data-real-arquivo: as compras e a rota são relativas a hoje (a ficha só olha os últimos 180 dias e a rota é a do dia); as asserções saem da mesma base
const PWA = process.env.E2E_PWA_URL;
const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cp-st, .cp-cta-pedido, .cp-op, .cp-rep-ac .btn, .cp-cd, .cp-stp button, .cp-ib-rm" };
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

const quantidade = (p: Page, produto: string) => p.getByTestId("campo-pedido").getByRole("group", { name: `Quantidade de ${produto}` }).locator("b");
const linhas = (p: Page) => p.getByTestId("campo-pedido").getByTestId("campo-linha");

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
      if (!(await linha.isVisible())) await tocar(grupos.first().locator("button").first());
      await linha.scrollIntoViewIfNeeded();
      await tocar(linha.getByRole("button", { name: `Abrir ${produto}` }));
      const folha = page.getByRole("dialog");
      for (const a of atalhos) await tocar(folha.getByRole("button", { name: a, exact: true }));
      for (let i = 0; i < 4; i++) await tocar(folha.getByRole("button", { name: `Mais ${produto}` }));
      await tocar(page.getByTestId("campo-folha-adicionar"));
      await expect(folha).toHaveCount(0);
    }
    const antes = toques;
    await page.goto("/campo/pedido");
    await expect(quantidade(page, d.nomes.baseA)).toHaveText("10");
    await expect(quantidade(page, d.nomes.baseB)).toHaveText("20");

    // depois: «Repetir o último pedido»
    await pedidoVazio(page);
    await escolherCliente(page, d.clientes.toques);
    toques = 0;
    await tocar(page.getByTestId("campo-repetir-ultimo"));
    await expect(quantidade(page, d.nomes.baseA)).toHaveText("10");
    await expect(quantidade(page, d.nomes.baseB)).toHaveText("20");
    console.log(`[${info.project.name}] toques para repetir o pedido: antes=${antes} depois=${toques}`);
    expect(toques).toBe(1);
    expect(antes).toBeGreaterThan(10);
  });

  test("quem nunca comprou vê a sugestão e o catálogo, sem «Repetir»", async () => {
    await pedidoVazio(page);
    await expect(page.getByText("Nenhum item no pedido")).toBeVisible(); // sem cliente, o de sempre
    await escolherCliente(page, d.clientes.novo);
    const comeco = page.getByTestId("campo-comeco");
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
    await expect(page.getByTestId("campo-comeco").getByTestId("campo-sugestao-link")).toBeVisible();
    if (toque) await verificaLayout(page, LAYOUT);
    await botao.click();

    await expect(page).toHaveURL(/\/campo\/pedido$/);
    await expect(linhas(page)).toHaveCount(3);
    await expect(quantidade(page, d.nomes.arroz)).toHaveText("2");
    await expect(quantidade(page, d.nomes.feijao)).toHaveText("3");
    await expect(quantidade(page, d.nomes.longo)).toHaveText("4");
    await expect(page.getByTestId("campo-total")).toHaveText(/R\$\s*114,00/); // 2×12 (hoje) + 3×20 + 4×7,50
    const aviso = page.getByTestId("campo-repeticao");
    await expect(aviso).toContainText("1 ficou de fora");
    await expect(aviso.getByTestId("repeticao-fora")).toContainText(d.nomes.sal);
    await expect(aviso.getByTestId("repeticao-fora")).toContainText("não entrou");
    await expect(aviso.getByTestId("repeticao-preco")).toContainText(d.nomes.arroz);
    await expect(aviso.getByTestId("repeticao-preco")).toContainText(/subiu de R\$\s*10,00 para R\$\s*12,00/);
    await semRolagemLateral(page);
    if (toque) await verificaLayout(page, LAYOUT);

    // o aviso fica até «Entendi», também depois de recarregar; o pedido fica
    await page.reload();
    await expect(page.getByTestId("campo-repeticao")).toBeVisible();
    await page.getByTestId("repeticao-entendi").click();
    await expect(page.getByTestId("campo-repeticao")).toHaveCount(0);
    await expect(linhas(page)).toHaveCount(3);
    await expect(page.getByTestId("campo-pagamento-card")).toContainText("Toque para escolher"); // nada é enviado sozinho
  });

  test("na ficha: «Pôr N» soma o que faltou, e «Repetir» de uma compra anterior junta linhas iguais", async () => {
    await pedidoVazio(page);
    const ficha = await abrirFicha(page, d.clientes.compra);
    const falta = ficha.locator("li").filter({ hasText: d.nomes.oleo });
    const por = falta.getByTestId("crm-por");
    await expect(por).toHaveText("Pôr 3");
    await por.click();
    await expect(falta).toContainText("No pedido: 3");
    await expect(page.getByText(`Pus 3 de ${d.nomes.oleo} no pedido.`)).toBeVisible();
    await por.click();
    await expect(falta).toContainText("No pedido: 6");
    await expect(ficha.getByTestId("crm-ver-pedido")).toContainText("1 item");
    if (toque) await verificaLayout(page, { navegacao: ".modal .crm-acao, .modal .crm-ver-pedido", conteudo: ".modal" });

    await ficha.locator("li").filter({ hasText: br(somarDias(hoje(), -30)).slice(0, 5) }).getByTestId("crm-repetir").click();
    await expect(page).toHaveURL(/\/campo\/pedido$/);
    await expect(quantidade(page, d.nomes.oleo)).toHaveText("10"); // 6 que já estavam + 4 daquela compra
    await expect(quantidade(page, d.nomes.arroz)).toHaveText("2");
    await expect(page.getByTestId("campo-total")).toHaveText(/R\$\s*84,00/);
    await expect(page.getByTestId("campo-repeticao")).toContainText("Somei ao que já estava no pedido");
    await expect(page.getByTestId("campo-cliente-card")).toContainText(d.clientes.compra);
  });

  test("com pedido aberto de outro cliente, ele vai para os Rascunhos e nada se perde", async () => {
    // o pedido em andamento ficou do teste anterior, do cliente da compra
    const ficha = await abrirFicha(page, d.clientes.outro);
    await ficha.getByTestId("crm-repetir").first().click();
    await expect(page).toHaveURL(/\/campo\/pedido$/);
    await expect(page.getByTestId("campo-cliente-card")).toContainText(d.clientes.outro);
    await expect(linhas(page)).toHaveCount(1);
    await expect(page.getByTestId("campo-repeticao")).toContainText(`O pedido de ${d.clientes.compra} ficou guardado em Rascunhos`);
    await page.goto("/campo/rascunhos");
    await expect(cartaoRascunho(page, d.clientes.compra)).toBeVisible();
  });

  test("sem nada disponível a tela diz o porquê, não tira o pedido de outro cliente e os outros caminhos continuam", async () => {
    // há o pedido da padaria aberto: repetir o que não tem nada para vender não mexe nele
    const ficha = await abrirFicha(page, d.clientes.zero);
    await ficha.getByTestId("crm-repetir").first().click();
    await expect(page.getByText(/Nada daquela compra pode ser vendido hoje/)).toBeVisible();
    await page.goto("/campo/pedido");
    await expect(page.getByTestId("campo-cliente-card")).toContainText(d.clientes.outro);
    await expect(linhas(page)).toHaveCount(1);


    await pedidoVazio(page);
    await escolherCliente(page, d.clientes.zero);
    await page.getByTestId("campo-repetir-ultimo").click();
    const aviso = page.getByTestId("campo-repeticao");
    await expect(aviso).toContainText("pode ser vendido hoje");
    await expect(aviso.getByTestId("repeticao-fora")).toContainText(d.nomes.fim);
    await expect(linhas(page)).toHaveCount(0);
    await expect(page.getByTestId("campo-comeco").getByTestId("campo-comeco-catalogo")).toBeVisible();
    if (toque) await verificaLayout(page, LAYOUT);
  });

  test("30 itens de nome comprido: tudo entra, o aviso se resume e nada estoura a tela", async () => {
    await pedidoVazio(page);
    await escolherCliente(page, d.clientes.grande);
    await expect(page.getByTestId("campo-repetir-ultimo")).toContainText("30 itens");
    await semRolagemLateral(page);
    await page.getByTestId("campo-repetir-ultimo").click();
    await expect(linhas(page)).toHaveCount(30);
    const aviso = page.getByTestId("campo-repeticao");
    await expect(aviso.getByTestId("repeticao-preco")).toHaveCount(5);
    await aviso.getByTestId("repeticao-ver-todas").click();
    await expect(aviso.getByTestId("repeticao-preco")).toHaveCount(8);
    await semRolagemLateral(page);
    if (toque) await verificaLayout(page, LAYOUT);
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
    await expect(page.getByTestId("campo-sem-sinal")).toContainText("Sem sinal");

    // cliente fora da rota: não há de onde tirar as compras
    await clienteDoCache(page, d.clientes.grande);
    await expect(page.getByTestId("campo-repetir-sem-sinal")).toContainText("Sem sinal");
    await expect(page.getByTestId("campo-comeco").getByTestId("campo-comeco-catalogo")).toBeVisible();

    // cliente da rota: a ficha veio junto, e o catálogo do aparelho dá o preço
    await clienteDoCache(page, d.clientes.compra);
    await page.getByTestId("campo-repetir-ultimo").click();
    await expect(linhas(page)).toHaveCount(3);
    await expect(page.getByTestId("campo-total")).toHaveText(/R\$\s*114,00/);
    await expect(page.getByTestId("campo-repeticao").getByTestId("repeticao-fora")).toContainText(d.nomes.sal);
    await ctx.setOffline(false);
  });
});
