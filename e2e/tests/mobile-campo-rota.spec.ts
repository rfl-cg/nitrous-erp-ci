import { expect, test, type Browser, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { entrar, emailsUnicos, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { hoje, somarDias } from "./datas";
import { contextoDoPerfil, type OpcoesContexto } from "./helpers/perfil";
import { clienteDoPedido } from "./helpers/pedido-passos";

// LX-05: rotas de visita. O vendedor abre a rota de hoje no Modo vendedor e faz o check-in por GPS (geolocalização simulada), perto,
// longe (contestada, nunca bloqueada) e sem sinal (o check-in fica na fila e sobe sozinho). O gestor acompanha o dia, decide a
// visita contestada e monta uma rota. Nenhuma chamada vai ao OpenStreetMap: as peças do mapa são respondidas aqui e a API de teste
// usa mapas falsos (NITROUS_MAPAS_FAKE). A parte sem sinal precisa do build de produção (service worker): E2E_PWA_URL.

const PWA = process.env.E2E_PWA_URL;
const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-strip, .rt-acts .btn, .rt-seg button, .sheet .btn" };
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");

const BASE = { lat: -12.9714, lng: -38.5014 };
const aoNorte = (m: number) => ({ latitude: BASE.lat + m / 111200, longitude: BASE.lng, accuracy: 12 });

async function contexto(browser: Browser, info: TestInfo, extra: OpcoesContexto = {}): Promise<BrowserContext> {
  const ctx = await contextoDoPerfil(browser, info, { baseURL: PWA, ...extra });
  await ctx.route("**/tile.openstreetmap.org/**", (r) => r.fulfill({ status: 200, contentType: "image/png", body: PNG }));
  return ctx;
}

test.describe.serial("Rotas de visita (LX-05)", () => {
  let vend: BrowserContext;
  let ger: BrowserContext;
  let pv: Page;
  let pg: Page;
  let h: { Authorization: string };
  let loja = "";
  let clientes: string[] = [];
  const nomes = [`Mercearia São Jorge ${run}`, `Padaria Pão Quente ${run}`, `Empório da Praça ${run}`];
  let sufixo = "";
  let emails: ReturnType<typeof emailsUnicos>; // criado no beforeAll: o describe roda uma vez por arquivo e os perfis o compartilham
  let toque = false;

  const api = async <T,>(page: Page, caminho: string): Promise<T> => (await (await page.request.get(`/v1${caminho}`, { headers: h })).json()) as T;

  test.beforeAll(async ({ browser }, info) => {
    sufixo = info.project.name;
    toque = !!info.project.use.hasTouch;
    ger = await contexto(browser, info);
    pg = await ger.newPage();
    emails = emailsUnicos("rota", info);
    const emailAdmin = emails("admin");
    await cadastrarEmpresa(pg, `Rotas ${run} ${sufixo}`, emailAdmin, { nome: "Admin Rotas" });
    const login = await pg.request.post("/v1/auth/login", { data: { email: emailAdmin, senha: SENHA } });
    h = { Authorization: `Bearer ${(await login.json()).access_token}` };
    loja = (await (await pg.request.get("/v1/lojas", { headers: h })).json())[0].id;
    const grupo = await (await pg.request.post("/v1/grupos-acesso", { headers: h, data: { nome: "Vendedor de rota", permissoes: ["rotas.visitar", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "cadastros.clientes.ver"] } })).json();
    const f = await pg.request.post("/v1/funcionarios", { headers: h, data: { nome: "Vera Vendedora", email: emails("vend"), lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
    expect(f.ok(), await f.text()).toBeTruthy();
    const vendedorId = (await f.json()).id as string;
    // três clientes na carteira da Vera, com ponto no mapa: o 1º na origem, o 2º a 700 m e o 3º a 1,5 km
    clientes = [];
    for (const [i, nome] of nomes.entries()) {
      const c = await pg.request.post("/v1/clientes", { headers: h, data: { tipo_pessoa: "PF", nome, vendedor_id: vendedorId, celular: "(75) 99999-0001", enderecos: [{ principal: true, logradouro: `Rua Rota ${i + 1}`, numero: String(10 * (i + 1)), bairro: "Centro", cidade: "Salvador", uf: "BA" }] } });
      expect(c.ok(), await c.text()).toBeTruthy();
      const id = (await c.json()).id as string;
      clientes.push(id);
      const p = aoNorte([0, 700, 1500][i]!);
      const a = await pg.request.put(`/v1/rotas-visita/ancoras/${id}`, { headers: h, data: { lat: p.latitude, lng: p.longitude } });
      expect(a.ok(), await a.text()).toBeTruthy();
    }
    const r = await pg.request.post("/v1/rotas-visita", { headers: h, data: { vendedor_id: vendedorId, data: hoje(), nome: "Centro", paradas: clientes.map((cliente_id) => ({ cliente_id })) } });
    expect(r.ok(), await r.text()).toBeTruthy();
    vend = await contexto(browser, info, { geolocation: aoNorte(35), permissions: ["geolocation"] });
    pv = await vend.newPage();
    await entrar(pv, emails("vend"));
    await pv.waitForURL(/\/(campo)?$/);
  });
  test.afterAll(async () => {
    await vend?.close();
    await ger?.close();
  });

  test("a rota de hoje aparece no topo do catálogo e na tela Minha rota, com mapa e as paradas na ordem", async () => {
    await pv.goto("/campo");
    const cartao = pv.getByTestId("campo-cartao-rota");
    await expect(cartao).toContainText("Rota de hoje · 0 de 3");
    await expect(cartao).toContainText(nomes[0]!);
    await cartao.click();
    await expect(pv).toHaveURL(/\/campo\/rota$/);
    await expect(pv.getByRole("heading", { level: 1 })).toHaveText("Minha rota");
    const paradas = pv.getByTestId("campo-parada");
    await expect(paradas).toHaveCount(3);
    await expect(paradas.nth(0)).toContainText(nomes[0]!);
    await expect(paradas.nth(0)).toHaveAttribute("data-atual", "1");
    await expect(pv.getByTestId("campo-rota-progresso")).toContainText("0 de 3");
    await expect(pv.getByTestId("mapa")).toBeVisible();
    await expect(pv.getByText("© colaboradores do OpenStreetMap")).toBeVisible();
    await expect(paradas.nth(0).getByRole("link", { name: /Navegar até/ })).toBeVisible();
    await expect(paradas.nth(0).getByRole("link", { name: /Ligar para/ })).toBeVisible();
    if (toque) await verificaLayout(pv, LAYOUT);
    if (toque) await expect(pv.locator(".rt-lab .crm-dica")).not.toContainText("setas"); // no toque não há setas na tela
    await pv.getByTestId("campo-rota-aba-semana").click();
    await expect(pv.getByTestId("campo-rota-semana")).toContainText("3 visitas");
    await pv.getByTestId("campo-rota-aba-hoje").click();
  });

  test("check-in perto do cliente: visita normal, «sem pedido» com o motivo", async () => {
    await pv.goto("/campo/rota");
    await pv.getByTestId("campo-parada").nth(0).getByTestId("campo-parada-checkin").click();
    const gps = pv.getByTestId("campo-checkin-gps");
    await expect(gps).toHaveAttribute("data-estado", "dentro");
    await expect(gps).toContainText(/Você está a \d+ m do cliente/);
    await expect(gps).toContainText("dentro do raio de 150 m");
    await expect(pv.getByTestId("campo-checkin")).toContainText("Conferiu a gôndola e o estoque do cliente");
    await pv.getByTestId("campo-checkin-sem-pedido").click();
    await pv.getByRole("button", { name: "Estoque cheio" }).click();
    await pv.getByTestId("campo-checkin-registrar").click();
    const p0 = pv.getByTestId("campo-parada").nth(0);
    await expect(p0).toHaveAttribute("data-feita", "1");
    await expect(p0).toContainText("Visitado");
    await expect(pv.getByTestId("campo-parada").nth(1)).toHaveAttribute("data-atual", "1");
    // a visita chegou ao servidor, normal, uma vez só
    await expect.poll(async () => (await api<{ cumprimento: { visitadas: number; contestadas: number } }[]>(pg, `/rotas-visita?de=${hoje()}&ate=${hoje()}`))[0]?.cumprimento.visitadas, { timeout: 30_000 }).toBe(1);
    const lista = await api<{ cumprimento: { contestadas: number } }[]>(pg, `/rotas-visita?de=${hoje()}&ate=${hoje()}`);
    expect(lista[0]!.cumprimento.contestadas).toBe(0);
  });

  test("check-in longe: fica contestado (nunca bloqueado) e «Fazer pedido» abre o pedido do cliente", async () => {
    await vend.setGeolocation(aoNorte(700 + 820));
    await pv.goto("/campo/rota");
    await pv.getByTestId("campo-parada").nth(1).getByTestId("campo-parada-checkin").click();
    const gps = pv.getByTestId("campo-checkin-gps");
    await expect(gps).toHaveAttribute("data-estado", "fora_do_raio");
    await expect(gps).toContainText(/Você está a 8\d\d m do cliente/);
    await expect(gps).toContainText("contestada");
    await pv.getByTestId("campo-checkin-justificativa").fill("Atendi o cliente na feira, a duas quadras.");
    await pv.getByTestId("campo-checkin-pedido").click();
    await expect(pv).toHaveURL(/\/campo\/pedido$/);
    await expect(clienteDoPedido(pv)).toContainText(nomes[1]!);
    await expect.poll(async () => (await api<{ cumprimento: { contestadas: number } }[]>(pg, `/rotas-visita?de=${hoje()}&ate=${hoje()}`))[0]?.cumprimento.contestadas, { timeout: 30_000 }).toBe(1);
    await pv.goto("/campo/rota");
    const p1 = pv.getByTestId("campo-parada").nth(1);
    // VU-30: sem o pedido a visita não é venda: fica em andamento até o check-out
    await expect(p1).toContainText("Em andamento");
    await p1.getByTestId("campo-parada-checkout").click();
    await pv.getByTestId("crm-vendeu").click();
    await pv.getByTestId("crm-checkout-concluir").click();
    await pv.getByTestId("visita-concluida-voltar").click();
    await expect(p1).toHaveAttribute("data-feita", "1");
    await expect(p1).toContainText("Contestada");
  });

  test("sem sinal o check-in fica na fila e sobe sozinho quando o sinal volta", async () => {
    test.skip(!PWA, "precisa do build de produção (E2E_PWA_URL)");
    await vend.setGeolocation(aoNorte(1500 + 20));
    await pv.goto("/campo/rota");
    await expect(pv.getByTestId("campo-parada")).toHaveCount(3);
    await vend.setOffline(true);
    await pv.reload(); // a rota baixada de manhã continua no aparelho
    await expect(pv.getByTestId("campo-parada")).toHaveCount(3);
    await expect(pv.getByTestId("campo-rota-offline")).toContainText("Sem conexão");
    await pv.getByTestId("campo-parada").nth(2).getByTestId("campo-parada-checkin").click();
    await expect(pv.getByTestId("campo-checkin-gps")).toHaveAttribute("data-estado", "dentro");
    await pv.getByTestId("campo-checkin-sem-pedido").click();
    await pv.getByRole("button", { name: "Comprador ausente" }).click(); // VU-03: nenhum motivo vem marcado
    await pv.getByTestId("campo-checkin-registrar").click();
    const p2 = pv.getByTestId("campo-parada").nth(2);
    await expect(p2).toHaveAttribute("data-feita", "1");
    await expect(p2).toContainText("na fila para enviar");
    await expect(pv.getByTestId("campo-faixa-sem-sinal")).toContainText("1 check-in");
    await expect(pv.getByTestId("campo-faixa-sem-sinal")).toContainText("salvo neste aparelho. Ele é enviado automaticamente"); // um só: concordância no singular
    expect((await api<{ cumprimento: { visitadas: number } }[]>(pg, `/rotas-visita?de=${hoje()}&ate=${hoje()}`))[0]!.cumprimento.visitadas).toBe(2);
    await vend.setOffline(false);
    await expect.poll(async () => (await api<{ cumprimento: { visitadas: number } }[]>(pg, `/rotas-visita?de=${hoje()}&ate=${hoje()}`))[0]?.cumprimento.visitadas, { timeout: 60_000 }).toBe(3);
    await expect(pv.getByTestId("campo-rota-concluida")).toBeVisible({ timeout: 30_000 });
  });

  test("o gestor acompanha o dia e decide a visita contestada", async () => {
    await pg.goto("/vendas/rotas-visita");
    await expect(pg.getByRole("heading", { level: 1 })).toHaveText("Rotas de visita");
    const hojeTab = pg.getByTestId("rotas-hoje");
    await expect(hojeTab.getByTestId("rotas-kpi-visitas")).toContainText(PWA ? "3 de 3" : /\d de 3/);
    await expect(hojeTab.getByTestId("rotas-vendedor")).toContainText("Vera Vendedora");
    await expect(pg.getByTestId("rotas-detalhe")).toContainText(nomes[1]!);
    await expect(pg.getByTestId("rotas-detalhe")).toContainText(/Contestada: 8\d\d m do cliente/);
    await pg.getByRole("tab", { name: /Contestadas/ }).click();
    const card = pg.getByTestId("visita-contestada");
    await expect(card).toHaveCount(1);
    await expect(card).toContainText(nomes[1]!);
    await expect(card).toContainText("Atendi o cliente na feira");
    await card.getByTestId("visita-aceitar").click();
    await expect(pg.getByText("Visita aceita")).toBeVisible();
    await expect(pg.getByTestId("visita-contestada")).toHaveCount(0);
    if (toque) await verificaLayout(pg, { navegacao: ".tab, .btn" });
  });

  test("o gestor monta uma rota para amanhã, pede a melhor ordem e salva", async () => {
    await pg.goto("/vendas/rotas-visita");
    await pg.getByRole("tab", { name: "Rotas", exact: true }).click();
    await pg.getByTestId("rota-nova").click();
    await pg.getByTestId("rota-vendedor").selectOption({ label: "Vera Vendedora" });
    for (const n of nomes) await pg.getByRole("checkbox", { name: `Incluir ${n}` }).check();
    await expect(pg.getByTestId("rota-ordem").locator("li")).toHaveCount(3);
    await pg.getByTestId("rota-sugerir").click();
    await expect(pg.getByText(/Ordem sugerida/)).toBeVisible();
    await pg.getByRole("button", { name: `Descer ${nomes[0]!}` }).click();
    await pg.getByTestId("rota-salvar").click();
    await expect(pg.getByText(/Rota salva para/)).toBeVisible();
    await expect(pg.getByTestId("rota-linha")).toHaveCount(2); // hoje e amanhã
    const amanha = somarDias(hoje(), 1);
    const doDia = await api<{ cumprimento: { paradas: number } }[]>(pg, `/rotas-visita?de=${amanha}&ate=${amanha}`);
    expect(doDia).toHaveLength(1);
    expect(doDia[0]!.cumprimento.paradas).toBe(3);
  });
});
