import { expect, test, type Browser, type Locator, type Page } from "@playwright/test";
import { etapasDoCadastro } from "./helpers/cadastro-etapas";
import { botaoSalvarCadastro } from "./helpers/cadastro";
import { cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { aplicarTema, verificaLayoutAssistente } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { parteDaNota } from "./helpers/nota-celular";

// CNPJ-62: digitar (ou colar) o CNPJ e tudo se preencher sozinho, sem tocar em «Buscar», no primeiro cadastro, nas lojas, no cliente e nas
// notas. Roda no computador e nos perfis de toque. As consultas de CNPJ e CEP são simuladas aqui (page.route); CNPJs fictícios e válidos.
const MATRIZ = "50200100000130";
const NORTE = "50200200000166";
const SUL = "50200300000192";
const LESTE = "50200400000119";
const OESTE = "50200500000145";
const FORA = "50200600000171"; // a Receita não conhece
const CLIENTE = "50200700000106";
const NOMES: Record<string, string> = { [MATRIZ]: "MATRIZ", [NORTE]: "NORTE", [SUL]: "SUL", [LESTE]: "LESTE", [OESTE]: "OESTE", [CLIENTE]: "CLIENTE" };

const receita = (cnpj: string) => ({
  cnpj, razao_social: `FILIAL ${NOMES[cnpj]} DE TESTE LTDA`, nome_fantasia: `LOJA ${NOMES[cnpj]}`, situacao: "ATIVA", cnae: "4761003", email: "contato@nitrous.test", telefone: "7133334444",
  endereco: { cep: "40020000", logradouro: "RUA DA ALFANDEGA", numero: "120", complemento: "", bairro: "COMERCIO", cidade: "Salvador", uf: "BA", codigo_ibge: "2927408" },
});

/** Cola um texto no campo como o navegador faz (o preenchimento direto não dispara `paste`). */
const colar = (campo: Locator, texto: string) =>
  campo.evaluate((el, t) => {
    const dados = new DataTransfer();
    dados.setData("text", t);
    el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: dados, bubbles: true, cancelable: true }));
  }, texto);

