import { expect, test, type Browser, type BrowserContext, type Page, type TestInfo } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { apiLogada, cadastrarEmpresa, emailUnico, entrar, SENHA } from "./helpers/empresa";

// CRM-G15: campos personalizados do CRM (oportunidade) e etapas exigentes (campo preenchido + checklist para entrar).
// Sem asserção amarrada ao nome do perfil: só isMobile/largura.

const run = Date.now().toString(36);
const LAYOUT = { navegacao: ".cp-top, .cp-fbar, .cel-barra, .cs-pedido, .cp-strip, .op-abas button, .op-acoes .btn, .sheet .btn" };

const contexto = (browser: Browser, info: TestInfo) => contextoDoPerfil(browser, info);

test.describe.serial("CRM-G15: campos personalizados e etapas exigentes", () => {
  let vend: BrowserContext;
  let ger: BrowserContext;
  let pv: Page;
  let pg: Page;
  const titulo = `Contrato G15 ${run}`;

  test.beforeAll(async ({ browser }, info) => {
    const suf = info.project.name;
    ger = await contexto(browser, info);
    pg = await ger.newPage();
    const emailAdmin = emailUnico("g15.admin", info);
    await cadastrarEmpresa(pg, `G15 ${run} ${suf}`, emailAdmin, { nome: "Admin G15" });
    const api = await apiLogada(pg.request, emailAdmin);
    const h = api.cabecalho;
    const { post } = api;
    const loja = (await (await pg.request.get("/v1/lojas", { headers: h })).json())[0].id as string;
    const grupo = (await post("/grupos-acesso", { nome: "Vendedor G15", permissoes: ["rotas.visitar", "vendas.orcamentos.ver", "vendas.orcamentos.criar", "cadastros.clientes.ver"] })).id as string;
    const emailVend = emailUnico("g15.vend", info);
    const vendedorId = (await post("/funcionarios", { nome: "Vera Vendedora", email: emailVend, lojas: [loja], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } })).id as string;
    const clienteId = (await post("/clientes", { tipo_pessoa: "PF", nome: `Mercearia G15 ${run}`, vendedor_id: vendedorId, enderecos: [{ principal: true, logradouro: "Rua G15", numero: "1", bairro: "Centro", cidade: "Salvador", uf: "BA" }] })).id as string;
    const campo = (await post("/campos-extras", { entidade: "oportunidade", nome: "Segmento", tipo: "lista", opcoes: ["Varejo", "Atacado"], filtravel: true })).id as string;
    const etapas = await (await pg.request.get("/v1/crm-campo/oportunidade-etapas", { headers: h })).json();
    const negoc = etapas.find((e: { nome: string }) => e.nome === "Negociação").id as string;
    await api.put(`/crm-campo/oportunidade-etapas/${negoc}`, { nome: "Negociação", campos_exigidos: [campo], checklist: [{ texto: "Proposta enviada" }] });
    await post("/crm-campo/oportunidades", { titulo, cliente_id: clienteId, vendedor_id: vendedorId, valor: "9000" });
    vend = await contexto(browser, info);
    pv = await vend.newPage();
    await entrar(pv, emailVend);
    await pv.waitForURL(/\/(campo)?$/);
  });
  test.afterAll(async () => {
    await vend?.close();
    await ger?.close();
  });

  test("a etapa exigente pede o campo e o checklist antes de a oportunidade entrar", async () => {
    await pv.goto("/campo/oportunidades");
    const cartao = pv.getByTestId("op-cartao").filter({ hasText: titulo });
    await expect(cartao).toBeVisible();
    await cartao.getByTestId("op-mover").click();
    await pv.getByTestId("op-mover-opcao").filter({ hasText: "Negociação" }).click();
    await expect(pv.getByTestId("op-exigencias")).toBeVisible();
    await expect(pv.getByTestId("op-exigencias-confirmar")).toBeDisabled(); // checklist por marcar
    if (test.info().project.use.isMobile) await verificaLayout(pv, LAYOUT);
    await pv.getByTestId("op-check-item").check();
    await expect(pv.getByTestId("op-exigencias-confirmar")).toBeEnabled();
    // sem o campo, o servidor barra e a mensagem diz qual falta
    await pv.getByTestId("op-exigencias-confirmar").click();
    await expect(pv.getByText(/preencha «Segmento»/).first()).toBeVisible();
    await pv.getByLabel("Segmento").selectOption("Atacado");
    await pv.getByTestId("op-exigencias-confirmar").click();
    await expect(pv.getByText("Movida para Negociação")).toBeVisible();
    await pv.getByTestId("op-aba").filter({ hasText: "Negociação" }).click();
    await expect(pv.getByTestId("op-cartao").filter({ hasText: titulo })).toBeVisible();
  });

  test("o supervisor filtra o funil pelo campo, exporta e configura os campos", async () => {
    await pg.goto("/vendas/crm-campo");
    await pg.getByRole("tab", { name: "Oportunidades" }).click();
    await expect(pg.getByTestId("op-coluna-Negociação")).toContainText(titulo);
    await pg.getByTestId("filtro-campo").selectOption({ label: "Segmento" });
    await pg.getByTestId("filtro-valor").selectOption("Varejo");
    await expect(pg.getByTestId("op-coluna-Negociação")).not.toContainText(titulo);
    await pg.getByTestId("filtro-valor").selectOption("Atacado");
    await expect(pg.getByTestId("op-coluna-Negociação")).toContainText(titulo);
    const [download] = await Promise.all([pg.waitForEvent("download"), pg.getByTestId("op-exportar").click()]);
    expect(download.suggestedFilename()).toMatch(/^oportunidades-.*\.xlsx$/);
    await pg.getByTestId("op-campos-config").click();
    await expect(pg.getByTestId("op-campos")).toContainText("Segmento");
    if (test.info().project.use.isMobile) await verificaLayout(pg, { navegacao: ".sheet .btn, .tabs button" });
  });
});
