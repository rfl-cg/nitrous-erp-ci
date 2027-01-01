import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { abrirParteDoItem } from "./helpers/cadastro";

// TAG-01: tags do produto (mesmo motor das etiquetas de cliente). Roda no computador e nos perfis de toque.
// Cria a tag na ficha do produto, vincula, e filtra a lista de produtos pela tag.

test("tags de produto: cadastro na ficha, vínculo e filtro da lista", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque: touch, celular } = perfil(info);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "tag", empresa: "Tags E2E", nome: "Dono Tags", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const un = unidades.find((u: { sigla: string }) => u.sigla === "UN") ?? unidades[0];
  const novo = (nome: string) => post("/produtos", { nome, unidade_id: un.id, custo: "5,00", despesas_acessorias: "0", valor_venda: "9,90", lojas: [{ loja_id: lojas[0].id, atual: "10" }] });
  const marcado = await novo("Camiseta Com Tag");
  await novo("Caneca Sem Tag");

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // ---- ficha: criar a tag e vincular ----
  await page.goto(`/itens/produtos/${marcado.id}/editar`);
  const secao = page.locator("#s-tags");
  await abrirParteDoItem(page, "Detalhes"); // CEL-09B: no celular o cadastro é em partes
  await secao.scrollIntoViewIfNeeded();
  await expect(secao.getByText("Nenhuma tag vinculada.")).toBeVisible();
  await secao.getByText("Gerenciar tags").click();
  await secao.getByLabel("Nome da tag").fill("Verão");
  await secao.getByRole("button", { name: "Criar tag" }).click();
  await expect(secao.getByLabel("Vincular tag")).toBeEnabled();
  await secao.getByLabel("Vincular tag").selectOption({ label: "Verão" });
  await expect(secao.getByRole("button", { name: "Remover tag Verão" })).toBeVisible();
  await verificaLayout(page, { minimo: touch ? 44 : 0 });

  // ---- lista: o filtro «Tag» deixa só o produto marcado ----
  await page.goto("/itens/produtos");
  await expect(page.getByText("Caneca Sem Tag")).toBeVisible();
  if (celular) {
    await page.getByRole("button", { name: /^Filtros/ }).click();
    const dlg = page.getByRole("dialog", { name: "Filtrar produtos" });
    await dlg.getByLabel("Tag", { exact: true }).selectOption({ label: "Verão" });
    await dlg.getByRole("button", { name: "Aplicar filtros", exact: true }).click();
  } else {
    await page.getByRole("button", { name: "Tag", exact: true }).click(); // /Tag/ pegava o seletor de loja («Tags E2E»)
    await page.getByRole("button", { name: "Verão" }).click();
  }
  await expect(page.getByText("Camiseta Com Tag").first()).toBeVisible();
  await expect(page.getByText("Caneca Sem Tag")).toHaveCount(0);
  await verificaLayout(page, { minimo: touch ? 44 : 0 });

  // ---- lote: menu «Tags» com alvos de toque de 44 px ----
  await page.getByRole("button", { name: "Limpar filtros" }).first().click();
  if (celular) {
    await page.getByRole("button", { name: "Mais", exact: true }).click();
    await page.getByRole("button", { name: "Selecionar", exact: true }).click();
    await page.getByRole("checkbox", { name: "Selecionar Caneca Sem Tag" }).click();
    const acoesLote = page.getByTestId("rodape-tarefa").getByRole("button", { name: "Ações em lote", exact: true });
    await expect(acoesLote).not.toHaveAttribute("aria-disabled", "true");
    await acoesLote.click();
    await page.getByRole("button", { name: "Tags", exact: true }).click();
  } else {
    const seleciona = page.getByRole("button", { name: "Selecionar", exact: true });
    if (await seleciona.isVisible()) await seleciona.click(); // lista em cartões: a seleção é ligada à mão
    await page.getByLabel("Selecionar Caneca Sem Tag").check();
    const acoes = page.getByTestId("lote-acoes");
    if (await acoes.isVisible()) {
      await acoes.click();
    } else {
      await page.getByRole("button", { name: "Tags", exact: true }).click();
    }
  }
  const acrescentar = page.getByRole("button", { name: "Verão", exact: true }).first();
  await expect(acrescentar).toBeVisible();
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  await acrescentar.click();
  await expect(page.getByText(/Tag adicionada a 1 produto/)).toBeVisible();

  // ---- público de marketing: condição «Compraram produtos com a tag» ----
  await page.goto("/marketing/promocoes");
  await page.getByRole("combobox", { name: "Tipo de condição" }).selectOption("tag_produto");
  await page.getByRole("button", { name: "Adicionar condição" }).click();
  await page.getByRole("combobox", { name: "Tag do produto", exact: true }).selectOption({ label: "Verão" });
  await expect(page.getByLabel("Comprou nos últimos meses")).toHaveValue("12");
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
});
