import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { SENHA } from "./helpers/empresa";
import { avisoDeErro } from "./helpers/aviso";
import { verificaNaTela, emTodasAsLarguras } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

test("duas abas editam funcionário, loja e configuração fiscal", async ({
  browser, baseURL, viewport, isMobile, hasTouch, deviceScaleFactor,
}) => {
  test.setTimeout(TEMPO.fluxo);
  const tamanho = viewport ?? { width: 1366, height: 900 };
  const opcoes = { baseURL, viewport: tamanho, isMobile, hasTouch, deviceScaleFactor };
  const primeira = await browser.newPage(opcoes);
  const segunda = await browser.newPage(opcoes);
  try {
    const { email, chamar, post } = await empresaPorApi(primeira.request, { prefixo: "versao-parte-a", empresa: "Loja de edição concorrente", nome: "Admin Versão" }, test.info());
    await post("/primeiro-acesso/encerrar", { acao: "dispensar" });
    const [loja] = await chamar("GET", "/lojas/gestao");
    const { id } = await post("/funcionarios", { nome: "Funcionário original", lojas: [loja.id], acesso: { permitir: false } });
    for (const pagina of [primeira, segunda]) {
      const sessao = await pagina.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
      expect(sessao.ok(), await sessao.text()).toBeTruthy();
    }

    const lojaDialogo = (p: Page) => p.getByRole("dialog", { name: "Editar loja" });
    const abrirLoja = async (p: Page) => {
      await p.getByRole("button", { name: "Editar", exact: true }).click();
    };
    const casos = [
      {
        rota: `/cadastros/funcionarios/${id}`,
        campo: (p: Page) => p.getByTestId("func-nome"),
        salvar: (p: Page) => p.getByRole("button", { name: "Salvar funcionário" }),
        inicial: "Funcionário original",
        sucesso: "Funcionário atualizado",
      },
      {
        rota: "/configuracoes/lojas",
        abrir: abrirLoja,
        abrirAposRecarregar: abrirLoja,
        campo: (p: Page) => lojaDialogo(p).getByLabel(/^Nome\b/),
        salvar: (p: Page) => lojaDialogo(p).getByRole("button", { name: "Salvar", exact: true }),
        inicial: loja.nome as string,
        sucesso: "Loja atualizada.",
      },
      {
        rota: "/fiscal/auxiliares?aba=configuracoes",
        campo: (p: Page) => p.getByRole("textbox", { name: "Razão social", exact: true }),
        salvar: (p: Page) => p.getByTestId("salvar-config-fiscal"),
        inicial: "",
        sucesso: "Configurações fiscais salvas",
      },
    ];
    for (const caso of casos) {
      await test.step(caso.rota, async () => {
        await Promise.all([primeira.goto(caso.rota), segunda.goto(caso.rota)]);
        for (const pagina of [primeira, segunda]) {
          await caso.abrir?.(pagina);
          await expect(caso.campo(pagina)).toHaveValue(caso.inicial);
        }
        await caso.campo(segunda).fill("Rascunho da segunda aba");
        await caso.campo(primeira).fill("Edição salva na primeira aba");
        await caso.salvar(primeira).click();
        await expect(primeira.getByRole("status").filter({ hasText: caso.sucesso })).toBeVisible();

        await caso.salvar(segunda).click();
        const aviso = avisoDeErro(segunda, "Este registro mudou desde que você abriu.");
        await expect(aviso).toBeVisible();
        await expect(caso.campo(segunda)).toHaveValue("Rascunho da segunda aba");
        const recarregar = aviso.getByRole("button", { name: "Recarregar" });
        await emTodasAsLarguras(segunda, async () => {
          await verificaNaTela(recarregar, "Ação Recarregar");
        }, { larguras: hasTouch ? [tamanho.width] : [1366, 1920], altura: tamanho.height });
        await recarregar.click();
        await caso.abrirAposRecarregar?.(segunda);
        await expect(caso.campo(segunda)).toHaveValue("Edição salva na primeira aba");
      });
    }
  } finally {
    await Promise.all([primeira.close(), segunda.close()]);
  }
});
