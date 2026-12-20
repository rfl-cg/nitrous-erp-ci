import { empresaPorApi } from "./helpers/api-empresa";
import { SENHA } from "./helpers/empresa";
import { avisoDeErro } from "./helpers/aviso";
import { expect, test } from "@playwright/test";
import { verificaNaTela, emTodasAsLarguras } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

test("duas abas editam situações de compra e orçamento", async ({
  browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor,
}) => {
  test.setTimeout(TEMPO.fluxo);
  const tamanho = viewport ?? { width: 1366, height: 768 };
  const opcoes = { baseURL, viewport: tamanho, isMobile, hasTouch, deviceScaleFactor };
  const primeira = await browser.newPage(opcoes);
  const segunda = await browser.newPage(opcoes);
  try {
    const { email, post } = await empresaPorApi(primeira.request, { prefixo: "situacoes", empresa: "Loja Edições de Situações", nome: "Admin Situações" }, test.info());
    await post("/primeiro-acesso/encerrar", { acao: "dispensar" });
    const casos = [
      { rota: "/estoque/auxiliares", api: "/situacoes-compra", dados: { lancamento: "nao" } },
      { rota: "/vendas/auxiliares", api: "/situacoes-pedido/orcamento", dados: {} },
    ];
    for (const caso of casos) {
      await post(caso.api, { nome: "Situação original", cor: "cinza", ...caso.dados });
    }

    for (const pagina of [primeira, segunda]) {
      const sessao = await pagina.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
      expect(sessao.ok(), await sessao.text()).toBeTruthy();
    }

    for (const caso of casos) {
      await Promise.all([primeira.goto(caso.rota), segunda.goto(caso.rota)]);
      for (const pagina of [primeira, segunda]) {
        await pagina.getByRole("button", { name: "Editar Situação original", exact: true }).click();
        await expect(pagina.getByLabel("Nome da situação")).toHaveValue("Situação original");
      }
      await segunda.getByLabel("Nome da situação").fill("Edição ainda aberta na segunda aba");
      await primeira.getByLabel("Nome da situação").fill("Edição salva na primeira aba");
      await primeira.getByTestId("salvar-situacao").click();
      await expect(primeira.getByLabel("Nome da situação")).toHaveCount(0);

      await segunda.getByTestId("salvar-situacao").click();
      const aviso = avisoDeErro(segunda, "Este registro mudou desde que você abriu.");
      await expect(aviso).toBeVisible();
      await expect(segunda.getByText("Este registro mudou desde que você abriu.")).toHaveCount(1);
      await expect(segunda.getByLabel("Nome da situação")).toHaveValue("Edição ainda aberta na segunda aba");
      const recarregar = aviso.getByRole("button", { name: "Recarregar" });
      await emTodasAsLarguras(segunda, async () => {
        await verificaNaTela(recarregar, "Ação Recarregar");
      }, { larguras: hasTouch ? [tamanho.width] : [1366, 1920], altura: tamanho.height });
      await recarregar.click();
      await expect(segunda.getByLabel("Nome da situação")).toHaveValue("Edição salva na primeira aba");
    }
  } finally {
    await Promise.all([primeira.close(), segunda.close()]);
  }
});
