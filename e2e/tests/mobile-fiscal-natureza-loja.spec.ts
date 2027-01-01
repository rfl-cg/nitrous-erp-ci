import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { conferirAlturaDeToque, emTodasAsLarguras } from "./helpers/layout";

test("define, transfere e remove o padrão fiscal de uma loja", async ({ browser }, info) => {
  const { toque, celular } = perfil(info);
  const contexto = await contextoDoPerfil(browser, info, { viewportPadrao: { width: 1920, height: 1080 } });
  try {
    const page = await contexto.newPage();
    const email = emailUnico("fiscal.x49", info);
    await cadastrarEmpresa(page, "Fiscal por loja", email, { nome: "Admin fiscal" });

    const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
    expect(login.ok()).toBeTruthy();
    const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
    const me = await page.request.get("/v1/auth/me", { headers });
    expect(me.ok()).toBeTruthy();
    const lojaAtual = (await me.json()).loja_atual.nome as string;
    const criada = await page.request.post("/v1/lojas", { headers, data: { nome: "Filial Bahia" } });
    expect(criada.ok()).toBeTruthy();

    await page.goto("/fiscal/auxiliares");
    // CEL-15B: no celular tocar na linha da natureza abre a folha de edição
    const editar = (nome: string) =>
      celular
        ? page.getByTestId("linha-natureza").filter({ has: page.getByText(nome, { exact: true }) }).locator(".cel-linha-alvo").click()
        : page.getByRole("button", { name: `Editar ${nome}`, exact: true }).click();
    const dialogo = page.getByRole("dialog");
    const padrao = dialogo.getByLabel("Padrão em Filial Bahia", { exact: true });
    const salvar = async () => {
      await dialogo.getByTestId("salvar-natureza").click();
      await expect(dialogo).toBeHidden();
    };

    await editar("Venda balcão");
    await dialogo.getByRole("checkbox", { name: /Filial Bahia/ }).check();
    await expect(padrao).toHaveValue("");
    await emTodasAsLarguras(page, async ({ width: largura, tema }) => {
      await padrao.scrollIntoViewIfNeeded();
      const caixa = await padrao.boundingBox();
      expect(caixa!.x).toBeGreaterThanOrEqual(0);
      expect(caixa!.x + caixa!.width).toBeLessThanOrEqual(largura + 1);
      if (toque) {
        conferirAlturaDeToque(caixa!.height);
        expect(await padrao.evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
      }
      await page.screenshot({ path: info.outputPath(`natureza-${largura}-${tema}.png`) });
    }, { larguras: toque ? [page.viewportSize()!.width] : [1920, 1366], redimensionar: !toque });
    await padrao.selectOption("cupom_fiscal");
    await salvar();

    await editar("Venda balcão");
    await expect(padrao).toHaveValue("cupom_fiscal");
    await dialogo.getByRole("button", { name: "Cancelar", exact: true }).click();
    await editar("Venda de mercadoria");
    await dialogo.getByRole("checkbox", { name: /Filial Bahia/ }).check();
    await padrao.selectOption("cupom_fiscal");
    await salvar();

    await editar("Venda balcão");
    await expect(padrao).toHaveValue("");
    await expect(dialogo.getByLabel("Padrão", { exact: true })).toHaveValue("cupom_fiscal");
    await dialogo.getByRole("button", { name: "Cancelar", exact: true }).click();
    await editar("Venda de mercadoria");
    await expect(padrao).toHaveValue("cupom_fiscal");
    await padrao.selectOption("");
    await salvar();
    await editar("Venda de mercadoria");
    await expect(padrao).toHaveValue("");
    await dialogo.getByLabel(`Padrão em ${lojaAtual}`, { exact: true }).selectOption("venda");
    await salvar();
    await page.goto("/fiscal/nfce/novo");
    await expect(page.getByTestId("natureza").locator("option:checked")).toContainText("Venda balcão");

    await page.goto("/fiscal/auxiliares");
    await editar("Venda de mercadoria");
    await dialogo.getByLabel(`Padrão em ${lojaAtual}`, { exact: true }).selectOption("cupom_fiscal");
    await salvar();
    await page.goto("/fiscal/nfce/novo");
    await expect(page.getByTestId("natureza").locator("option:checked")).toContainText("Venda de mercadoria");
  } finally {
    await contexto.close();
  }
});
