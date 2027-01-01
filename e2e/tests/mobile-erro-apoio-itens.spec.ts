// UX-47: as consultas de apoio de itens (lojas, unidades, grupos, tabelas de preço, grades, campos extras, casas decimais) que falham
// mostram UMA faixa para o conjunto («Não foi possível carregar as lojas, os grupos de produtos e as tabelas de preço.»), não uma por
// consulta e não o campo vazio como se não houvesse cadastro. O «Tentar de novo» refaz as que falharam e a faixa some; com a API no
// ar, não aparece. Telas-tipo: o formulário do produto novo (ItemForm), a lista de produtos (ItensLista) e a seção «Valores de venda»
// de Opções auxiliares (a lista própria + a faixa das lojas). O formulário abre mesmo com as lojas em 500 (antes girava sem fim) e as
// lojas entram sozinhas, marcadas, quando o «Tentar de novo» traz a consulta.
// Computador e os perfis de toque (a regra vem de `perfil(info)`); o alvo do «Tentar de novo» tem 44 px no toque.
import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa } from "./helpers/empresa";
import { falharLista } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, verificaLayout, verificaNaTela } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

const LOJAS = /\/v1\/lojas(\?|$)/;
const GRUPOS = /\/v1\/grupos-produtos(\?|$)/;
const TABELAS = /\/v1\/tabelas-preco(\?|$)/;
const GERAIS = /\/v1\/configuracoes\/gerais(\?|$)/;

const faixa = (page: Page) => page.getByTestId("erro-opcoes");

test("itens: o formulário do produto novo com lojas, grupos e tabelas em 500 mostra UMA faixa com os três nomes", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { toque } = perfil(info);
  await cadastrarEmpresa(page, "Erro Apoio Itens", `tdapoioi.${info.project.name}.${Date.now()}@nitrous.test`);

  await test.step("com a API no ar não há faixa", async () => {
    await page.goto("/itens/produtos/novo");
    await expect(page.getByTestId("nome")).toBeVisible();
    await expect(faixa(page)).toHaveCount(0);
  });

  await test.step("três consultas caem: uma faixa só, e o formulário abre", async () => {
    // roteiro:erro-lista:ok várias consultas de apoio caem juntas e a faixa é uma só: não é o passo de uma lista (CasoDeErro)
    const rotas = await Promise.all([LOJAS, GRUPOS, TABELAS].map((r) => falharLista(page, r, 1)));
    await page.goto("/itens/produtos/novo");
    // as lojas falharam: o formulário não fica girando sem fim (antes ele esperava as lojas)
    await expect(page.getByTestId("nome")).toBeVisible();
    await expect(faixa(page)).toHaveCount(1);
    await expect(faixa(page)).toContainText("Não foi possível carregar as lojas, os grupos de produtos e as tabelas de preço.");
    await verificaNaTela(faixa(page), "faixa de apoio do formulário do produto");
    const tentar = faixa(page).getByRole("button", { name: "Tentar novamente" });
    if (toque) {
      conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);
      await verificaLayout(page);
    }
    await tentar.click();
    await expect(faixa(page)).toHaveCount(0);
    for (const r of rotas) {
      expect(r.falhas()).toBe(1);
      await r.parar();
    }
    // as lojas que chegaram depois entram marcadas, como num formulário que abriu com a API no ar: o salvar não muda
    await expect(page.getByText("1 de 1 selecionadas")).toBeAttached();
  });
});

test("itens: a configuração das casas decimais que falha avisa na faixa e o formulário segue com o padrão", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  await cadastrarEmpresa(page, "Erro Apoio Casas", `tdapoioc.${info.project.name}.${Date.now()}@nitrous.test`);
  // roteiro:erro-lista:ok a configuração falha sozinha e a faixa nomeia só ela: não é o passo de uma lista (CasoDeErro)
  const g = await falharLista(page, GERAIS, 1);
  await page.goto("/itens/produtos/novo");
  await expect(page.getByTestId("nome")).toBeVisible();
  await expect(faixa(page)).toHaveCount(1);
  await expect(faixa(page)).toContainText("Não foi possível carregar as casas decimais.");
  await faixa(page).getByRole("button", { name: "Tentar novamente" }).click();
  await expect(faixa(page)).toHaveCount(0);
  expect(g.falhas()).toBe(1);
  await g.parar();
});

test("itens: a lista de produtos com as lojas e as tabelas de preço em 500 mostra UMA faixa; «Tentar de novo» refaz e a faixa some", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { toque } = perfil(info);
  await cadastrarEmpresa(page, "Erro Apoio Lista", `tdapoiol.${info.project.name}.${Date.now()}@nitrous.test`);
  // roteiro:erro-lista:ok várias consultas de apoio caem juntas e a faixa é uma só: não é o passo de uma lista (CasoDeErro)
  const rotas = await Promise.all([LOJAS, TABELAS].map((r) => falharLista(page, r, 1)));
  await page.goto("/itens/produtos");
  await expect(page.getByTestId("busca-lista")).toBeVisible();
  await expect(faixa(page)).toHaveCount(1);
  await expect(faixa(page)).toContainText("Não foi possível carregar as lojas e as tabelas de preço.");
  await verificaNaTela(faixa(page), "faixa de apoio da lista de produtos");
  const tentar = faixa(page).getByRole("button", { name: "Tentar novamente" });
  if (toque) {
    conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);
    await verificaLayout(page);
  }
  await tentar.click();
  await expect(faixa(page)).toHaveCount(0);
  for (const r of rotas) {
    expect(r.falhas()).toBe(1);
    await r.parar();
  }
});

test("itens: «Valores de venda» com as tabelas em 500 mostra o erro da lista e, com as lojas em 500, a faixa das lojas", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  await cadastrarEmpresa(page, "Erro Apoio Valores", `tdapoiov.${info.project.name}.${Date.now()}@nitrous.test`);

  await test.step("as tabelas caem: «Não foi possível carregar os valores de venda», não a lista vazia", async () => {
    // roteiro:erro-lista:ok o passo da lista própria é conferido aqui em linha: o erro da lista e o «Tentar de novo» (CasoDeErro cobre as demais telas)
    const t = await falharLista(page, TABELAS, 1);
    await page.goto("/itens/auxiliares");
    const alerta = page.getByRole("alert").filter({ hasText: "Não foi possível carregar os valores de venda" });
    await expect(alerta).toBeVisible();
    await alerta.getByRole("button", { name: "Tentar novamente" }).click();
    await expect(alerta).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Novo valor de venda" })).toBeVisible();
    expect(t.falhas()).toBe(1);
    await t.parar();
  });

  await test.step("as lojas caem: faixa das lojas; «Tentar de novo» refaz", async () => {
    // roteiro:erro-lista:ok as lojas são apoio da tela, não a lista: a faixa e o «Tentar de novo» (CasoDeErro não cobre o apoio)
    const l = await falharLista(page, LOJAS, 1);
    await page.goto("/itens/auxiliares");
    await expect(faixa(page)).toHaveCount(1);
    await expect(faixa(page)).toContainText("Não foi possível carregar as lojas.");
    await faixa(page).getByRole("button", { name: "Tentar novamente" }).click();
    await expect(faixa(page)).toHaveCount(0);
    expect(l.falhas()).toBe(1);
    await l.parar();
  });
});
