import { expect, test, type Browser, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { fotografar } from "./helpers/capturas";
import { apiLogada, cadastrarEmpresa, emailsUnicos, entrar, SENHA } from "./helpers/empresa";
import { TEMAS, aplicarTema, verificaLayout } from "./helpers/layout";
import { contextoDoPerfil, type OpcoesContexto } from "./helpers/perfil";
import { hoje, somarDias } from "./datas";
import { abrirMaisDoCampo, ehCelular } from "./helpers/navegacao";
import { clienteDoPedido } from "./helpers/pedido-passos";

// Melhorias do dia do vendedor (VU-01/02/03/06/09/13/14/15/16/30/31): «Hoje» traz as atrasadas e faz o check-in ali mesmo, motivo sem
// pré-seleção, próxima visita com um toque, resumo da visita concluída, «Faltam R$ X», «Mais» com o dia primeiro, busca que explica o
// «Com estoque» e a visita que só vira «pedido» quando o pedido existe. A parte sem sinal precisa do build de produção (E2E_PWA_URL).

const PWA = process.env.E2E_PWA_URL;
const DIA = hoje(); // data-real: a rota e a meta são as do dia do servidor
const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-strip, .hj-acts .btn, .hj-feitas, .hj-nome, .sheet .btn, .rt-motivos button, .cp-mais-dia, .cp-mais-linha, .cp-mais-pe .seg button, .cp-busca-x" };
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");
const BASE = { lat: -12.9714, lng: -38.5014 };
const aoNorte = (m: number) => ({ latitude: BASE.lat + m / 111200, longitude: BASE.lng, accuracy: 12 });
const nomes = [`Mercearia Lua ${run}`, `Padaria Rio ${run}`, `Empório Mar ${run}`, `Armazém Céu ${run}`];
const distancias = [0, 700, 1500, 2200];
const esgotado = `Sabão Esgotado ${run}`;

async function contexto(browser: Browser, info: TestInfo, extra: OpcoesContexto = {}): Promise<BrowserContext> {
  const ctx = await contextoDoPerfil(browser, info, { baseURL: PWA, ...extra });
  await ctx.route("**/tile.openstreetmap.org/**", (r) => r.fulfill({ status: 200, contentType: "image/png", body: PNG }));
  return ctx;
}

/** Capturas para conferência (só com E2E_CV_FOTOS), nos dois temas. */
async function foto(page: Page, nome: string) {
  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await fotografar(page, `${nome}-${tema}`, test.info());
  }
  await aplicarTema(page, "light");
}

