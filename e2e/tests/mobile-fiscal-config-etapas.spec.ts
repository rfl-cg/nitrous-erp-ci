import { expect, test, type Browser, type Page } from "@playwright/test";
import { passoDoAssistente } from "./helpers/campos";
import { certificadoA1Teste } from "./helpers/certificado";
import { verificaLayoutAssistente } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { fecharSemErros, vigiarErrosDaPagina } from "./helpers/erros-pagina";

// E-05: configuração fiscal da loja (NF-e/NFC-e) em etapas. Roda em desktop, celular, tablet-retrato e tablet-paisagem (mobile-*.spec.ts).
// API com emissor simulado (nenhuma chamada à SEFAZ); a consulta de CNPJ é simulada aqui (page.route).

const run = Date.now().toString(36);
const CNPJ = "11222333000181";

const proximo = (p: Page) => p.getByTestId("assistente-proximo");
const campo = (p: Page, nome: string) => p.getByRole("textbox", { name: nome, exact: true });

test.describe.serial("Configuração fiscal em etapas", () => {
  let page: Page;
  let toque = false;
  let email = "";
  let headers: Record<string, string> = {};
  let erros: string[];
  let versaoCertificado: string;

  test.beforeAll(async ({ browser }: { browser: Browser }) => {
    const projeto = test.info().project;
    toque = !!projeto.use.hasTouch;
    email = `fiscal-etapas.${projeto.name}.${run}@nitrous.test`;
    const ctx = await contextoDoPerfil(browser, test.info(), { desktop: true });
    await ctx.route("**/v1/consultas/cnpj/*", (r) =>
      r.fulfill({
        json: {
          cnpj: CNPJ, razao_social: "MERCADO SERRA LTDA", nome_fantasia: "MERCADO SERRA", situacao: "ATIVA", email: "fiscal@nitrous.test", telefone: "7532216181",
          endereco: { cep: "40020000", logradouro: "RUA DE TESTE", numero: "100", complemento: "", bairro: "COMERCIO", cidade: "Salvador", uf: "BA" },
        },
      }),
    );
    page = await ctx.newPage();
    ({ erros } = vigiarErrosDaPagina(page));
  });
  test.afterAll(async () => {
    await fecharSemErros(page, erros);
  });

  test("loja sem configuração mostra as pendências e abre o passo a passo", async () => {
    await cadastrarEmpresa(page, `Fiscal etapas ${run}`, email, { nome: "Admin fiscal" });
    const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
    expect(login.ok()).toBeTruthy();
    headers = { Authorization: `Bearer ${(await login.json()).access_token}` };

    await page.goto("/fiscal/auxiliares");
    await page.getByRole("tab", { name: "Configurações", exact: true }).click();
    await expect(page.getByText("Falta preencher para emitir notas nesta loja")).toBeVisible();
    await page.getByTestId("config-fiscal-etapas").click();
    await expect(page).toHaveURL(/etapas=1/);
    await expect(passoDoAssistente(page)).toHaveText("Etapa 1 de 8: Empresa");
    await verificaLayoutAssistente(page, toque, { rolagemLateral: false });
  });

  test("empresa: consulta do CNPJ preenche razão social e endereço", async () => {
    await campo(page, "CNPJ").fill(CNPJ);
    await page.getByTestId("buscar-cnpj-fiscal").click();
    await expect(campo(page, "Razão social")).toHaveValue("MERCADO SERRA LTDA");
    await campo(page, "Inscrição estadual").fill("123456789");
    await campo(page, "CNAE").fill("4711302");
    await verificaLayoutAssistente(page, toque, { rolagemLateral: false });
    await proximo(page).click();
    await expect(passoDoAssistente(page)).toHaveText("Etapa 2 de 8: Endereço");
    await expect(campo(page, "Logradouro da loja")).toHaveValue("RUA DE TESTE");
    // IBGE-01: a cidade virou campo com autocompletar (<datalist>), que o navegador expõe como combobox
    await expect(page.getByRole("combobox", { name: "Cidade da loja", exact: true })).toHaveValue("Salvador");
    await campo(page, "Código IBGE da loja").fill("2927408");
    await verificaLayoutAssistente(page, toque, { rolagemLateral: false });
    await proximo(page).click();
  });

  test("certificado A1: envio com senha mostra titular e validade", async () => {
    await expect(passoDoAssistente(page)).toHaveText("Etapa 3 de 8: Certificado");
    await expect(page.getByRole("button", { name: "Configurar depois" })).toBeVisible();
    const { buffer, senha } = certificadoA1Teste();
    await page.getByTestId("arquivo-certificado").setInputFiles({ name: "cert.pfx", mimeType: "application/x-pkcs12", buffer });
    await page.getByTestId("senha-certificado").fill(senha);
    await verificaLayoutAssistente(page, toque, { rolagemLateral: false });
    const envio = page.waitForResponse((r) => new URL(r.url()).pathname === "/v1/fiscal/certificado" && r.request().method() === "PUT");
    await page.getByTestId("enviar-certificado").click();
    const enviado = await envio;
    expect(enviado.ok(), await enviado.text()).toBeTruthy();
    versaoCertificado = (await enviado.json()).atualizado_em;
    expect(versaoCertificado).toBeTruthy();
    await expect(page.getByTestId("situacao-certificado")).toBeVisible();
    await expect(page.getByText("EMPRESA DE TESTE")).toBeVisible();
    await proximo(page).click();
  });

  test("NF-e e NFC-e: homologação é o padrão e Produção avisa", async () => {
    await expect(passoDoAssistente(page)).toHaveText("Etapa 4 de 8: NF-e");
    await expect(page.getByLabel("Ambiente da NF-e")).toHaveValue("2");
    await page.getByLabel("Ambiente da NF-e").selectOption("1");
    await expect(page.getByTestId("aviso-producao")).toContainText("valor fiscal");
    await page.getByLabel("Ambiente da NF-e").selectOption("2");
    await expect(page.getByTestId("aviso-producao")).toHaveCount(0);
    await campo(page, "Série da NF-e").fill("1");
    // X-12: IBS e CBS nas notas começa em «informativo» (calcula e mostra, sem ir ao XML); emitir é decisão do contador.
    await expect(page.getByLabel("IBS e CBS nas notas")).toHaveValue("informativo");
    await expect(page.getByLabel("IBS e CBS nas notas").locator("option")).toHaveText(["Nenhum", "Informativo (não incluído no XML)", "Emitir na nota"]);
    await verificaLayoutAssistente(page, toque, { rolagemLateral: false });
    await proximo(page).click();
    await expect(passoDoAssistente(page)).toHaveText("Etapa 5 de 8: NFC-e");
    await expect(page.getByLabel("Ambiente da NFC-e")).toHaveValue("2");
    await campo(page, "Série da NFC-e").fill("2");
    await campo(page, "ID do token de Homologação").fill("000001");
    await page.getByLabel("CSC de Homologação", { exact: true }).fill("12345678901234567890123456789012");
    await verificaLayoutAssistente(page, toque, { rolagemLateral: false });
    await proximo(page).click();
  });

  test("NFS-e e compras são opcionais; a confirmação salva e mostra o que falta", async () => {
    await expect(passoDoAssistente(page)).toHaveText("Etapa 6 de 8: NFS-e");
    await page.getByRole("button", { name: "Configurar depois" }).click();
    await expect(passoDoAssistente(page)).toHaveText("Etapa 7 de 8: Compras e XML");
    await verificaLayoutAssistente(page, toque, { rolagemLateral: false });
    await page.getByRole("button", { name: "Pular" }).click();
    await expect(passoDoAssistente(page)).toHaveText("Etapa 8 de 8: Confirmação");
    await expect(page.getByTestId("revisao-empresa")).toContainText("MERCADO SERRA LTDA");
    await verificaLayoutAssistente(page, toque, { rolagemLateral: false });
    const gravacao = page.waitForResponse((r) => new URL(r.url()).pathname === "/v1/fiscal/config" && r.request().method() === "PUT");
    await page.getByTestId("salvar").click();
    const gravada = await gravacao;
    expect(gravada.request().postDataJSON().versao).toBe(versaoCertificado);
    expect(gravada.ok(), await gravada.text()).toBeTruthy();
    await expect(page.getByTestId("fiscal-pendencias").or(page.getByTestId("fiscal-pronto"))).toBeVisible();
    const r = await page.request.get("/v1/fiscal/config", { headers });
    const cfg = await r.json();
    expect(cfg).toMatchObject({ razao_social: "MERCADO SERRA LTDA", cnpj: CNPJ, codigo_municipio: "2927408", nfe: { ambiente: 2 }, nfce: { ambiente: 2, id_token: "000001" } });
    expect(cfg.pendencias, "completar as etapas zera as pendências").toEqual([]);
    expect(cfg.ibscbs_modo, "IBS/CBS fica informativo até o contador liberar").toBe("informativo");
    await expect(page.getByTestId("fiscal-pronto")).toBeVisible();
    // pré-checagem: não emite nada (emissor simulado)
    await page.getByTestId("verificar-checagem").click();
    await expect(page.getByTestId("pre-checagem-homologacao")).toBeVisible();
    await verificaLayoutAssistente(page, toque, { rolagemLateral: false });
  });

  test("Produção pede confirmação; recusar mantém a Homologação", async () => {
    await page.getByTestId("revisao-nfe").getByRole("button", { name: "Editar NF-e" }).click();
    await page.getByLabel("Ambiente da NF-e").selectOption("1");
    for (let i = 0; i < 4; i++) {
      if (await page.getByTestId("revisao-fiscal").isVisible()) break;
      await proximo(page).click();
    }
    await page.getByTestId("salvar").click();
    const dialogo = page.getByRole("dialog");
    await expect(dialogo).toContainText("valor fiscal");
    await dialogo.getByRole("button", { name: "Cancelar" }).click();
    const cfg = await (await page.request.get("/v1/fiscal/config", { headers })).json();
    expect(cfg.nfe.ambiente).toBe(2);
  });

  test("ver tudo numa tela leva ao formulário completo com os dados", async () => {
    await page.getByRole("button", { name: "Ver formulário completo" }).locator("visible=true").first().click();
    await expect(page).not.toHaveURL(/etapas=1/);
    await expect(page.getByTestId("salvar-config-fiscal")).toBeVisible();
    await expect(campo(page, "Razão social")).toHaveValue("MERCADO SERRA LTDA");
  });
});
