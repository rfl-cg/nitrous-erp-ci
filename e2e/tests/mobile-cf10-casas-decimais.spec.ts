import { expect, test } from "@playwright/test";
import { ateRevisar, continuar, escolherCliente } from "./helpers/pedido-passos";
import { semRolagemLateral, emTodasAsLarguras } from "./helpers/layout";
import { emailUnico, cadastrarEmpresa, SENHA } from "./helpers/empresa";
import { escolherOpcaoToque } from "./helpers/campos";
import { TEMPO } from "./helpers/tempos";

test("Gerais configura a precisão da venda", async ({ browser, baseURL, viewport, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage({ baseURL, viewport, isMobile, hasTouch });
  try {
    const email = emailUnico("cf10", info);
    await cadastrarEmpresa(page, "Precisão CF-10", email, { nome: "Admin", senha: SENHA });

    await page.goto("/configuracoes/gerais");
    await page.getByLabel("Casas decimais nas quantidades").selectOption("4");
    await page.getByLabel("Casas decimais nos valores").selectOption("4");
    await page.getByRole("button", { name: "Salvar configurações" }).click();
    await expect(page.getByText("Configurações salvas.")).toBeVisible();
    await page.reload();
    if (hasTouch) {
      for (const rotulo of ["Casas decimais nas quantidades", "Casas decimais nos valores"]) {
        expect(await page.getByLabel(rotulo).evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
      }
    }
    await expect(page.getByLabel("Casas decimais nas quantidades")).toHaveValue("4");
    await expect(page.getByLabel("Casas decimais nos valores")).toHaveValue("4");

    const larguras = hasTouch ? [viewport!.width] : [1920, 1366];
    await emTodasAsLarguras(page, async ({ width, tema }) => {
      await expect(page.getByLabel("Casas decimais nas quantidades")).toBeVisible();
      await expect(page.getByLabel("Casas decimais nos valores")).toBeVisible();
      await semRolagemLateral(page, { referencia: "dispositivo" });
      await page.screenshot({ path: info.outputPath(`gerais-${width}-${tema}.png`), fullPage: true });
    }, { larguras, altura: viewport?.height ?? 900 });

    const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
    expect(login.ok(), await login.text()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
    const lojas = await page.request.get("/v1/lojas", { headers });
    const [loja] = await lojas.json();
    const cliente = await page.request.post("/v1/clientes", { headers, data: { tipo_pessoa: "PJ", nome: "Cliente Precisão", razao_social: "Cliente Precisão Ltda" } });
    expect(cliente.ok(), await cliente.text()).toBeTruthy();
    const produto = await page.request.post("/v1/produtos", { headers, data: { nome: "Produto Precisão", custo: "3.1234", lojas: [{ loja_id: loja.id, atual: "8" }] } });
    expect(produto.ok(), await produto.text()).toBeTruthy();

    await page.goto("/vendas/novo");
    await escolherCliente(page, "Cliente Precisão");
    await continuar(page); // LX-20: os produtos ficam no passo 2
    await escolherOpcaoToque(page, hasTouch, "Buscar produto por nome, código ou leitor", "Produto Precisão");
    await page.getByLabel("Quantidade de Produto Precisão").fill("1,2345");
    await page.getByLabel("Valor de Produto Precisão", { exact: true }).fill("10,1234");
    await expect(page.getByTestId("total-pedido")).toHaveText("R$ 12,50");
    if (hasTouch) {
      for (const campo of [page.getByLabel("Quantidade de Produto Precisão"), page.getByLabel("Valor de Produto Precisão", { exact: true })]) {
        expect(await campo.evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
      }
    }
    await ateRevisar(page);
    await page.getByTestId("salvar-pedido").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Venda nº");
    // UX-20: a leitura da venda usa as mesmas casas da digitação (unitário e quantidade); o total segue em centavos
    await page.getByRole("tab", { name: "Itens" }).click();
    await expect(page.getByText(/Valor: R\$\s10,1234/)).toBeVisible();
    await expect(page.getByText(/Quantidade: 1,2345/)).toBeVisible();
    // UX-20: o mesmo documento impresso (A4 e cupom) mostra a quantidade e o unitário com as casas configuradas; o total fica em centavos
    const vendaId = page.url().match(/\/vendas\/([0-9a-f-]{36})/)?.[1];
    expect(vendaId, "id da venda na URL").toBeTruthy();
    await page.addInitScript(() => { window.print = () => {}; }); // a impressão agendada não abre o diálogo do navegador
    await page.goto(`/imprimir/venda?ids=${vendaId}`);
    const a4 = page.locator("table").filter({ hasText: "Produto Precisão" });
    await expect(a4).toContainText("1,2345");
    await expect(a4).toContainText(/R\$\s10,1234/);
    await page.goto(`/imprimir/cupom?id=${vendaId}`);
    await expect(page.getByText("CUPOM NÃO FISCAL")).toBeVisible();
    await expect(page.getByText(/1,2345\s+(?:\S+\s+)?×\s+R\$\s10,1234/)).toBeVisible(); // a unidade pode vir vazia
  } finally {
    await page.close();
  }
});
