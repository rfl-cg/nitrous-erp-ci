import { expect, test, type Browser, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { apiLogada, cadastrarEmpresa, emailUnico, entrar, SENHA } from "./helpers/empresa";
import { contextoDoPerfil, type OpcoesContexto } from "./helpers/perfil";
import { hoje, somarDias } from "./datas";
import { clienteDoPedido, noCelular } from "./helpers/pedido-passos";

// CRM de campo, fase 2 (vender mais): a sugestão de pedido que preenche o carrinho do Modo vendedor, as metas e o ranking (o vendedor vê a
// própria comissão prevista e, dos colegas, só a posição e o percentual) e o painel do dia do supervisor em Vendas › CRM de campo.
// Os mapas são falsos (NITROUS_MAPAS_FAKE) e nenhuma peça vai ao OpenStreetMap. Sem asserção amarrada ao nome do perfil: só isMobile/largura.

// data-real-arquivo: as vendas, as metas do mês e a rota de hoje são relativas ao dia do servidor (preparo e asserção saem da mesma base)
const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-strip, .sg-chip, .sg-add, .sg-stp button, .sheet .btn" };
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");
const BASE = { lat: -12.9714, lng: -38.5014 };
const aoNorte = (m: number) => ({ latitude: BASE.lat + m / 111200, longitude: BASE.lng, accuracy: 12 });
const diaIso = (n: number) => somarDias(hoje(), n);
const mesAtual = () => hoje().slice(0, 7);

async function contexto(browser: Browser, info: TestInfo, extra: OpcoesContexto = {}): Promise<BrowserContext> {
  const ctx = await contextoDoPerfil(browser, info, extra);
  await ctx.route("**/tile.openstreetmap.org/**", (r) => r.fulfill({ status: 200, contentType: "image/png", body: PNG }));
  return ctx;
}

test.describe.serial("CRM de campo, fase 2", () => {
  let vend: BrowserContext;
  let ger: BrowserContext;
  let pv: Page;
  let pg: Page;
  let h: { Authorization: string };
  let vendedorId = "";
  let colegaId = "";
  let feijaoId = "";
  const cliente = `Mercearia Fase2 ${run}`;
  const arroz = `Arroz Fase2 ${run}`;
  const feijao = `Feijão Fase2 ${run}`;

  test.beforeAll(async ({ browser }, info) => {
    ger = await contexto(browser, info);
    pg = await ger.newPage();
    const emailAdmin = emailUnico("crm2.admin", info);
    await cadastrarEmpresa(pg, `CRM2 ${run} ${info.project.name}`, emailAdmin, { nome: "Admin CRM2" });
    const { cabecalho, post } = await apiLogada(pg.request, emailAdmin);
    h = cabecalho;
    const emailVend = emailUnico("crm2.vend", info);
    const loja = (await (await pg.request.get("/v1/lojas", { headers: h })).json())[0].id as string;
    const tabela = ((await (await pg.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    const itemArroz = (await post("/produtos", { nome: arroz, custo: "6,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: loja, atual: "50" }] })).id as string;
    const itemFeijao = feijaoId = (await post("/produtos", { nome: feijao, custo: "4,00", precos: [{ tabela_id: tabela, valor: "20.00" }], lojas: [{ loja_id: loja, atual: "50" }] })).id as string;
    const grupo = (await post("/grupos-acesso", { nome: "Vendedor CRM2", permissoes: ["rotas.visitar", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "cadastros.clientes.ver"] })).id as string;
    vendedorId = (await post("/funcionarios", { nome: "Vera Vendedora", email: emailVend, lojas: [loja], comissao_pct: "5", acesso: { permitir: true, grupo_id: grupo, senha: SENHA } })).id as string;
    colegaId = (await post("/funcionarios", { nome: "Caio Colega", email: emailUnico("crm2.colega", info), lojas: [loja], comissao_pct: "5", acesso: { permitir: true, grupo_id: grupo, senha: SENHA } })).id as string;
    const cli = (await post("/clientes", { tipo_pessoa: "PF", nome: cliente, vendedor_id: vendedorId, enderecos: [{ principal: true, logradouro: "Rua Fase 2", numero: "10", bairro: "Centro", cidade: "Salvador", uf: "BA" }] })).id as string;
    const cli2 = (await post("/clientes", { tipo_pessoa: "PF", nome: `Padaria Fase2 ${run}`, vendedor_id: colegaId })).id as string;
    const p = aoNorte(700);
    expect((await pg.request.put(`/v1/rotas-visita/ancoras/${cli}`, { headers: h, data: { lat: p.latitude, lng: p.longitude } })).ok()).toBeTruthy();
    // o cliente levava arroz e feijão a cada semana e no último pedido só o arroz
    const formas = (await (await pg.request.get("/v1/formas-pagamento", { headers: h })).json()) as { id: string }[];
    // duas unidades de cada item: arroz R$ 10,00 e feijão R$ 20,00; a parcela fecha com o total da venda (o serviço recusa soma diferente)
    const preco = new Map([[itemArroz, 10], [itemFeijao, 20]]);
    const venda = (data: string, itens: string[], vendedor: string, cl: string) => post("/vendas", { cliente_id: cl, vendedor_id: vendedor, data, itens: itens.map((i) => ({ item_id: i, quantidade: "2" })), parcelas: [{ vencimento: data, valor: `${itens.reduce((t, i) => t + 2 * preco.get(i)!, 0)},00`, forma_id: formas[0]!.id }] });
    await venda(diaIso(-20), [itemArroz, itemFeijao], vendedorId, cli);
    await venda(diaIso(-13), [itemArroz, itemFeijao], vendedorId, cli);
    await venda(diaIso(-6), [itemArroz], vendedorId, cli);
    // A venda de hoje conta no painel sem reiniciar o ciclo semanal de arroz do cliente da rota.
    const avulso = (await post("/clientes", { tipo_pessoa: "PF", nome: `Venda do dia ${run}`, vendedor_id: vendedorId })).id as string;
    await venda(hoje(), [itemArroz], vendedorId, avulso);
    await venda(hoje(), [itemArroz, itemFeijao], colegaId, cli2);
    // metas do mês: o gestor define; o vendedor e o colega aparecem no ranking
    for (const [id, valor] of [[vendedorId, "100,00"], [colegaId, "200,00"]] as const) {
      const m = await pg.request.put(`/v1/crm-campo/metas/${id}`, { headers: h, data: { mes: mesAtual(), valor, positivacao_pct: 50, mix_linhas: 1, clientes_novos: 1, bonus_meta: "20,00" } });
      expect(m.ok(), await m.text()).toBeTruthy();
    }
    const r2 = await pg.request.post("/v1/rotas-visita", { headers: h, data: { vendedor_id: vendedorId, data: hoje(), nome: "Centro", paradas: [{ cliente_id: cli }] } });
    expect(r2.ok(), await r2.text()).toBeTruthy();
    vend = await contexto(browser, info, { geolocation: aoNorte(700), permissions: ["geolocation"] });
    pv = await vend.newPage();
    await entrar(pv, emailVend);
    await pv.waitForURL(/\/(campo)?$/);
  });
  test.afterAll(async () => {
    await vend?.close();
    await ger?.close();
  });

  test("a sugestão de pedido preenche o carrinho do Modo vendedor com o que faltou", async () => {
    // campo-54: a sugestão mostra o «de/por» da promoção, como o catálogo
    const promo = await pg.request.post("/v1/promocoes", { headers: h, data: { nome: "Feira", tipo: "percentual", escopo: "item", valor: "10", prioridade: 1, alvos: [{ item_id: feijaoId }] } });
    expect(promo.ok(), await promo.text()).toBeTruthy();
    await pv.goto("/campo/rota");
    await pv.getByTestId("campo-parada").filter({ hasText: cliente }).getByTestId("campo-parada-360").click();
    await expect(pv.getByTestId("crm-360")).toBeVisible();
    await expect(pv.getByTestId("crm-360")).toContainText(/Última compra há \d+ dias · ciclo de compra: \d+ dias\./); // o ciclo leva a unidade
    await pv.getByTestId("crm-360-sugestao").click();
    await expect(pv.getByTestId("campo-sugestao")).toBeVisible();
    const itens = pv.getByTestId("sugestao-item");
    await expect(itens.filter({ hasText: feijao })).toHaveAttribute("data-origem", "faltou");
    await expect(itens.filter({ hasText: feijao })).toContainText("Item em falta");
    await expect(pv.getByTestId("sugestao-total")).not.toHaveText("R$ 0,00");
    await expect(itens.filter({ hasText: feijao }).getByTestId("campo-promo")).toContainText("Feira · 10%");
    await expect(itens.filter({ hasText: feijao }).getByTestId("campo-preco-de")).toBeVisible();
    await expect(pv.getByTestId("sugestao-total").getByTestId("campo-preco-de")).toBeVisible();
    // o filtro por origem
    await pv.getByTestId("sugestao-chip-faltou").click();
    await expect(itens).toHaveCount(1);
    await pv.getByTestId("sugestao-chip-todas").click();
    if (test.info().project.use.isMobile) await verificaLayout(pv, LAYOUT);
    // ajusta a quantidade do feijão e adiciona tudo de uma vez
    await itens.filter({ hasText: feijao }).getByRole("button", { name: `Mais ${feijao}` }).click();
    await pv.getByTestId("sugestao-adicionar").click();
    await expect(pv.getByTestId("campo-pedido")).toBeVisible();
    await expect(clienteDoPedido(pv)).toContainText(cliente);
    // no celular (CEL-05) as linhas do pedido ficam na folha dos itens, aberta pelo carrinho do topo
    if (noCelular(pv)) await pv.getByRole("button", { name: /^Itens do pedido/ }).first().click();
    await expect(pv.getByLabel("Linhas do pedido")).toContainText(feijao);
    await expect(pv.getByLabel("Linhas do pedido")).toContainText(arroz);
    await expect(pv.getByLabel("Linhas do pedido")).toContainText("Promoção Feira · 10%");
  });

  test("metas e ranking: o vendedor vê a própria comissão prevista e dos colegas só o percentual", async () => {
    await pv.goto("/campo/metas");
    await expect(pv.getByTestId("campo-metas")).toBeVisible();
    await expect(pv.locator(".mt-mes b")).toHaveText(/^\p{Lu}\p{Ll}+ · dia \d+ de \d+$/u, { useInnerText: true }); // só o mês com maiúscula
    await expect(pv.getByTestId("metas-minhas")).toContainText("Suas metas do mês");
    await expect(pv.getByTestId("metas-comissao")).toContainText("Comissão prevista");
    const linhas = pv.getByTestId("metas-linha");
    await expect(linhas).toHaveCount(2);
    await expect(linhas.filter({ hasText: "Você" })).toContainText("Vera Vendedora");
    const colega = linhas.filter({ hasText: "Caio Colega" });
    await expect(colega).toContainText("%");
    await expect(colega).not.toContainText("R$");
    await expect(pv.getByTestId("campo-metas")).not.toContainText("R$ 200,00");
    if (test.info().project.use.isMobile) await verificaLayout(pv, LAYOUT);
  });

  test("o supervisor define as metas e vê o ranking com a comissão prevista", async () => {
    await pg.goto("/vendas/crm-campo");
    await pg.getByRole("tab", { name: "Metas e ranking" }).click();
    await expect(pg.getByTestId("crm-metas")).toBeVisible();
    await expect(pg.getByTestId("metas-linha")).toHaveCount(2);
    await expect(pg.getByTestId("metas-equipe")).toContainText("Equipe");
    await pg.getByTestId("metas-linha").filter({ hasText: "Vera Vendedora" }).click();
    await expect(pg.getByTestId("metas-form")).toContainText("Metas de Vera Vendedora");
    await expect(pg.getByTestId("metas-valor")).toHaveValue("100,00");
    await pg.getByTestId("metas-valor").fill("150,00");
    await pg.getByTestId("metas-salvar").click();
    await expect(pg.getByText("Metas salvas")).toBeVisible();
    await expect.poll(async () => {
      const r = await (await pg.request.get(`/v1/crm-campo/metas/${vendedorId}?mes=${mesAtual()}`, { headers: h })).json();
      return r.valor;
    }).toBe("150.00");
    if (test.info().project.use.isMobile) await verificaLayout(pg, { navegacao: ".top, .gv" });
  });

  test("o painel do dia mostra o check-in no mapa e as visitas por vendedor", async () => {
    // o vendedor inicia a visita (check-in perto do cliente) e o supervisor a vê em andamento
    await pv.goto("/campo/rota");
    await pv.getByTestId("campo-parada").filter({ hasText: cliente }).getByTestId("campo-parada-checkin").click();
    await expect(pv.getByTestId("campo-checkin-gps")).toHaveAttribute("data-estado", "dentro");
    await pv.getByTestId("campo-checkin-iniciar").click();
    await pg.goto("/vendas/crm-campo");
    await pg.getByRole("tab", { name: "Painel do dia" }).click();
    await expect(pg.getByTestId("crm-painel")).toBeVisible();
    await expect(pg.getByTestId("painel-vendedor").filter({ hasText: "Vera Vendedora" })).toContainText(cliente);
    await expect(pg.getByTestId("painel-pedidos")).not.toHaveText("0");
    await expect(pg.getByTestId("painel-vendedores")).toBeVisible();
    await expect(pg.locator(".mapa")).toBeVisible();
    // o painel pela API traz o ponto do check-in e nenhum trajeto
    const r = await (await pg.request.get(`/v1/crm-campo/painel`, { headers: h })).json();
    expect(r.pontos.filter((x: { estado: string }) => x.estado === "em_andamento")).toHaveLength(1);
    expect(r.kpis.em_andamento).toBe(1);
    // o vendedor não abre o painel
    const proibido = await pv.request.get(`/v1/crm-campo/painel`);
    expect([401, 403]).toContain(proibido.status());
  });
});