test.describe.serial("Modo vendedor › dia do vendedor (VU)", () => {
  let vend: BrowserContext;
  let ger: BrowserContext;
  let pv: Page;
  let pg: Page;
  let h: { Authorization: string };
  let hv: { Authorization: string };
  let vendedorId = "";
  let itemId = "";
  let clientes: string[] = [];

  const rotaDoVendedor = async () => {
    const r = await (await pg.request.get("/v1/campo/rota", { headers: hv })).json();
    return (r.dias[0].paradas as { cliente_id: string; em_andamento?: boolean; aguarda_pedido?: boolean; resultado?: string; visita_id?: string }[]);
  };
  const parada = (nome: string) => pv.getByTestId("hoje-parada").filter({ hasText: nome });

  test.beforeAll(async ({ browser }, info) => {
    ger = await contexto(browser, info);
    pg = await ger.newPage();
    const emails = emailsUnicos("vendia", info);
    await cadastrarEmpresa(pg, `Dia ${run} ${info.project.name}`, emails("admin"), { nome: "Admin Dia" });
    h = (await apiLogada(pg.request, emails("admin"))).cabecalho;
    const loja = (await (await pg.request.get("/v1/lojas", { headers: h })).json())[0].id as string;
    const permissoes = ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "cadastros.clientes.ver", "rotas.visitar", "agenda.ver", "agenda.editar"];
    const grupo = await (await pg.request.post("/v1/grupos-acesso", { headers: h, data: { nome: "Vendedor do dia", permissoes } })).json();
    const f = await pg.request.post("/v1/funcionarios", { headers: h, data: { nome: "Vitor Vendedor", email: emails("vend"), lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
    expect(f.ok(), await f.text()).toBeTruthy();
    vendedorId = (await f.json()).id as string;
    clientes = [];
    for (const [i, nome] of nomes.entries()) {
      const c = await pg.request.post("/v1/clientes", { headers: h, data: { tipo_pessoa: "PF", nome, vendedor_id: vendedorId, celular: "(75) 99999-0003", enderecos: [{ principal: true, logradouro: `Rua Dia ${i + 1}`, numero: String(10 * (i + 1)), bairro: "Centro", cidade: "Salvador", uf: "BA" }] } });
      expect(c.ok(), await c.text()).toBeTruthy();
      const id = (await c.json()).id as string;
      clientes.push(id);
      const p = aoNorte(distancias[i]!);
      expect((await pg.request.put(`/v1/rotas-visita/ancoras/${id}`, { headers: h, data: { lat: p.latitude, lng: p.longitude } })).ok()).toBeTruthy();
    }
    // o cliente 2 estava na rota de 3 dias atrás e não foi visitado: rola para hoje quando o roteiro é gerado (frequência cadastrada)
    const fr = await pg.request.put(`/v1/crm-campo/clientes/${clientes[2]}/frequencia`, { headers: h, data: { frequencia: "quinzenal" } });
    expect(fr.ok(), await fr.text()).toBeTruthy();
    for (const [data, paradas] of [[somarDias(DIA, -3), [2]], [DIA, [0, 1, 3]]] as const) {
      const r = await pg.request.post("/v1/rotas-visita", { headers: h, data: { vendedor_id: vendedorId, data, paradas: paradas.map((i) => ({ cliente_id: clientes[i] })) } });
      expect(r.ok(), await r.text()).toBeTruthy();
    }
    const meta = await pg.request.put(`/v1/crm-campo/metas/${vendedorId}`, { headers: h, data: { mes: DIA.slice(0, 7), valor: "9000,00" } });
    expect(meta.ok(), await meta.text()).toBeTruthy();
    const tabelas = (await (await pg.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; padrao: boolean }[];
    const precos = [{ tabela_id: tabelas.find((t) => t.padrao)!.id, valor: "10.00" }];
    const prod = await pg.request.post("/v1/produtos", { headers: h, data: { nome: `Café Dia ${run}`, custo: "6,00", precos, lojas: [{ loja_id: loja, atual: "50" }] } });
    expect(prod.ok(), await prod.text()).toBeTruthy();
    itemId = (await prod.json()).id as string;
    expect((await pg.request.post("/v1/produtos", { headers: h, data: { nome: esgotado, custo: "4,00", precos, lojas: [{ loja_id: loja, atual: "0" }] } })).ok()).toBeTruthy();

    vend = await contexto(browser, info, { geolocation: aoNorte(1500), permissions: ["geolocation"] });
    pv = await vend.newPage();
    await entrar(pv, emails("vend"));
    hv = (await apiLogada(pv.request, emails("vend"))).cabecalho;
    await pv.waitForURL(/\/(campo)?$/);
  });
  test.afterAll(async () => {
    await vend?.close();
    await ger?.close();
  });

  test("«Hoje», sem abrir «Minha rota», já traz a atrasada e quanto falta para a meta", async () => {
    await pv.goto("/campo/hoje");
    await expect(pv.getByTestId("hoje-parada")).toHaveCount(4); // VU-01
    await expect(parada(nomes[2]!)).toContainText("Atrasada 3 dias");
    await expect(pv.getByTestId("hoje-meta")).toContainText(/Faltam R\$\s9\.000,00 para a meta/); // VU-15
    if (test.info().project.use.hasTouch) await verificaLayout(pv, LAYOUT);
    await foto(pv, "01-hoje");
    // a linha da meta toma o lugar da contagem repetida; no celular a contagem fica sob a data e a meta tem linha própria (CEL-03)
    await expect(pv.getByTestId("hoje-progresso")).toHaveCount((await ehCelular(pv)) ? 1 : 0);
    await parada(nomes[2]!).getByTestId("hoje-parada-ficha").click(); // o nome abre a ficha do cliente
    await expect(pv.getByTestId("crm-360-checkin")).toBeVisible();
    await pv.keyboard.press("Escape");
    await expect(pv.getByTestId("crm-360-checkin")).toHaveCount(0);
  });

  test("um toque abre o check-in em «Hoje»: motivo obrigatório, próxima visita com um toque e a feita recolhida", async () => {
    await parada(nomes[2]!).getByTestId("hoje-parada-abrir").click(); // VU-02: 1 toque (antes: ir para «Minha rota» e tocar de novo)
    await expect(pv.getByTestId("campo-checkin")).toBeVisible();
    await expect(pv).toHaveURL(/\/campo\/hoje$/);
    await pv.getByTestId("campo-checkin-sem-pedido").click();
    const registrar = pv.getByTestId("campo-checkin-registrar");
    await expect(registrar).toBeDisabled(); // VU-03: nada marcado de saída
    await expect(pv.getByRole("button", { name: "Comprador ausente" })).toHaveAttribute("aria-pressed", "false");
    await pv.getByRole("button", { name: "Estoque cheio" }).click();
    await expect(registrar).toBeEnabled();
    await pv.getByTestId("campo-checkin-proxima-prazos").locator('[data-dias="14"]').click(); // VU-14: 1 toque
    await expect(pv.getByTestId("campo-checkin-proxima")).toHaveValue(somarDias(DIA, 14));
    await expect(pv.getByTestId("campo-checkin-proxima")).toBeHidden();
    await pv.getByTestId("campo-checkin-proxima-outra").click();
    await expect(pv.getByTestId("campo-checkin-proxima")).toBeVisible();
    if (test.info().project.use.hasTouch) await verificaLayout(pv, LAYOUT);
    const envio = pv.waitForRequest((r) => r.method() === "POST" && r.url().endsWith("/v1/campo/visitas"));
    await registrar.click();
    expect((await envio).postDataJSON()).toMatchObject({ resultado: "sem_pedido", motivo_sem_pedido: "Estoque cheio", proxima_visita: somarDias(DIA, 14) });
    // VU-31: a feita sai da frente e o próximo cliente sobe
    const feitas = pv.getByTestId("hoje-feitas");
    await expect(feitas).toContainText("1 visita feita");
    await expect(pv.getByTestId("hoje-paradas-feitas")).toBeHidden();
    await expect(pv.getByTestId("hoje-paradas").getByTestId("hoje-parada")).toHaveCount(3);
    await expect(parada(nomes[0]!)).toHaveAttribute("data-atual", "1");
    await foto(pv, "05-hoje-tarde");
    await feitas.click();
    await expect(pv.getByTestId("hoje-paradas-feitas").getByTestId("hoje-parada")).toContainText(nomes[2]!);
    await feitas.click();
    await expect(pv.getByTestId("hoje-paradas-feitas")).toBeHidden();
  });

  test("depois do check-out: «Visita concluída» com o resultado e a próxima parada", async () => {
    await vend.setGeolocation(aoNorte(0));
    await parada(nomes[0]!).getByTestId("hoje-parada-abrir").click();
    await expect(pv.getByTestId("campo-checkin-gps")).toHaveAttribute("data-estado", "dentro");
    await pv.getByTestId("campo-checkin-iniciar").click();
    await expect(parada(nomes[0]!)).toContainText("Em andamento");
    await parada(nomes[0]!).getByTestId("hoje-parada-abrir").click(); // «Continuar visita»
    await expect(pv).toHaveURL(/\/campo\/rota$/);
    await pv.getByTestId("campo-parada").filter({ hasText: nomes[0]! }).getByTestId("campo-parada-checkout").click();
    await pv.getByTestId("crm-vendeu").click();
    await pv.getByTestId("crm-proxima-prazos").locator('[data-dias="7"]').click();
    await expect(pv.getByTestId("crm-proxima")).toHaveValue(somarDias(DIA, 7));
    await foto(pv, "03-proxima-visita");
    await pv.getByTestId("crm-checkout-concluir").click();
    const fim = pv.getByTestId("visita-concluida");
    await expect(fim).toContainText(nomes[0]!);
    await expect(fim).toContainText("Vendeu");
    await expect(fim).toContainText("2 de 4");
    await expect(pv.getByTestId("visita-concluida-ir")).toHaveAttribute("href", /-12\.\d+/);
    if (test.info().project.use.hasTouch) await verificaLayout(pv, LAYOUT);
    await foto(pv, "04-visita-concluida");
    await pv.getByTestId("visita-concluida-voltar").click();
    await expect(fim).toHaveCount(0);
  });

  test("«Fazer pedido» no check-in: a visita só vira venda quando o pedido existe", async () => {
    await vend.setGeolocation(aoNorte(700));
    await pv.goto("/campo/hoje");
    await parada(nomes[1]!).getByTestId("hoje-parada-abrir").click();
    await pv.getByTestId("campo-checkin-pedido").click();
    await expect(pv).toHaveURL(/\/campo\/pedido$/);
    await expect(clienteDoPedido(pv)).toContainText(nomes[1]!);
    // desistiu (ainda não há pedido): a visita segue aberta, no aparelho e no servidor (VU-30)
    await pv.goto("/campo/hoje");
    await expect(parada(nomes[1]!)).toContainText("Em andamento");
    await expect(parada(nomes[1]!)).toHaveAttribute("data-feita", "0");
    await expect.poll(async () => (await rotaDoVendedor()).find((p) => p.cliente_id === clientes[1])?.aguarda_pedido, { timeout: 30_000 }).toBe(true);
    const pedido = await pg.request.post("/v1/orcamentos", { headers: hv, data: { cliente_id: clientes[1], vendedor_id: vendedorId, data: DIA, itens: [{ item_id: itemId, quantidade: "1" }] } });
    expect(pedido.ok(), await pedido.text()).toBeTruthy();
    await pv.reload();
    await expect(pv.getByTestId("hoje-feitas")).toContainText("3 visitas feitas");
    await pv.getByTestId("hoje-feitas").click();
    await expect(parada(nomes[1]!)).toHaveAttribute("data-feita", "1");
  });

  test("metas com «Faltam R$ X» e o «Mais» com o dia primeiro", async () => {
    await pv.goto("/campo/metas");
    const falta = pv.getByTestId("metas-falta");
    await expect(falta).toContainText("Faltam para a meta de vendas");
    await expect(falta).toContainText(/R\$\s9\.000,00/);
    await expect(pv.getByTestId("metas-por-dia")).toContainText(/Equivale a R\$\s[\d.,]+ por dia útil até|Não há mais dia útil/);
    await foto(pv, "06-metas");
    await pv.goto("/campo");
    await abrirMaisDoCampo(pv);
    await expect(pv.getByTestId("campo-hoje-link")).toContainText("4 visitas");
    await expect(pv.getByTestId("campo-minha-rota")).toBeVisible();
    await expect(pv.getByTestId("campo-metas-link")).toContainText(/Faltam R\$\s9\.000,00/);
    await expect(pv.getByTestId("campo-oportunidades-link")).toBeVisible();
    await expect(pv.getByTestId("campo-ao-cliente")).toBeVisible();
    if (test.info().project.use.hasTouch) await verificaLayout(pv, LAYOUT);
    await foto(pv, "07-mais");
    await pv.getByTestId("campo-metas-link").click(); // os mesmos links de antes
    await expect(pv).toHaveURL(/\/campo\/metas$/);
  });

  test("busca vazia com «Com estoque» ligado explica e mostra o que está sem estoque", async () => {
    await pg.goto("/campo");
    await pg.getByTestId("campo-com-estoque").click();
    await pg.getByRole("searchbox", { name: "Buscar produto" }).fill(esgotado);
    await expect(pg.getByText("Nenhum produto com estoque nesta busca")).toBeVisible();
    if (test.info().project.use.hasTouch) await verificaLayout(pg, LAYOUT); // VU-06: o «X» da busca com 44 px
    await pg.getByTestId("campo-ver-sem-estoque").click();
    await expect(pg.getByTestId("campo-com-estoque")).toHaveAttribute("aria-pressed", "false");
    await expect(pg.getByTestId("campo-resumo")).toContainText("1 resultado");
  });

  test("sem sinal: «Hoje» abre com a meta guardada e o check-in ali mesmo fica na fila", async () => {
    test.skip(!PWA, "precisa do build de produção (E2E_PWA_URL)");
    await vend.setGeolocation(aoNorte(2200));
    await pv.goto("/campo/hoje");
    await expect(pv.getByTestId("hoje-paradas").getByTestId("hoje-parada")).toHaveCount(1); // as 3 feitas ficam recolhidas
    await expect(pv.getByTestId("hoje-meta")).toBeVisible();
    await vend.setOffline(true);
    await pv.reload();
    await expect(pv.getByTestId("hoje-offline")).toContainText("Sem conexão");
    await expect(pv.getByTestId("hoje-meta")).toContainText(/Faltam R\$\s9\.000,00/);
    await parada(nomes[3]!).getByTestId("hoje-parada-abrir").click();
    await pv.getByTestId("campo-checkin-sem-pedido").click();
    await pv.getByRole("button", { name: "Preço" }).click();
    await pv.getByTestId("campo-checkin-proxima-prazos").locator('[data-dias="30"]').click();
    await pv.getByTestId("campo-checkin-registrar").click();
    await expect(pv.getByTestId("hoje-feitas")).toContainText("4 visitas feitas");
    await pv.getByTestId("hoje-feitas").click();
    await expect(parada(nomes[3]!)).toContainText("na fila");
    expect((await rotaDoVendedor()).find((p) => p.cliente_id === clientes[3])?.visita_id).toBeFalsy();
    await vend.setOffline(false);
    await expect.poll(async () => (await rotaDoVendedor()).find((p) => p.cliente_id === clientes[3])?.resultado, { timeout: 60_000 }).toBe("sem_pedido");
  });
});
