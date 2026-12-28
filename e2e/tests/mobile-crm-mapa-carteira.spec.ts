import { randomUUID } from "node:crypto";
import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { hoje, somarDias } from "./datas";
import { contextoDoPerfil } from "./helpers/perfil";
import { apiLogada, cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";

// CRM-G06: mapa da carteira do supervisor (Vendas › CRM de campo › Mapa da carteira): clientes por situação, prospecções abertas, buracos de cobertura,
// filtros (curva ABC, situação, rota de amanhã), pontos agrupados no zoom afastado e «Agendar» em lote. Mapas falsos (NITROUS_MAPAS_FAKE); nenhuma peça
// vai ao OpenStreetMap. Sem asserção amarrada ao nome do perfil: só isMobile/largura.

const run = Date.now().toString(36);
const BASE = { lat: -12.9714, lng: -38.5014 };
const aoNorte = (m: number) => ({ lat: BASE.lat + m / 111200, lng: BASE.lng });
const diaIso = (n: number) => somarDias(hoje(), n); // data-real: vendas e roteiro são relativos a hoje (positivado no mês, sem compra há 70 dias)
const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==", "base64");

test.describe.serial("CRM-G06 mapa da carteira", () => {
  let ctx: BrowserContext;
  let pg: Page;
  let h: { Authorization: string };
  let vendedorId = "";
  const clientes = { pos: `Mercearia Mapa ${run}`, risco: `Padaria Mapa ${run}`, sem: `Empório Mapa ${run}` };
  const ids: Record<string, string> = {};

  test.beforeAll(async ({ browser }, info) => {
    ctx = await contextoDoPerfil(browser, info);
    await ctx.route("**/tile.openstreetmap.org/**", (r) => r.fulfill({ status: 200, contentType: "image/png", body: PNG }));
    pg = await ctx.newPage();
    const suf = info.project.name;
    const email = emailUnico("crm.mapa", info);
    await cadastrarEmpresa(pg, `CRM Mapa ${run} ${suf}`, email, { nome: "Admin Mapa" });
    const api = await apiLogada(pg.request, email);
    h = api.cabecalho;
    const { post } = api;
    const loja = (await (await pg.request.get("/v1/lojas", { headers: h })).json())[0].id as string;
    const tabela = ((await (await pg.request.get("/v1/tabelas-preco", { headers: h })).json()) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
    const item = (await post("/produtos", { nome: `Arroz Mapa ${run}`, custo: "6,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: loja, atual: "500" }] })).id as string;
    const grupo = (await post("/grupos-acesso", { nome: "Vendedor Mapa", permissoes: ["rotas.visitar", "cadastros.clientes.ver"] })).id as string;
    vendedorId = (await post("/funcionarios", { nome: "Vera Mapa", email: emailUnico("crm.mapa.vend", info), lojas: [loja], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } })).id as string;
    const formas = (await (await pg.request.get("/v1/formas-pagamento", { headers: h })).json()) as { id: string }[];
    let i = 0;
    for (const [chave, nome] of Object.entries(clientes)) {
      i++;
      ids[chave] = (await post("/clientes", { tipo_pessoa: "PF", nome, vendedor_id: vendedorId, enderecos: [{ principal: true, logradouro: `Rua Mapa ${i}`, numero: String(i), bairro: "Centro", cidade: "Salvador", uf: "BA" }] })).id as string;
      const p = aoNorte(400 * i);
      expect((await pg.request.put(`/v1/rotas-visita/ancoras/${ids[chave]}`, { headers: h, data: { lat: p.lat, lng: p.lng } })).ok()).toBeTruthy();
    }
    const venda = (cli: string, dias: number, itens: number) => {
      const data = diaIso(-dias);
      return post("/vendas", { cliente_id: cli, vendedor_id: vendedorId, data, itens: [{ item_id: item, quantidade: String(itens) }], parcelas: [{ vencimento: data, valor: `${itens * 10},00`, forma_id: formas[0]!.id }] });
    };
    await venda(ids.pos!, 0, 20);
    await venda(ids.risco!, 70, 1);
    const q = aoNorte(6000);
    await post("/campo/prospeccoes", { id: randomUUID(), nome: "Mercadinho do Vizinho", porte: "P", bairro: "Pituba", lat: q.lat, lng: q.lng, foto: "data:image/jpeg;base64,/9j/" });
  });
  test.afterAll(async () => { await ctx?.close(); });

  async function abrirMapa() {
    await pg.goto("/vendas/crm-campo");
    await pg.getByRole("tab", { name: "Mapa da carteira" }).click();
    await expect(pg.getByTestId("crm-mapa-carteira")).toBeVisible();
    await expect(pg.getByTestId("mapa")).toBeVisible();
  }

  test("o mapa mostra a carteira por situação, a prospecção aberta e o bairro sem cliente", async () => {
    await abrirMapa();
    await expect(pg.getByTestId("mapa-total-positivado")).toHaveText("1");
    await expect(pg.getByTestId("mapa-total-em_risco")).toHaveText("1");
    await expect(pg.getByTestId("mapa-total-sem_compra")).toHaveText("1");
    await expect(pg.getByTestId("mapa-total-prospeccoes")).toHaveText("1");
    await expect(pg.getByTestId("mapa-total-buracos")).toHaveText("1");
    await expect(pg.getByTestId("mapa-cliente")).toHaveCount(3);
    await expect(pg.getByTestId("mapa-cliente").filter({ hasText: clientes.risco })).toContainText("Em risco");
    // só endereço de cliente e de prospecção: nada de posição de vendedor na tela nem na resposta
    const r = await (await pg.request.get("/v1/crm-campo/mapa-carteira", { headers: h })).json();
    expect(JSON.stringify(r)).not.toMatch(/checkin|trajeto/i);
    if (test.info().project.use.isMobile) await verificaLayout(pg, { navegacao: ".top, .gv, .mc-lote .btn, .mapa-ctl button" });
  });

  test("filtros: curva ABC, situação e bairro", async () => {
    await abrirMapa();
    await pg.getByTestId("mapa-curva").selectOption("A");
    await expect(pg.getByTestId("mapa-cliente")).toHaveCount(1);
    await expect(pg.getByTestId("mapa-cliente")).toContainText(clientes.pos);
    await pg.getByTestId("mapa-curva").selectOption("");
    await pg.getByTestId("mapa-situacao").selectOption("em_risco");
    await expect(pg.getByTestId("mapa-cliente")).toHaveCount(1);
    await expect(pg.getByTestId("mapa-cliente")).toContainText(clientes.risco);
    await pg.getByTestId("mapa-situacao").selectOption("");
    await expect(pg.getByTestId("mapa-cliente")).toHaveCount(3);
  });

  test("no zoom afastado os pontos se agrupam e tocar no grupo aproxima", async () => {
    await abrirMapa();
    const mapa = pg.getByTestId("mapa");
    for (let i = 0; i < 10; i++) await mapa.getByRole("button", { name: "Afastar" }).click();
    const grupo = mapa.getByTestId("mapa-grupo").first();
    await expect(grupo).toBeVisible();
    const z0 = Number(await mapa.getAttribute("data-zoom"));
    await grupo.click();
    await expect.poll(async () => Number(await mapa.getAttribute("data-zoom"))).toBeGreaterThan(z0);
  });

  test("agendar em lote para amanhã e achar os clientes pelo filtro «Na rota de amanhã»", async () => {
    await abrirMapa();
    const linhas = pg.getByTestId("mapa-cliente");
    await linhas.filter({ hasText: clientes.risco }).getByRole("checkbox").check();
    await linhas.filter({ hasText: clientes.sem }).getByRole("checkbox").check();
    await expect(pg.getByTestId("mapa-agendar")).toContainText("Agendar 2");
    await pg.getByTestId("mapa-agendar").click();
    await expect(pg.getByText(/2 clientes agendados/)).toBeVisible();
    await pg.getByTestId("mapa-amanha").check();
    await expect(linhas).toHaveCount(2);
    await expect(linhas.first()).toContainText("na rota de amanhã");
    const rota = await (await pg.request.get(`/v1/crm-campo/roteiro?vendedor_id=${vendedorId}&semana=${diaIso(1)}`, { headers: h })).json();
    const dia = (rota.dias as { data: string; paradas: { cliente_id: string }[] }[]).find((d) => d.data === diaIso(1))!;
    expect(dia.paradas.map((p) => p.cliente_id).sort()).toEqual([ids.risco, ids.sem].sort());
    // repetir não duplica
    await pg.getByTestId("mapa-amanha").uncheck();
    await linhas.filter({ hasText: clientes.risco }).getByRole("checkbox").check();
    await pg.getByTestId("mapa-agendar").click();
    await expect(pg.getByText(/0 clientes agendados.*1 já estavam na rota/)).toBeVisible();
  });
});
