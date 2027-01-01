import { expect, test, type Page } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// A11Y-21: a lista tem nome para o leitor de tela (`rotulo` da TabelaResponsiva, ui/ListaCartoes.tsx). No computador e no tablet
// (>= 768 px) a <table> leva o nome («Clientes»); no celular (< 768 px) a lista vira cartões e o contêiner (um <section>, role region)
// leva o mesmo nome. O perfil vem do toque e da janela, não do nome do projeto. O arquivo se chama `mobile-…` para rodar também nos perfis de toque.

async function conferirNome(page: Page, celular: boolean, nome: string) {
  if (celular) {
    const cartoes = page.getByRole("region", { name: nome, exact: true });
    await expect(cartoes).toBeVisible();
    await expect(cartoes).toHaveClass(/lista-cartoes/);
  } else {
    await expect(page.getByRole("table", { name: nome, exact: true })).toBeVisible();
    await expect(page.getByRole("region", { name: nome, exact: true })).toHaveCount(0);
  }
}

test("a lista de clientes, fornecedores e produtos tem nome acessível (tabela no computador e no tablet, cartões no celular)", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { celular } = perfil(info);
  const email = emailUnico("a11y.tabelas", info);
  await cadastrarEmpresa(page, "Nome Tabelas A11Y", email, { nome: "Admin Tabelas" });
  const { get, post } = await apiLogada(page.request, email);
  const lojaId = ((await get("/lojas")) as { id: string }[])[0].id;
  await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Nome Tabela" });
  await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Nome Tabela", razao_social: "Fornecedor Nome Tabela Ltda" });
  await post("/produtos", { nome: "Produto Nome Tabela", custo: "10,00", lojas: [{ loja_id: lojaId, atual: "5" }] });

  await page.goto("/cadastros/clientes");
  await expect(page.getByText("Cliente Nome Tabela").first()).toBeVisible();
  // CEL-04: no celular os cadastros são a lista de agenda, com uma lista com nome por letra («Clientes: C»)
  const conferirCadastro = async (nome: string) => {
    if (!celular) return conferirNome(page, celular, nome);
    await expect(page.getByRole("list", { name: new RegExp(`^${nome}(:|$)`) }).first()).toBeVisible();
    await expect(page.getByRole("table")).toHaveCount(0);
  };
  await conferirCadastro("Clientes");

  await page.goto("/cadastros/fornecedores");
  await expect(page.getByText("Fornecedor Nome Tabela").first()).toBeVisible();
  await conferirCadastro("Fornecedores");

  await page.goto("/itens/produtos");
  await expect(page.getByText("Produto Nome Tabela").first()).toBeVisible();
  if (celular) {
    await expect(page.getByRole("navigation", { name: "Grupos de produtos", exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Exibir em lista", exact: true }).click();
    await expect(page.getByRole("list", { name: "Produtos", exact: true })).toBeVisible();
  } else {
    await conferirNome(page, celular, "Produtos");
  }
});
