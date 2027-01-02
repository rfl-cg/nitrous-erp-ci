import { expect, test } from "@playwright/test";
import { abrirDados, ateRevisar, continuar, escolherCliente } from "./helpers/pedido-passos";
import { semRolagemLateral, aplicarTema } from "./helpers/layout";
import { emailUnico, cadastrarEmpresa } from "./helpers/empresa";
import { escolherOpcaoToque } from "./helpers/campos";
import { ehCelular } from "./helpers/navegacao";

test("cadastra uma campanha, atribui uma venda e consulta o ROI", async ({ browser, baseURL, viewport, isMobile, hasTouch }, info) => {
  const page = await browser.newPage({ baseURL, viewport, isMobile, hasTouch, locale: "pt-BR", timezoneId: "America/Sao_Paulo" });
  const email = emailUnico("roi", info);
  const senha = "senha-roi-e2e-123";
  try {
    await cadastrarEmpresa(page, "Loja de ROI", email, { nome: "Admin de ROI", senha });

    const login = await page.request.post("/v1/auth/login", { data: { email, senha } });
    expect(login.ok(), await login.text()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
    const lojas = await page.request.get("/v1/lojas", { headers });
    expect(lojas.ok()).toBeTruthy();
    const loja = (await lojas.json())[0].id;
    const cliente = await page.request.post("/v1/clientes", { headers, data: { nome: "Cliente ROI", tipo_pessoa: "PF" } });
    expect(cliente.ok(), await cliente.text()).toBeTruthy();
    const produto = await page.request.post("/v1/produtos", { headers, data: {
      nome: "Produto ROI", custo: "100.00", valor_venda: "200.00", lojas: [{ loja_id: loja, atual: "5" }],
    } });
    expect(produto.ok(), await produto.text()).toBeTruthy();

    await page.goto("/marketing/campanhas");
    await page.getByRole("button", { name: "Nova campanha" }).click();
    await page.getByLabel("Nome", { exact: true }).fill("Campanha ROI");
    await page.getByLabel("Canal", { exact: true }).fill("Instagram");
    await page.getByLabel("Descrição do custo").fill("Anúncio");
    await page.getByLabel("Valor do custo").fill("10");
    await page.getByRole("button", { name: "Salvar campanha" }).click();
    // CEL-16B: no celular a linha inteira abre a campanha
    await expect((await ehCelular(page)) ? page.getByTestId("linha-campanha-roi").filter({ hasText: "Campanha ROI" }) : page.getByRole("button", { name: "Abrir campanha Campanha ROI" })).toBeVisible();

    await page.goto("/vendas/novo?completo=1");
    await escolherCliente(page, "Cliente ROI");
    await abrirDados(page); // LX-20: «Campanha» fica em «Dados da venda», no passo 1
    await escolherOpcaoToque(page, hasTouch, "Buscar campanha", "Campanha ROI", "Campanha ROI");
    await continuar(page);
    await escolherOpcaoToque(page, hasTouch, "Buscar produto por nome, código ou leitor", "Produto ROI", "Produto ROI");
    await page.getByLabel("Valor de Produto ROI", { exact: true }).fill("200");
    await ateRevisar(page); // a situação já vem «Concretizada»
    await page.getByTestId("salvar-pedido").click();
    await expect(page.getByRole("heading", { level: 1 })).toContainText("Venda nº");

    await page.goto("/relatorios/roi");
    await expect(page.getByRole("heading", { name: "Retorno sobre investimento" })).toBeVisible();
    const tabela = page.getByRole("table", { name: "Resultado do ROI" });
    await expect(tabela.getByRole("row", { name: /Campanha ROI/ })).toContainText("R$ 10,00");
    await expect(tabela.getByRole("row", { name: /Campanha ROI/ })).toContainText("900,00%");
    for (const tema of ["light", "dark"]) {
      await aplicarTema(page, tema);
      await semRolagemLateral(page, { referencia: "janela" });
      if (!hasTouch) {
        for (const width of [1920, 1366]) {
          await page.setViewportSize({ width, height: 900 });
          await semRolagemLateral(page, { referencia: "janela" });
        }
      }
    }
    for (const aba of ["Promoções", "Compras"]) {
      await page.getByRole("main").getByRole("button", { name: aba, exact: true }).click();
      await expect(page.getByText("Nenhum investimento encontrado no período.")).toBeVisible();
    }
  } finally {
    await page.close();
  }
});
