import { expect, test, type Browser, type Page } from "@playwright/test";
import { passoDoAssistente } from "./helpers/campos";
import { verificaLayoutAssistente } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { emailUnico, cadastrarEmpresa } from "./helpers/empresa";

// E-02: Novo fornecedor e Nova transportadora em etapas (mesmo assistente do cliente, E-01). Roda nos projetos desktop, celular, tablet-retrato e tablet-paisagem.
// As consultas de CNPJ e CEP são simuladas (page.route).

const run = Date.now().toString(36);

const proximo = (p: Page) => p.getByTestId("assistente-proximo");
const doc = (p: Page) => p.getByTestId("etapa-documento");

async function novo(p: Page, rota: "fornecedores" | "transportadoras", etapas: number) {
  await p.goto(`/cadastros/${rota}/novo`);
  await expect(passoDoAssistente(p)).toHaveText(`Etapa 1 de ${etapas}: Documento`);
}

async function ateRevisao(p: Page, max: number) {
  for (let i = 0; i < max; i++) {
    if (await p.getByTestId("revisao").isVisible()) return;
    await proximo(p).click();
  }
  await expect(p.getByTestId("revisao")).toBeVisible();
}

{
  test.describe.serial("Fornecedor e transportadora em etapas", () => {
    let page: Page;
    let nome = "";
    let toque = false;
    test.beforeAll(async ({ browser }: { browser: Browser }) => {
      const projeto = test.info().project;
      nome = projeto.name;
      toque = !!projeto.use.hasTouch;
      const ctx = await contextoDoPerfil(browser, test.info(), { desktop: true });
      await ctx.route("**/v1/consultas/cnpj/*", (r) =>
        r.fulfill({ json: { cnpj: new URL(r.request().url()).pathname.split("/").pop(), razao_social: "DISTRIBUIDORA ETAPAS LTDA", nome_fantasia: "DIST ETAPAS", situacao: "ATIVA", email: "vendas.distetapas@nitrous.test", telefone: "7532216181", endereco: { cep: "44001000", logradouro: "RUA DO COMERCIO", numero: "10", complemento: "", bairro: "CENTRO", cidade: "Feira de Santana", uf: "BA" } } }),
      );
      page = await ctx.newPage();
      await cadastrarEmpresa(page, `Forn ${nome} ${run}`, emailUnico("forn", test.info()), { nome: "Admin Forn" });
    });
    test.afterAll(async () => page.context().close());

    test("fornecedor: 7 etapas, consulta do CNPJ, sem crédito/site/FAX, salva", async () => {
      await novo(page, "fornecedores", 7);
      await expect(page.getByRole("heading", { name: "Qual o CPF ou CNPJ?" })).toBeVisible();
      await expect(page.getByText(/CPF ou o CNPJ do fornecedor/)).toBeVisible();
      await verificaLayoutAssistente(page, toque, { rodape: true });
      await doc(page).fill("47960950000121");
      await proximo(page).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 2 de 7: Dados");
      await expect(page.getByRole("textbox", { name: "Razão social", exact: true })).toHaveValue("DISTRIBUIDORA ETAPAS LTDA", { timeout: 15_000 });
      await verificaLayoutAssistente(page, toque, { rodape: true });
      await proximo(page).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 3 de 7: Endereço");
      await proximo(page).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 4 de 7: Contato");
      await expect(page.getByRole("textbox", { name: "Site", exact: true })).toBeHidden();
      await expect(page.getByLabel("Limite de crédito")).toBeHidden();
      await verificaLayoutAssistente(page, toque, { rodape: true });
      await ateRevisao(page, 4);
      await expect(page.getByTestId("revisao")).toContainText("DISTRIBUIDORA ETAPAS LTDA");
      await verificaLayoutAssistente(page, toque, { rodape: true });
      await page.getByTestId("salvar").click();
      await expect(page.getByRole("heading", { level: 1 })).toContainText("Dist Etapas");
    });

    test("o mesmo CNPJ pode ser cliente; no fornecedor o aviso vale só dentro do papel", async () => {
      await novo(page, "fornecedores", 7);
      await doc(page).fill("47960950000121");
      await expect(page.getByTestId("etapa-duplicado")).toContainText("Já existe fornecedor com este documento");
      await expect(proximo(page)).toBeDisabled();

      await page.goto("/cadastros/clientes/novo");
      await doc(page).fill("47960950000121");
      await expect(page.getByTestId("etapa-duplicado")).toHaveCount(0);
      await expect(proximo(page)).toBeEnabled();
    });

    test("transportadora: etapas sem crédito/extras e sem fotos, contador ajustado, salva", async () => {
      await novo(page, "transportadoras", 6);
      await expect(page.getByText(/CPF ou o CNPJ da transportadora/)).toBeVisible();
      await verificaLayoutAssistente(page, toque, { rodape: true });
      await doc(page).fill("23033425000100");
      await proximo(page).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 2 de 6: Dados");
      await page.getByTestId("nome").fill("Transportadora Etapas");
      await verificaLayoutAssistente(page, toque, { rodape: true });
      await proximo(page).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 3 de 6: Endereço");
      await proximo(page).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 4 de 6: Contato");
      await proximo(page).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 5 de 6: Observações");
      await page.getByLabel("Observações").fill("Coleta às terças");
      await verificaLayoutAssistente(page, toque, { rodape: true });
      await proximo(page).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 6 de 6: Revisão");
      await expect(page.getByTestId("revisao")).toContainText("Coleta às terças");
      await verificaLayoutAssistente(page, toque, { rodape: true });
      await page.getByTestId("salvar").click();
      await expect(page.getByRole("heading", { level: 1 })).toContainText("Transportadora Etapas");
    });

    test("formulário completo segue igual nos dois papéis e mantém o digitado", async () => {
      for (const rota of ["fornecedores", "transportadoras"] as const) {
        await page.goto(`/cadastros/${rota}/novo?completo=1`);
        await expect(page.getByTestId("documento")).toBeVisible();
        await expect(page.getByTestId("salvar")).toBeVisible();
        await expect(passoDoAssistente(page)).toHaveCount(0);
      }
      await novo(page, "fornecedores", 7);
      await doc(page).fill("52998224725");
      await proximo(page).click();
      await page.getByTestId("nome").fill("Mantido Forn");
      await page.getByRole("button", { name: "Ver formulário completo" }).click();
      await expect(page).toHaveURL(/completo=1/);
      await expect(page.getByTestId("documento")).toHaveValue("529.982.247-25");
      await expect(page.getByTestId("nome")).toHaveValue("Mantido Forn");
    });
  });
}
