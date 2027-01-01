import { expect, test, type Browser, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { apiLogada, cadastrarEmpresa, emailUnico, entrar, SENHA } from "./helpers/empresa";
import { contextoDoPerfil, type OpcoesContexto } from "./helpers/perfil";
import { hoje, somarDias } from "./datas";

// CRM de campo, fase 1: o roteiro do vendedor (visita atrasada em vermelho, ordem pela alça ou pelas setas, «Adicionar visita»), o Cliente 360,
// a visita em andamento com check-out (visita curta marcada) e a carteira positivada. O supervisor vê o roteiro, a cobertura e as frequências em
// Vendas › CRM de campo. Os mapas são falsos (NITROUS_MAPAS_FAKE) e nenhuma peça vai ao OpenStreetMap.

// data-real-arquivo: a rota atrasada e a de hoje são relativas ao dia do servidor (preparo e asserção saem da mesma base)
const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-strip, .rt-acts .btn, .rt-seg button, .sheet .btn" };
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");
const BASE = { lat: -12.9714, lng: -38.5014 };
const aoNorte = (m: number) => ({ latitude: BASE.lat + m / 111200, longitude: BASE.lng, accuracy: 12 });
const maisDias = (n: number) => somarDias(hoje(), n);

async function contexto(browser: Browser, info: TestInfo, extra: OpcoesContexto = {}): Promise<BrowserContext> {
  const ctx = await contextoDoPerfil(browser, info, extra);
  await ctx.route("**/tile.openstreetmap.org/**", (r) => r.fulfill({ status: 200, contentType: "image/png", body: PNG }));
  return ctx;
}

test.describe.serial("CRM de campo, fase 1", () => {
  let vend: BrowserContext;
  let ger: BrowserContext;
  let pv: Page;
  let pg: Page;
  let h: { Authorization: string };
  let apiVend: Awaited<ReturnType<typeof apiLogada>>;
  let clientes: string[] = [];
  const nomes = [`Mercearia Sol ${run}`, `Padaria Serra ${run}`, `Empório Vale ${run}`, `Armazém Costa ${run}`];

  test.beforeAll(async ({ browser }, info) => {
    ger = await contexto(browser, info);
    pg = await ger.newPage();
    const emailAdmin = emailUnico("crm.admin", info);
    await cadastrarEmpresa(pg, `CRM ${run} ${info.project.name}`, emailAdmin, { nome: "Admin CRM" });
    h = (await apiLogada(pg.request, emailAdmin)).cabecalho;
    const loja = (await (await pg.request.get("/v1/lojas", { headers: h })).json())[0].id as string;
    const grupo = await (await pg.request.post("/v1/grupos-acesso", { headers: h, data: { nome: "Vendedor CRM", permissoes: ["rotas.visitar", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "itens.produtos.ver", "cadastros.clientes.ver"] } })).json();
    const emailVend = emailUnico("crm.vend", info);
    const f = await pg.request.post("/v1/funcionarios", { headers: h, data: { nome: "Vera Vendedora", email: emailVend, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
    expect(f.ok(), await f.text()).toBeTruthy();
    const vendedorId = (await f.json()).id as string;
    clientes = [];
    for (const [i, nome] of nomes.entries()) {
      const c = await pg.request.post("/v1/clientes", { headers: h, data: { tipo_pessoa: "PF", nome, vendedor_id: vendedorId, celular: "(75) 99999-0001", enderecos: [{ principal: true, logradouro: `Rua CRM ${i + 1}`, numero: String(10 * (i + 1)), bairro: "Centro", cidade: "Salvador", uf: "BA" }] } });
      expect(c.ok(), await c.text()).toBeTruthy();
      const id = (await c.json()).id as string;
      clientes.push(id);
      const p = aoNorte([0, 700, 1500, 2200][i]!);
      expect((await pg.request.put(`/v1/rotas-visita/ancoras/${id}`, { headers: h, data: { lat: p.latitude, lng: p.longitude } })).ok()).toBeTruthy();
      // o cliente 3 só ganha a frequência (semanal) no teste de «Adicionar visita»: a geração automática da semana, que roda ao abrir a rota,
      // o poria num dia seguinte da semana (seg a sex) e ele deixaria de «vencer» hoje, o que dependia do dia da semana em que a suíte roda
      if (i === 3) continue;
      const fr = await pg.request.put(`/v1/crm-campo/clientes/${id}/frequencia`, { headers: h, data: { frequencia: "quinzenal" } });
      expect(fr.ok(), await fr.text()).toBeTruthy();
    }
    // o cliente 0 estava na rota de 3 dias atrás e não foi visitado: rola para hoje, em vermelho; hoje o gestor montou os clientes 1 e 2
    const r1 = await pg.request.post("/v1/rotas-visita", { headers: h, data: { vendedor_id: vendedorId, data: maisDias(-3), paradas: [{ cliente_id: clientes[0] }] } });
    expect(r1.ok(), await r1.text()).toBeTruthy();
    const r2 = await pg.request.post("/v1/rotas-visita", { headers: h, data: { vendedor_id: vendedorId, data: hoje(), nome: "Centro", paradas: [{ cliente_id: clientes[1] }, { cliente_id: clientes[2] }] } });
    expect(r2.ok(), await r2.text()).toBeTruthy();
    vend = await contexto(browser, info, { geolocation: aoNorte(700), permissions: ["geolocation"] });
    pv = await vend.newPage();
    await entrar(pv, emailVend);
    apiVend = await apiLogada(pv.request, emailVend);
    await pv.waitForURL(/\/(campo)?$/);
  });
  test.afterAll(async () => {
    await vend?.close();
    await ger?.close();
  });

  test("a visita atrasada rolou para hoje, em vermelho, no começo da lista", async () => {
    await pv.goto("/campo/rota");
    const paradas = pv.getByTestId("campo-parada");
    await expect(paradas).toHaveCount(3);
    await expect(paradas.nth(0)).toContainText(nomes[0]!);
    await expect(paradas.nth(0)).toHaveAttribute("data-atrasada", "1");
    await expect(paradas.nth(0).getByTestId("campo-parada-atrasada")).toContainText("Atrasada 3 dias");
    await expect(pv.getByTestId("campo-atrasadas")).toContainText("1 visita atrasada");
    await expect(paradas.nth(1)).toHaveAttribute("data-atrasada", "0");
    if (test.info().project.use.hasTouch) await verificaLayout(pv, LAYOUT);
  });

  test("o vendedor muda a ordem pela alça com as setas do teclado", async () => {
    await pv.goto("/campo/rota");
    const paradas = pv.getByTestId("campo-parada");
    await expect(paradas).toHaveCount(3);
    await paradas.nth(0).getByTestId("crm-alca").focus();
    await pv.keyboard.press("ArrowDown");
    await expect(paradas.nth(1)).toContainText(nomes[0]!);
    // a ordem foi gravada no servidor (e vale na próxima abertura)
    await expect.poll(async () => {
      const r = await apiVend.get("/crm-campo/roteiro");
      return r?.dias?.find((d: { data: string }) => d.data === hoje())?.paradas?.[1]?.nome;
    }, { timeout: 30_000 }).toBe(nomes[0]);
    await pv.reload();
    await expect(pv.getByTestId("campo-parada").nth(1)).toContainText(nomes[0]!);
  });

  test("o Cliente 360 abre antes do check-in", async () => {
    await pv.goto("/campo/rota");
    await pv.getByTestId("campo-parada").nth(0).getByTestId("campo-parada-360").click();
    const c360 = pv.getByTestId("crm-360");
    await expect(c360).toBeVisible();
    await expect(c360).toContainText("Compras recorrentes não incluídas");
    await expect(c360).toContainText("Últimas compras");
    await expect(c360).toContainText("Crédito disponível");
    await expect(pv.getByTestId("crm-whatsapp")).toBeVisible();
    await expect(pv.getByTestId("crm-360-checkin")).toBeVisible();
    await pv.getByTestId("crm-360-checkin").click();
    await expect(pv.getByTestId("campo-checkin")).toBeVisible();
    await pv.getByRole("button", { name: "Voltar" }).first().click({ timeout: 3_000 }).catch(() => undefined); // só limpa a tela: sem «Voltar» nesse passo, não espera o teste inteiro
  });

  test("iniciar a visita, fazer o check-out e a visita curta fica marcada", async () => {
    await pv.goto("/campo/rota");
    const alvo = pv.getByTestId("campo-parada").filter({ hasText: nomes[1]! });
    await alvo.getByTestId("campo-parada-checkin").click();
    await expect(pv.getByTestId("campo-checkin-gps")).toHaveAttribute("data-estado", "dentro");
    await pv.getByTestId("campo-checkin-iniciar").click();
    await expect(alvo).toContainText("Em andamento");
    await expect(alvo).toHaveAttribute("data-feita", "0");
    await alvo.getByTestId("campo-parada-checkout").click();
    await expect(pv.getByTestId("crm-checkout")).toBeVisible();
    await expect(pv.getByTestId("crm-checkout-concluir")).toBeDisabled();
    await pv.getByTestId("crm-nao-vendeu").click();
    await expect(pv.getByTestId("crm-checkout-concluir")).toBeDisabled(); // «Não vendeu» pede o motivo
    await pv.getByRole("button", { name: "Preço", exact: true }).click();
    await pv.getByTestId("crm-nota").fill("Quer o café mais barato; volto na quinta.");
    await pv.getByTestId("crm-checkout-concluir").click();
    await expect(alvo).toHaveAttribute("data-feita", "1");
    // a visita subiu fechada e, de poucos segundos, ficou curta (menos de 5 minutos)
    await expect.poll(async () => {
      const v = await apiVend.get("/campo/rota");
      return v?.dias?.[0]?.visitas?.find((x: { cliente_id: string }) => x.cliente_id === clientes[1])?.curta;
    }, { timeout: 30_000 }).toBe(true);
    await pv.reload();
    await expect(pv.getByTestId("campo-parada").filter({ hasText: nomes[1]! }).getByTestId("campo-parada-curta")).toBeVisible({ timeout: 30_000 });
  });

  test("«Adicionar visita» sugere pela frequência e inclui o cliente no dia", async () => {
    const geracao = pv.waitForResponse((r) => r.url().includes("/crm-campo/roteiro/gerar"), { timeout: 30_000 }).catch(() => null);
    await pv.goto("/campo/rota");
    await geracao;
    // depois da geração automática da semana, o cliente 3 passa a ter frequência semanal e nenhuma visita marcada: vence hoje
    const fr = await pg.request.put(`/v1/crm-campo/clientes/${clientes[3]}/frequencia`, { headers: h, data: { frequencia: "semanal" } });
    expect(fr.ok(), await fr.text()).toBeTruthy();
    await pv.getByTestId("campo-adicionar-visita").click();
    const add = pv.getByTestId("crm-adicionar");
    await expect(add).toBeVisible();
    await expect(add.getByTestId("crm-sugestao").filter({ hasText: nomes[3]! })).toBeVisible();
    await add.getByTestId("crm-pos-fim").click();
    await add.getByTestId("crm-sugestao").filter({ hasText: nomes[3]! }).getByTestId("crm-incluir").click();
    await expect(pv.getByTestId("campo-parada").last()).toContainText(nomes[3]!);
  });

  test("a carteira mostra a positivação e a cobertura do vendedor", async () => {
    await pv.goto("/campo/rota");
    await pv.getByTestId("campo-rota-aba-carteira").click();
    const c = pv.getByTestId("crm-carteira");
    await expect(c).toBeVisible();
    await expect(c.getByTestId("crm-positivada")).toContainText("%");
    await expect(c.getByTestId("crm-visitada")).toContainText("%");
    await expect(c).toContainText("Sem compra no período");
  });

  test("o supervisor vê o roteiro, a cobertura e as frequências", async () => {
    await pg.goto("/vendas/crm-campo");
    await expect(pg.getByRole("heading", { level: 1 })).toHaveText("CRM de campo");
    await expect(pg.getByTestId("crm-roteiro")).toBeVisible();
    await pg.getByTestId("crm-vendedor").selectOption({ label: "Vera Vendedora" });
    await expect(pg.getByTestId("crm-visita").first()).toBeVisible({ timeout: 30_000 });
    await expect(pg.getByTestId("crm-lista")).toContainText(nomes[0]!);
    await pg.getByRole("tab", { name: "Cobertura" }).click().catch(async () => pg.getByText("Cobertura", { exact: true }).click());
    await expect(pg.getByTestId("crm-kpi-positivada")).toContainText("%");
    await expect(pg.getByTestId("crm-vendedores")).toContainText("Vera Vendedora");
    await pg.getByText("Frequências", { exact: true }).click();
    await expect(pg.getByTestId("crm-freq-tabela")).toContainText(nomes[0]!);
    const linha = pg.getByTestId("crm-freq-linha").filter({ hasText: nomes[2]! });
    await linha.getByTestId("crm-freq-select").selectOption("mensal");
    await expect.poll(async () => {
      const r = await (await pg.request.get(`/v1/crm-campo/frequencias?q=${encodeURIComponent(nomes[2]!)}`, { headers: h })).json();
      return r.items[0]?.frequencia;
    }, { timeout: 30_000 }).toBe("mensal");
  });
});
