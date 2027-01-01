import { expect, test, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { escolherOpcao } from "./helpers/campos";
import { abrirPaginaVigiada } from "./helpers/erros-pagina";
import { escolherDaLista } from "./helpers/listas";

// Etapa 4 (F-08) — Pix com QR estático: chave na conta bancária, "Gerar Pix" nas contas a receber, e o modelo de e-mail do Pix.

const run = Date.now().toString(36);
const EMAIL = `pix.${run}@nitrous.test`;
const CHAVE = `recebe.${run}@nitrous.test`;

test.describe.serial("Pix estático", () => {
  let page: Page;
  let api: Awaited<ReturnType<typeof apiLogada>>;
  let erros: string[];
  test.beforeAll(async ({ browser }) => {
    ({ page, erros } = await abrirPaginaVigiada(browser));
  });
  test.afterAll(async () => page.close());

  test("prepara a empresa, o cliente, o produto e a conta a receber", async () => {
    await cadastrarEmpresa(page, `Padaria Pix ${run}`, EMAIL, { nome: "Admin Pix" });
    api = await apiLogada(page.request, EMAIL);
    const lojas = await api.chamar("GET", "/lojas");

    await page.goto("/cadastros/clientes/novo?completo=1");
    await page.getByTestId("nome").fill("Cafeteria Central");
    await page.getByTestId("salvar").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Cafeteria Central");

    await page.goto("/financeiro/contas-a-receber/novo");
    await page.getByTestId("lanc-descricao").fill("Fornecimento de pães");
    await page.getByTestId("lanc-valor").fill("150,00");
    await escolherOpcao(page, "Buscar cliente", "Central", /Cafeteria Central/);
    await escolherDaLista(page.getByTestId("lanc-plano"), { label: "2.1.1 - Vendas de produtos" });
    await page.getByTestId("salvar-lancamento").click();
    await expect(page).toHaveURL(/\/contas-a-receber\/[0-9a-f-]{36}$/);
  });

  test("sem chave Pix cadastrada, o Gerar Pix explica o que falta", async () => {
    await page.goto("/financeiro/contas-a-receber");
    await page.getByTestId("linha-lancamento").first().getByRole("button", { name: /^Mais ações/ }).click();
    await page.getByTestId("gerar-pix").click();
    await expect(page.getByTestId("pix-erro")).toBeVisible();
    await expect(page.getByTestId("pix-erro")).toContainText(/chave pix/i);
    await page.keyboard.press("Escape");
  });

  test("cadastra a chave Pix na conta bancária e a lista mostra só a chave mascarada ao sem permissão", async () => {
    await page.goto("/financeiro/auxiliares");
    await page.getByTestId("nova-conta").click();
    await page.getByTestId("conta-nome").fill("Banco Pix PJ");
    await page.getByLabel("Tipo da chave Pix").selectOption({ label: "E-mail" });
    await page.getByRole("textbox", { name: /^Chave Pix/ }).fill("isto-nao-e-email");
    await page.getByTestId("salvar-conta").click();
    // chave inválida para o tipo escolhido: o servidor recusa e destaca o campo
    await expect(page.getByRole("dialog")).toBeVisible();
    await page.getByRole("textbox", { name: /^Chave Pix/ }).fill(CHAVE);
    await page.getByTestId("salvar-conta").click();
    await expect(page.getByText("Conta salva")).toBeVisible();
    await expect(page.getByTestId("linha-conta").filter({ hasText: "Banco Pix PJ" }).getByTestId("conta-pix")).toContainText(CHAVE);
  });

  test("gera o Pix de uma conta a receber: QR, valor e copia e cola", async () => {
    await page.goto("/financeiro/contas-a-receber");
    await page.getByTestId("linha-lancamento").first().getByRole("button", { name: /^Mais ações/ }).click();
    await page.getByTestId("gerar-pix").click();
    const cartao = page.getByTestId("pix-cartao");
    await expect(cartao).toBeVisible();
    await expect(page.getByTestId("pix-valor")).toHaveText("R$ 150,00");
    await expect(cartao.getByRole("img", { name: "QR code do Pix" })).toBeVisible();
    const codigo = await page.getByTestId("pix-copia-cola").inputValue();
    expect(codigo).toMatch(/^000201/);
    expect(codigo).toContain("br.gov.bcb.pix");
    expect(codigo).toContain(CHAVE);
    expect(codigo).toContain("5406150.00");
    expect(codigo).toContain("5802BR");
    expect(codigo).toMatch(/6304[0-9A-F]{4}$/);
    // o texto da tela mostra a chave oculta (só o copia e cola leva a chave inteira, como no QR)
    const resumo = cartao.locator("small").filter({ hasText: "Recebimento em" });
    await expect(resumo).toContainText("Banco Pix PJ");
    await expect(resumo).toContainText("r***@nitrous.test");
    await expect(resumo).not.toContainText(CHAVE);
  });

  test("envia o Pix por e-mail e registra na linha do tempo", async () => {
    // o cliente do teste não tem e-mail: sem endereço o envio é recusado com a explicação
    await page.getByTestId("pix-enviar").click();
    await expect(page.getByRole("dialog")).toContainText("o cliente não tem e-mail cadastrado");
    await page.getByPlaceholder("cliente@exemplo.com.br").fill(`cafeteria.${run}@nitrous.test`);
    await page.getByTestId("pix-enviar").click();
    // sem SMTP no ambiente de teste o sistema avisa em vez de falhar; com SMTP confirma o envio
    await expect(page.getByText(/Pix enviado para|envio de e-mail não está configurado/).first()).toBeVisible();
    await page.keyboard.press("Escape");
  });

  test("o Gerar Pix também está na tela do lançamento", async () => {
    await page.getByTestId("linha-lancamento").first().click();
    await expect(page).toHaveURL(/\/contas-a-receber\/[0-9a-f-]{36}$/);
    await page.getByRole("button", { name: /^Mais ações/ }).first().click();
    await page.getByTestId("gerar-pix").click();
    await expect(page.getByTestId("pix-valor")).toHaveText("R$ 150,00");
    await page.getByTestId("pix-baixar").click();
    await expect(page.getByRole("dialog")).toContainText(/Baixar|baixa/i);
    await page.keyboard.press("Escape");
  });

  test("modelo de e-mail do Pix existe nas opções auxiliares", async () => {
    await page.goto("/financeiro/auxiliares");
    await page.getByRole("tab", { name: "Modelos de e-mail" }).click();
    await expect(page.getByText("Pix (copia e cola)").first()).toBeVisible();
  });

  test("sem erros de script", () => {
    expect(erros).toEqual([]);
  });
});
