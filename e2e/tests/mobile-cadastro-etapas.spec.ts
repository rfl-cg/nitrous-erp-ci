import { expect, test, type Browser, type Page } from "@playwright/test";
import { passoDoAssistente } from "./helpers/campos";
import { verificaLayoutAssistente, aplicarTema, emTodasAsLarguras } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";

// E-01: Novo cliente em etapas (assistente). Roda nos projetos desktop, celular, tablet-retrato e tablet-paisagem (mobile-*.spec.ts). API real + banco real;
// as consultas de CNPJ e CEP são simuladas aqui (page.route), então o spec não depende de NITROUS_CONSULTAS_FAKE.

const run = Date.now().toString(36);

const proximo = (p: Page) => p.getByTestId("assistente-proximo");
const doc = (p: Page) => p.getByTestId("etapa-documento");
const campo = (p: Page, nome: string) => p.getByRole("textbox", { name: nome, exact: true });

async function novo(p: Page) {
  await p.goto("/cadastros/clientes/novo");
  await expect(passoDoAssistente(p)).toHaveText("Etapa 1 de 7: Documento");
}

/** Do passo atual até a revisão, pulando/avançando. */
async function ateRevisao(p: Page) {
  for (let i = 0; i < 7; i++) {
    if (await p.getByTestId("revisao").isVisible()) return;
    await proximo(p).click();
  }
  await expect(p.getByTestId("revisao")).toBeVisible();
}

const CNPJ_FAKE = { cnpj: "", razao_social: "MERCADINHO BOM PRECO LTDA", nome_fantasia: "BOM PRECO", situacao: "ATIVA", email: "compras@bompreco.com.br", telefone: "7532216181", endereco: { cep: "44001000", logradouro: "RUA DAS FLORES", numero: "120", complemento: "", bairro: "CENTRO", cidade: "Feira de Santana", uf: "BA" } };