test.describe.serial("CNPJ que se preenche sozinho", () => {
  let page: Page;
  let toque = false;
  let celular = false;
  const consultados: string[] = [];

  test.beforeAll(async ({ browser }: { browser: Browser }) => {
    const info = test.info();
    toque = !!info.project.use.hasTouch;
    celular = toque && (info.project.use.viewport?.width ?? 1280) < 768;
    const ctx = await contextoDoPerfil(browser, info, { desktop: true, reducedMotion: "reduce" });
    await ctx.route("**/v1/consultas/cnpj/*", (r) => {
      const cnpj = new URL(r.request().url()).pathname.split("/").pop()!;
      consultados.push(cnpj);
      if (!NOMES[cnpj]) return r.fulfill(respostaProblema(404, "Não encontrado", { type: null, detail: "Cadastro não encontrado." }));
      return r.fulfill({ json: receita(cnpj) });
    });
    await ctx.route("**/v1/consultas/cep/*", (r) =>
      r.fulfill({ json: { cep: new URL(r.request().url()).pathname.split("/").pop(), logradouro: "Avenida do CEP", complemento: "", bairro: "Centro", cidade: "Feira de Santana", uf: "BA", codigo_ibge: "2910800" } }),
    );
    page = await ctx.newPage();
    await cadastrarEmpresa(page, "CNPJ Sozinho", emailUnico("cnpj62", info));
  });
  test.afterAll(async () => page.context().close());

  test("primeiro cadastro: o CNPJ da empresa se consulta sem clicar", async () => {
    await page.goto("/configurar?passo=cnpj");
    await page.getByTestId("cfg-cnpj").fill(MATRIZ);
    await expect(page.getByTestId("cfg-auto-0")).toHaveText("FILIAL MATRIZ DE TESTE LTDA");
    await expect(page.getByTestId("cfg-auto-1")).toHaveText("Loja Matriz");
    await expect(page.getByTestId("cfg-auto-2")).toContainText("Salvador/BA");
    expect(consultados.filter((c) => c === MATRIZ)).toHaveLength(1);
    await page.getByTestId("cfg-continuar").click(); // «Está certo»
    await expect(page.getByTestId("cfg-seg-varejo")).toBeVisible();
  });

  test("outras lojas: só o CNPJ, várias em sequência, e várias coladas de uma vez", async () => {
    test.setTimeout(TEMPO.fluxoLongo);
    await page.goto("/configurar?passo=lojas");
    await page.getByTestId("cfg-add-loja").click();
    const cnpj = page.getByTestId("cfg-nova-cnpj");
    const lojas = page.getByTestId("cfg-loja");
    await expect(cnpj).toBeFocused();

    await cnpj.fill(NORTE);
    await expect(page.getByTestId("cfg-nova-auto-0")).toHaveText("FILIAL NORTE DE TESTE LTDA");
    await expect(page.getByTestId("cfg-nova-nome")).toHaveValue("Loja Norte");
    await verificaLayoutAssistente(page, toque, { raiz: ".cfg", geral: false });
    await page.getByTestId("cfg-nova-salvar").click();
    await expect(lojas).toHaveCount(1);
    await expect(lojas.filter({ hasText: "Loja Norte" })).toContainText("Salvador/BA"); // o endereço foi junto, sem consultar de novo
    expect(consultados.filter((c) => c === NORTE)).toHaveLength(1);

    // o formulário volta limpo, com o foco no CNPJ; Enter adiciona
    await expect(cnpj).toHaveValue("");
    await expect(cnpj).toBeFocused();
    await cnpj.fill(SUL);
    await expect(page.getByTestId("cfg-nova-nome")).toHaveValue("Loja Sul");
    await cnpj.press("Enter");
    await expect(lojas).toHaveCount(2);

    await colar(cnpj, `${LESTE}\n${OESTE}; ${FORA}`);
    const itens = page.getByTestId("nl-item");
    await expect(itens).toHaveCount(3);
    await expect(itens.nth(0).getByTestId("nl-item-nome")).toHaveValue("Loja Leste");
    await expect(itens.nth(1).getByTestId("nl-item-nome")).toHaveValue("Loja Oeste");
    await expect(itens.nth(2)).toContainText("CNPJ não encontrado na Receita");
    await verificaLayoutAssistente(page, toque, { raiz: ".cfg", geral: false });
    await aplicarTema(page, "dark");
    await verificaLayoutAssistente(page, toque, { raiz: ".cfg", geral: false });
    await page.screenshot({ path: test.info().outputPath("lojas-coladas-escuro.png"), fullPage: true });
    await aplicarTema(page, "light");
    await page.screenshot({ path: test.info().outputPath("lojas-coladas-claro.png"), fullPage: true });

    // as duas achadas entram com um toque; a que falhou fica, e o nome digitado basta para ela
    await page.getByTestId("cfg-nova-salvar").click();
    await expect(lojas).toHaveCount(4);
    await expect(itens).toHaveCount(1);
    await itens.getByTestId("nl-item-nome").fill("Loja Manual");
    await page.getByTestId("cfg-nova-salvar").click();
    await expect(lojas).toHaveCount(5);
  });

  test("sem CNPJ próprio: o CEP se preenche sozinho; o que foi digitado não é trocado", async () => {
    const lojas = page.getByTestId("cfg-loja");
    await page.getByTestId("nl-sem-cnpj").click();
    await page.getByTestId("cfg-nova-nome").fill("Depósito");
    await page.getByTestId("cfg-nova-cep").fill("44001000");
    await expect(page.getByTestId("cfg-nova")).toContainText("Avenida do CEP");
    await page.getByTestId("cfg-nova-salvar").click();
    await expect(lojas.filter({ hasText: "Depósito" })).toContainText("Avenida do CEP");

    await page.getByTestId("nl-sem-cnpj").click(); // volta ao CNPJ
    await page.getByTestId("cfg-nova-nome").fill("Nome que eu quis");
    await page.getByTestId("cfg-nova-cnpj").fill(NORTE);
    await expect(page.getByTestId("cfg-nova-auto-0")).toHaveText("FILIAL NORTE DE TESTE LTDA");
    await expect(page.getByTestId("cfg-nova-nome")).toHaveValue("Nome que eu quis");
    await expect(page.getByTestId("nl-repetida")).toContainText("Este CNPJ pertence à loja «Loja Norte»");
  });

  test("Configurações › Lojas: «Nova loja» começa pelo CNPJ e grava o endereço", async () => {
    await page.goto("/configuracoes/lojas");
    await page.getByRole("button", { name: "Nova loja", exact: true }).click();
    const janela = page.getByRole("dialog", { name: "Nova loja" });
    const cnpj = janela.getByLabel("CNPJ", { exact: true });
    await expect(cnpj).toBeFocused();
    await cnpj.fill(CLIENTE);
    await expect(janela.getByLabel("Nome", { exact: true })).toHaveValue("Loja Cliente");
    await janela.getByRole("button", { name: "Criar loja", exact: true }).click();
    await expect(page.getByText("Loja criada. Você já tem acesso a ela.", { exact: true })).toBeVisible();
    // a linha da lista (o texto solto também está no seletor de loja, escondido no celular), com o endereço que veio do CNPJ
    await expect(page.locator("tr, .lista-cartoes article").filter({ hasText: "Loja Cliente" })).toContainText("Salvador"); // no celular a tabela vira cartões
  });

  test("cliente: o CNPJ preenche o cadastro sem apagar o que foi digitado; no passo a passo também", async () => {
    await page.goto("/cadastros/clientes/novo?completo=1");
    const razao = page.getByRole("textbox", { name: "Razão social", exact: true });
    await razao.fill("Razão que eu escrevi");
    await page.getByTestId("documento").fill(CLIENTE);
    await expect(page.getByTestId("cnpj-status")).toContainText("Empresa encontrada");
    await expect(page.getByTestId("nome")).toHaveValue("Loja Cliente");
    await expect(razao).toHaveValue("Razão que eu escrevi");

    await page.goto("/cadastros/clientes/novo");
    await page.getByTestId("etapa-documento").fill(CLIENTE);
    await expect(page.getByTestId("cnpj-status")).toContainText("Empresa encontrada");
    const et = etapasDoCadastro(() => page, () => celular);
    await et.proximo().click();
    await et.conferir(2, "Dados");
    await expect(page.getByTestId("nome")).toHaveValue("Loja Cliente");
    for (let i = 0; i < 7 && !(await page.getByTestId("revisao").isVisible()); i++) await et.proximo().click();
    await botaoSalvarCadastro(page).click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Loja Cliente");
  });

  test("NF-e: o destinatário se preenche pelo CNPJ, e quem já é cliente pode ser escolhido", async () => {
    await page.goto("/fiscal/nfe/novo");
    await parteDaNota(page, "Destinatário");
    const documento = page.getByRole("textbox", { name: "CPF ou CNPJ do destinatário", exact: true });
    await documento.fill(OESTE);
    await expect(page.getByRole("textbox", { name: "Razão social do destinatário", exact: true })).toHaveValue("FILIAL OESTE DE TESTE LTDA");
    await expect(page.getByRole("textbox", { name: "Logradouro", exact: true })).toHaveValue("RUA DA ALFANDEGA");
    await documento.fill(CLIENTE);
    await expect(page.getByTestId("documento-duplicado")).toContainText("Já existe cliente com este documento: Loja Cliente");
    await page.getByRole("button", { name: "Usar este cadastro", exact: true }).click();
    await expect(page.locator(".fis-dest-resumo")).toContainText("FILIAL CLIENTE DE TESTE LTDA");
  });

  test("NFS-e: o tomador se preenche pelo CNPJ", async () => {
    await page.goto("/fiscal/nfse/novo");
    // CEL-15B: no celular o formulário é dividido em partes
    if (celular) await page.getByRole("tab", { name: /^Tomador/ }).click();
    await page.getByTestId("tomador-documento").fill(LESTE);
    await expect(page.getByTestId("tomador-nome")).toHaveValue("FILIAL LESTE DE TESTE LTDA");
  });
});
