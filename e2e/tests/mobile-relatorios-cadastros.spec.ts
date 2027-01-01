import { expect, test } from "@playwright/test";
import { semEstouroEmTodas } from "./helpers/layout";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { abrirColunas } from "./helpers/relatorios";

// R-07: cadastros e aniversariantes nos perfis desktop, celular e tablet.

test("R-07 gera cadastros e aniversariantes", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  try {
    const email = emailUnico("r07", test.info());
    await cadastrarEmpresa(page, "Relatório Estoque", email, { nome: "Admin R07" });
    const { get, post } = await apiLogada(page.request, email);
    const me = await get("/auth/me");
    await post("/produtos", { nome: "Produto R07", custo: "10,00", lojas: [{ loja_id: me.loja_atual.id }] });
    await post("/clientes", { tipo_pessoa: "PF", nome: "Aniversariante R07", documento: "52998224725", data_nascimento: "2000-02-29" });
    await page.goto("/relatorios/cadastros");
    for (const id of ["fornecedores", "transportadoras", "funcionarios", "produtos", "servicos", "aniversariantes"]) await expect(page.getByTestId(`relatorio-${id}`)).toBeVisible();
    await page.getByTestId("relatorio-produtos").click();
    await expect(page.getByTestId("rel-tabela")).toContainText("Produto R07");
    await abrirColunas(page);
    await expect(page.getByTestId("rel-colunas-painel")).toContainText("CEST");
    await page.keyboard.press("Escape");
    await expect(page.getByTestId("rel-colunas-painel")).toBeHidden();
    await page.getByTestId("rel-exportar").click();
    const csv = page.waitForEvent("download");
    await page.getByTestId("rel-exportar-csv").click();
    expect((await csv).suggestedFilename()).toContain("relatorio-produtos");
    await page.goto("/relatorios/cadastros/aniversariantes");
    await page.getByTestId("rel-busca").click();
    await page.getByTestId("filtro-mes").selectOption("2");
    await page.getByTestId("rel-gerar").click();
    await expect(page.getByTestId("rel-tabela")).toContainText("Aniversariante R07");
    // Sem estouro horizontal em nenhuma largura, nos dois temas
    await semEstouroEmTodas(page);
  } finally {
    await page.close();
  }
});

// Campo personalizado como coluna e filtro: o que se digita vale como no cadastro («nao» acha «Não»).
test("campo personalizado é coluna e filtro do relatório", async ({ browser }) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const page = await browser.newPage();
  try {
    const email = emailUnico("r07x", test.info());
    await cadastrarEmpresa(page, "Relatório Campo", email, { nome: "Admin R07" });
    const { post } = await apiLogada(page.request, email);
    const campo = await post("/campos-extras", { entidade: "cliente", nome: "Cartão de pontos", tipo: "sim_nao" });
    await post("/clientes", { tipo_pessoa: "PF", nome: "Com Fidelidade", documento: "52998224725", campos_extras: { [campo.id]: "sim" } });
    await post("/clientes", { tipo_pessoa: "PF", nome: "Sem Fidelidade", documento: "11144477735", campos_extras: { [campo.id]: "nao" } });
    await page.goto("/relatorios/cadastros/clientes");
    const tabela = page.getByTestId("rel-tabela");
    await expect(page.getByTestId("rel-total")).toContainText("2 resultados");
    await abrirColunas(page);
    await page.getByTestId(`coluna-extra_${campo.id.replaceAll("-", "")}`).check();
    await page.keyboard.press("Escape");
    await page.getByTestId("rel-busca").click();
    await page.getByTestId("filtro-campo_extra").selectOption(campo.id);
    await page.getByTestId("filtro-valor_extra").fill("nao");
    await page.getByTestId("rel-gerar").click();
    await expect(page.getByTestId("rel-total")).toContainText("1 resultado");
    // cabeçalho na tabela, rótulo no cartão do celular
    await expect(tabela).toContainText("Sem Fidelidade");
    await expect(tabela).toContainText("Cartão de pontos");
    await expect(tabela).toContainText("Não");
    await expect(tabela).not.toContainText("Com Fidelidade");
    await semEstouroEmTodas(page);
  } finally {
    await page.close();
  }
});