{
  test.describe.serial("Novo cliente em etapas", () => {
    let page: Page;
    let fichaPJ = "";
    let nome = "";
    let toque = false;
    let larguraProjeto = 1280;
    let cnpjNaoEncontrado = false;
    test.beforeAll(async ({ browser }: { browser: Browser }) => {
      const projeto = test.info().project;
      nome = projeto.name;
      toque = !!projeto.use.hasTouch;
      larguraProjeto = projeto.use.viewport?.width ?? 1280;
      const ctx = await contextoDoPerfil(browser, test.info(), { desktop: true });
      await ctx.route("**/v1/consultas/cnpj/*", (r) => {
        if (cnpjNaoEncontrado) return r.fulfill(respostaProblema(404, "Não encontrado", { type: null, detail: "Cadastro não encontrado." }));
        return r.fulfill({ json: { ...CNPJ_FAKE, cnpj: new URL(r.request().url()).pathname.split("/").pop() } });
      });
      await ctx.route("**/v1/consultas/cep/*", (r) => r.fulfill({ json: { cep: new URL(r.request().url()).pathname.split("/").pop(), logradouro: "Avenida Getúlio Vargas", complemento: "", bairro: "Centro", cidade: "Feira de Santana", uf: "BA" } }));
      page = await ctx.newPage();
      await cadastrarEmpresa(page, `Etapas ${nome} ${run}`, emailUnico("etapas", test.info()));
    });
    test.afterAll(async () => page.context().close());

    test("PJ: valida o CNPJ, consulta, preenche, pula as opcionais vazias e salva", async () => {
      await novo(page);
      await expect(page.getByRole("heading", { name: "Qual o CPF ou CNPJ?" })).toBeVisible();
      await expect(proximo(page)).toBeDisabled();
      await verificaLayoutAssistente(page, toque);

      await doc(page).fill("47960950000122");
      await expect(page.getByTestId("etapa-documento-status")).toHaveText("CNPJ inválido. Confira os números.");
      await expect(proximo(page)).toBeDisabled();

      await doc(page).fill("47960950000121");
      await expect(doc(page)).toHaveValue("47.960.950/0001-21");
      await expect(page.getByTestId("etapa-documento-status")).toHaveText("CNPJ válido.");
      await expect(proximo(page)).toBeEnabled();
      if (toque) await proximo(page).tap();
      else await proximo(page).click();

      await expect(passoDoAssistente(page)).toHaveText("Etapa 2 de 7: Dados");
      await expect(campo(page, "Razão social")).toHaveValue("MERCADINHO BOM PRECO LTDA", { timeout: 15_000 });
      await expect(page.getByTestId("nome")).toHaveValue("Bom Preco");
      await expect(page.getByText("Dados do CNPJ preenchidos")).toHaveCount(0); // nas etapas o realce dos campos basta
      await verificaLayoutAssistente(page, toque);

      await proximo(page).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 3 de 7: Endereço");
      await expect(page.getByRole("textbox", { name: "Logradouro" })).toHaveValue("Rua Das Flores");
      await expect(proximo(page)).toHaveText(/Próximo/); // tem dado: não é "Pular"
      await verificaLayoutAssistente(page, toque);

      await proximo(page).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 4 de 7: Contato");
      await verificaLayoutAssistente(page, toque);
      await proximo(page).click();

      await expect(passoDoAssistente(page)).toHaveText("Etapa 5 de 7: Crédito e extras");
      await expect(proximo(page)).toHaveText(/Pular/);
      await verificaLayoutAssistente(page, toque);
      await proximo(page).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 6 de 7: Foto e anexos");
      await expect(proximo(page)).toHaveText(/Pular/);
      await verificaLayoutAssistente(page, toque);
      await proximo(page).click();

      await expect(passoDoAssistente(page)).toHaveText("Etapa 7 de 7: Revisão");
      await expect(page.getByTestId("revisao")).toContainText("MERCADINHO BOM PRECO LTDA");
      await expect(page.getByTestId("revisao")).toContainText("47.960.950/0001-21");
      await verificaLayoutAssistente(page, toque);
      // Regressão U-04: os três botões finais cabem sem encurtar os rótulos.
      const viewport = page.viewportSize()!;
      const tema = await page.evaluate(() => document.documentElement.dataset.theme);
      const larguras = !toque ? [1366, 1920] : viewport.width < 768 ? [360, 390] : [viewport.width];
      await emTodasAsLarguras(page, async () => {
        await verificaLayoutAssistente(page, toque);
        for (const botao of await page.locator(".asst-ab button").all()) {
          await expect(botao).toBeInViewport({ ratio: 1 });
        }
      }, { larguras, altura: viewport.height });
      await page.setViewportSize(viewport);
      await page.evaluate((t) => {
        if (t === undefined) delete document.documentElement.dataset.theme;
        // roteiro:tema:ok restaura o tema original, inclusive apagando o atributo quando a página não tinha um (o aplicarTema só escreve)
        else document.documentElement.dataset.theme = t;
      }, tema);
      await page.getByTestId("salvar").click();
      await expect(page.getByRole("heading", { level: 1 })).toContainText("Bom Preco");
      await expect(page.getByText("47.960.950/0001-21")).toBeVisible();
      fichaPJ = page.url();
    });

    test("documento já cadastrado trava o Próximo e abre o cadastro existente", async () => {
      await novo(page);
      await doc(page).fill("47960950000121");
      await expect(page.getByTestId("etapa-duplicado")).toContainText("Já existe cliente com este documento: Bom Preco");
      await expect(proximo(page)).toBeDisabled();
      await verificaLayoutAssistente(page, toque);

      await page.getByRole("button", { name: "Usar outro documento" }).click();
      await expect(doc(page)).toHaveValue("");
      await expect(page.getByTestId("etapa-duplicado")).toHaveCount(0);

      await doc(page).fill("47960950000121");
      await page.getByRole("link", { name: "Abrir cadastro existente" }).click();
      await expect(page).toHaveURL(fichaPJ);
    });

    test("PF: CPF inválido bloqueia, válido avança; a etapa Dados não traz campos de PJ", async () => {
      await novo(page);
      await doc(page).fill("11111111111");
      await expect(page.getByTestId("etapa-documento-status")).toHaveText("CPF inválido. Confira os números.");
      await expect(proximo(page)).toBeDisabled();
      await doc(page).fill("12345678909");
      await expect(doc(page)).toHaveValue("123.456.789-09");
      await expect(page.getByTestId("etapa-documento-status")).toHaveText("CPF válido.");
      await doc(page).press("Enter"); // Enter avança
      await expect(passoDoAssistente(page)).toHaveText("Etapa 2 de 7: Dados");
      await expect(page.getByTestId("nome")).toBeVisible();
      await expect(campo(page, "Razão social")).toBeHidden();
      await expect(page.getByTestId("documento")).toHaveCount(0);
      await page.getByTestId("nome").fill("Ana Paula Etapas");
      await ateRevisao(page);
      await expect(page.getByTestId("revisao")).toContainText("123.456.789-09");
      await page.getByTestId("salvar").click();
      await expect(page.getByRole("heading", { level: 1 })).toContainText("Ana Paula Etapas");
    });

    test("CNPJ não encontrado na Receita: aviso e preenchimento manual", async () => {
      cnpjNaoEncontrado = true;
      await novo(page);
      await doc(page).fill("23033425000100");
      await proximo(page).click();
      await expect(page.getByTestId("cnpj-aviso")).toHaveText("CNPJ não encontrado na Receita. Preencha manualmente.");
      await expect(page.getByTestId("nome")).toHaveValue("");
      await verificaLayoutAssistente(page, toque);
      await campo(page, "Razão social").fill("Padaria Manual LTDA");
      await page.getByTestId("nome").fill("Padaria Manual");
      await ateRevisao(page);
      await page.getByTestId("salvar").click();
      await expect(page.getByRole("heading", { level: 1 })).toContainText("Padaria Manual");
      cnpjNaoEncontrado = false;
    });

    test("sem documento e pessoa estrangeira levam aos campos certos", async () => {
      await novo(page);
      await page.getByRole("button", { name: "Continuar sem documento" }).click();
      await expect(page.getByRole("radio", { name: /Pessoa física/ })).toBeVisible();
      await verificaLayoutAssistente(page, toque);
      await page.getByRole("radio", { name: /Pessoa física/ }).click();
      await proximo(page).click();
      await expect(page.getByTestId("nome")).toBeVisible();
      await page.getByTestId("nome").fill("Sem Documento Etapas");
      await ateRevisao(page);
      await expect(page.getByTestId("revisao")).toContainText("Sem documento");
      await page.getByTestId("salvar").click();
      await expect(page.getByRole("heading", { level: 1 })).toContainText("Sem Documento Etapas");

      await novo(page);
      await page.getByRole("button", { name: "Pessoa estrangeira" }).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 2 de 7: Dados");
      await expect(campo(page, "Documento estrangeiro")).toBeVisible();
      await expect(campo(page, "País")).toBeVisible();
      await verificaLayoutAssistente(page, toque);
      await page.getByTestId("nome").fill("Foreign Buyer");
      await campo(page, "Documento estrangeiro").fill("X123456");
      await campo(page, "País").fill("Estados Unidos");
      await ateRevisao(page);
      await expect(page.getByTestId("revisao")).toContainText("X123456");
      await page.getByTestId("salvar").click();
      await expect(page.getByRole("heading", { level: 1 })).toContainText("Foreign Buyer");
    });

    test("CEP preenche o endereço; contato, crédito e observações entram; Salvar e novo volta à etapa 1 limpa", async () => {
      await novo(page);
      await page.getByRole("button", { name: "Continuar sem documento" }).click();
      await page.getByRole("radio", { name: /Pessoa física/ }).click();
      await proximo(page).click();
      await page.getByTestId("nome").fill("Cliente Completo Etapas");
      await proximo(page).click();

      await expect(passoDoAssistente(page)).toHaveText("Etapa 3 de 7: Endereço");
      await expect(proximo(page)).toHaveText(/Pular/);
      await page.getByRole("textbox", { name: "CEP" }).fill("44001000");
      await page.getByRole("textbox", { name: "Número" }).click(); // sai do CEP: consulta
      await expect(page.getByRole("textbox", { name: "Logradouro" })).toHaveValue("Avenida Getúlio Vargas");
      await expect(proximo(page)).toHaveText(/Próximo/);
      await verificaLayoutAssistente(page, toque);
      await proximo(page).click();

      await expect(passoDoAssistente(page)).toHaveText("Etapa 4 de 7: Contato");
      await campo(page, "E-mail").fill(emailUnico("completo", test.info()));
      await campo(page, "Celular").fill("75991049960");
      await page.getByRole("button", { name: "Adicionar contato" }).click();
      await page.getByLabel("Contato", { exact: true }).fill("financeiro@nitrous.test");
      await verificaLayoutAssistente(page, toque);
      await proximo(page).click();

      await expect(passoDoAssistente(page)).toHaveText("Etapa 5 de 7: Crédito e extras");
      await page.getByLabel("Limite de crédito").fill("1500");
      await verificaLayoutAssistente(page, toque);
      await proximo(page).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 6 de 7: Foto e anexos");
      await page.getByLabel("Observações").fill("Entregar pela manhã");
      await verificaLayoutAssistente(page, toque);
      await proximo(page).click();

      const rev = page.getByTestId("revisao");
      await expect(rev).toContainText("Avenida Getúlio Vargas");
      await expect(rev).toContainText(/R\$\s1\.500,00/);
      await expect(rev).toContainText("financeiro@nitrous.test");
      await expect(rev).toContainText("Entregar pela manhã");
      await page.getByRole("button", { name: "Editar Contato" }).click(); // Editar volta ao bloco
      await expect(passoDoAssistente(page)).toHaveText("Etapa 4 de 7: Contato");
      await ateRevisao(page);

      await page.getByRole("button", { name: "Salvar e novo" }).click();
      await expect(page.getByText("Cliente cadastrado")).toBeVisible();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 1 de 7: Documento");
      await expect(doc(page)).toHaveValue("");
      await page.keyboard.press("Escape"); // sem dado: fecha sem perguntar
      await expect(page).toHaveURL(/\/cadastros\/clientes$/);
      await expect(page.locator(toque && larguraProjeto < 768 ? ".lista-cartoes" : "tbody")).toContainText("Cliente Completo Etapas");
    });

    test("Ver formulário completo mantém o digitado, e o contrário também", async () => {
      await novo(page);
      await doc(page).fill("52998224725");
      await proximo(page).click();
      await page.getByTestId("nome").fill("Mantido");
      await page.getByRole("button", { name: "Ver formulário completo" }).click();
      await expect(page).toHaveURL(/completo=1/);
      await expect(page.getByTestId("documento")).toHaveValue("529.982.247-25");
      await expect(page.getByTestId("nome")).toHaveValue("Mantido");
      await expect(page.getByTestId("salvar")).toBeVisible();
      await page.getByTestId("nome").fill("Mantido no completo");
      await page.getByRole("button", { name: "Usar o passo a passo" }).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 1 de 7: Documento");
      await expect(doc(page)).toHaveValue("529.982.247-25");
      await proximo(page).click();
      await expect(page.getByTestId("nome")).toHaveValue("Mantido no completo");
    });

    test("erro do servidor leva à etapa do campo (e-mail inválido → etapa 4)", async () => {
      await novo(page);
      await doc(page).fill("11144477735");
      await proximo(page).click();
      await page.getByTestId("nome").fill("Email Ruim");
      await proximo(page).click(); // endereço (vazio)
      await proximo(page).click(); // contato (vazio, "Pular")
      await ateRevisao(page);
      await page.getByRole("button", { name: "Editar Contato" }).click();
      await page.getByPlaceholder("nome@empresa.com.br").fill("isso-nao-e-email");
      await ateRevisao(page);
      await page.getByTestId("salvar").click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 4 de 7: Contato");
      await expect(page.getByText("E-mail inválido.")).toBeVisible();
      await page.getByPlaceholder("nome@empresa.com.br").fill(emailUnico("ok", test.info()));
      await ateRevisao(page);
      await page.getByTestId("salvar").click();
      await expect(page.getByRole("heading", { level: 1 })).toContainText("Email Ruim");
    });

    test("fechar: sem dado fecha direto; com dado pede confirmação", async () => {
      await novo(page);
      await page.getByRole("button", { name: "Fechar" }).click();
      await expect(page).toHaveURL(/\/cadastros\/clientes$/);

      await novo(page);
      await doc(page).fill("5299");
      await page.getByRole("button", { name: "Fechar" }).click();
      const dlg = page.getByRole("dialog", { name: "Descartar o cadastro?" });
      await expect(dlg).toBeVisible();
      await dlg.getByRole("button", { name: "Cancelar" }).click();
      await expect(doc(page)).toHaveValue("529.9");
      await page.getByRole("button", { name: "Fechar" }).click();
      await page.getByRole("dialog").getByRole("button", { name: "Descartar" }).click();
      await expect(page).toHaveURL(/\/cadastros\/clientes$/);
    });

    test("fechar vazio com auth/me lento", async () => {
      await page.route("**/v1/auth/me", async (route) => {
        const response = await route.fetch();
        await new Promise((resolve) => setTimeout(resolve, 1200));
        await route.fulfill({ response });
      });
      try {
        const me = page.waitForResponse("**/v1/auth/me");
        await page.goto("/cadastros/clientes/novo");
        await me;
        await expect(passoDoAssistente(page)).toBeVisible();
        await page.getByRole("button", { name: "Fechar" }).click();
        await expect(page).toHaveURL(/\/cadastros\/clientes$/);
        await expect(page.getByRole("dialog")).toHaveCount(0);
      } finally {
        await page.unroute("**/v1/auth/me");
      }
    });

    test("Tab não sai do assistente para o app escondido", async () => {
      await novo(page);
      await doc(page).focus();
      for (let i = 0; i < 30; i++) {
        await page.keyboard.press("Tab");
        const fora = await page.evaluate(() => !!document.activeElement?.closest("#root"));
        expect(fora, `o foco caiu no app escondido na tecla ${i + 1}`).toBe(false);
      }
    });

    test("estrangeiro e PF sem documento voltam do formulário completo sem perder o documento nem travar", async () => {
      await novo(page);
      await page.getByRole("button", { name: "Pessoa estrangeira" }).click();
      await page.getByTestId("nome").fill("Foreign Volta");
      await campo(page, "Documento estrangeiro").fill("X777");
      await page.getByRole("button", { name: "Ver formulário completo" }).click();
      await expect(campo(page, "Documento estrangeiro")).toHaveValue("X777");
      await page.getByRole("button", { name: "Usar o passo a passo" }).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 2 de 7: Dados");
      await expect(campo(page, "Documento estrangeiro")).toHaveValue("X777");
      await page.getByRole("button", { name: "Ver formulário completo" }).click();
      await page.getByRole("button", { name: "Usar o passo a passo" }).click();
      await expect(campo(page, "Documento estrangeiro")).toHaveValue("X777"); // segue estrangeiro, com o mesmo documento

      await novo(page);
      await page.getByRole("button", { name: "Continuar sem documento" }).click();
      await page.getByRole("radio", { name: /Pessoa física/ }).click();
      await proximo(page).click();
      await page.getByTestId("nome").fill("Sem Doc Volta");
      await page.getByRole("button", { name: "Ver formulário completo" }).click();
      await page.getByRole("button", { name: "Usar o passo a passo" }).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 2 de 7: Dados");
      await expect(page.getByTestId("nome")).toHaveValue("Sem Doc Volta");
      await proximo(page).click();
      await expect(passoDoAssistente(page)).toHaveText("Etapa 3 de 7: Endereço"); // não trava na etapa 1
    });

    test("editar continua no formulário completo (sem etapas)", async () => {
      await page.goto(`${new URL(fichaPJ).pathname}/editar`);
      await expect(page.getByTestId("documento")).toBeVisible();
      await expect(passoDoAssistente(page)).toHaveCount(0);
      await expect(page.getByRole("button", { name: "Usar o passo a passo" })).toHaveCount(0);
    });

    {
      test("celular: barra de botões segue o teclado e fica à vista", async () => {
        test.skip(!toque || larguraProjeto >= 768, "só no celular");
        await novo(page);
        await doc(page).fill("52998224725");
        await doc(page).tap();
        await page.setViewportSize({ width: 390, height: 480 }); // teclado aberto: a área visível encolhe
        await expect(proximo(page)).toBeInViewport({ ratio: 1 });
        await expect(doc(page)).toBeInViewport();
        await page.setViewportSize({ width: 390, height: 844 });
        await expect(page.locator(".asst-prog")).toContainText("1 de 7");
        await expect(doc(page)).toHaveAttribute("inputmode", "numeric");
        await page.getByRole("button", { name: "Teclado com letras para CNPJ alfanumérico" }).tap();
        await expect(doc(page)).toHaveAttribute("inputmode", "text");
      });
    }
  });
}
