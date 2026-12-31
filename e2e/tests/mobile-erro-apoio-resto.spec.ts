// UX-52: as consultas de apoio das pastas pequenas (cadastros, campo, relatórios; antes caladas) que falham mostram a faixa «Não foi
// possível carregar …» com «Tentar de novo», não o filtro ou a lista de opções vazia como se não houvesse cadastro. O «Tentar de novo»
// refaz só a que falhou e a faixa some; com a API no ar, não aparece. Telas-tipo: uma lista de cadastros (vendedores do filtro), o
// app de campo (percentuais da loja na Conta da venda; faixa curta, alvo de 44 px no toque) e um relatório (lojas do filtro).
// Computador e os perfis de toque; a regra vem de `perfil(info)`, não do nome do projeto.
import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa } from "./helpers/empresa";
import { falharLista, respostaProblema } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, verificaLayout, verificaNaTela } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { buscaDaLista } from "./helpers/cadastro";

const FUNCIONARIOS_ATIVOS = /\/v1\/funcionarios\?[^#]*ativo=true/;
const LOJAS = /\/v1\/lojas(\?|$)/;
const SIMULACAO = /\/v1\/vendas\/simulacao-item(\?|$)/;

const faixa = (page: Page) => page.getByTestId("erro-opcoes");

async function conferirFaixa(page: Page, texto: string, nome: string, toque: boolean) {
  await expect(faixa(page)).toHaveCount(1);
  await expect(faixa(page)).toContainText(texto);
  await verificaNaTela(faixa(page), nome);
  const tentar = faixa(page).getByRole("button", { name: "Tentar novamente" });
  if (toque) {
    conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);
    await verificaLayout(page);
  }
  return tentar;
}

test("cadastros: os vendedores do filtro de clientes falham, a faixa avisa; «Tentar de novo» refaz e a faixa some", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { toque } = perfil(info);
  await cadastrarEmpresa(page, "Erro Apoio Pessoas", `tdapoio.pessoas.${info.project.name}.${Date.now()}@nitrous.test`);

  await page.goto("/cadastros/clientes");
  await expect(buscaDaLista(page)).toBeVisible();
  await expect(faixa(page)).toHaveCount(0);

  // roteiro:erro-lista:ok a consulta de apoio (vendedores) cai com a lista no ar: não é o passo de uma lista (CasoDeErro)
  const f = await falharLista(page, FUNCIONARIOS_ATIVOS, 1);
  await page.goto("/cadastros/clientes");
  await expect(buscaDaLista(page)).toBeVisible();
  const tentar = await conferirFaixa(page, "Não foi possível carregar os vendedores.", "faixa dos vendedores", toque);
  await tentar.click();
  await expect(faixa(page)).toHaveCount(0);
  expect(f.falhas()).toBe(1);
  await f.parar();
});

test("campo: os percentuais da loja na Conta da venda falham, a faixa curta avisa; «Tentar de novo» refaz e a faixa some", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { toque } = perfil(info);
  await cadastrarEmpresa(page, "Erro Apoio Campo", `tdapoio.campo.${info.project.name}.${Date.now()}@nitrous.test`);

  await page.goto("/campo");
  await page.getByTestId("campo-calculadora").click();
  const calc = page.getByRole("dialog", { name: "Calculadora da venda" });
  await expect(calc).toBeVisible();

  // a Conta é um POST: a simulação da loja (`{ custo: "1" }`, sem item) é a que abre o «O que sai do preço»; a calculadora sem custo não pede nada
  let falhas = 0;
  // roteiro:erro-lista:ok a simulação da loja (apoio dos percentuais) cai e a faixa é uma só: não é o passo de uma lista (CasoDeErro)
  await page.route(SIMULACAO, async (route) => {
    const corpo = route.request().postDataJSON() as { custo?: string; item_id?: string } | null;
    if (route.request().method() === "POST" && falhas < 1 && corpo?.custo === "1" && !corpo.item_id) {
      falhas++;
      return route.fulfill(respostaProblema());
    }
    return route.continue();
  });
  await calc.getByTestId("campo-conta-percentuais").click();
  const perc = page.getByRole("dialog", { name: "Valores descontados do preço" });
  await expect(perc).toBeVisible();
  await expect(perc.getByTestId("erro-opcoes")).toHaveCount(1);
  await expect(perc.getByTestId("erro-opcoes")).toContainText("Não foi possível carregar os percentuais da loja.");
  await verificaNaTela(perc.getByTestId("erro-opcoes"), "faixa dos percentuais da loja");
  const tentar = perc.getByTestId("erro-opcoes").getByRole("button", { name: "Tentar novamente" });
  if (toque) {
    conferirAlturaDeToque((await tentar.boundingBox())?.height ?? 0);
    await verificaLayout(page);
  }
  await tentar.click();
  await expect(perc.getByTestId("erro-opcoes")).toHaveCount(0);
  expect(falhas).toBe(1);
  await page.unroute(SIMULACAO);
});

test("relatórios: as lojas do filtro de «Custo que subiu» falham, a faixa avisa; «Tentar de novo» refaz e a faixa some", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { toque } = perfil(info);
  await cadastrarEmpresa(page, "Erro Apoio Relatorio", `tdapoio.rel.${info.project.name}.${Date.now()}@nitrous.test`);

  await page.goto("/relatorios/estoque/custo-que-subiu");
  await expect(page.getByRole("heading", { level: 1, name: "Custo em alta" })).toBeVisible();
  await expect(faixa(page)).toHaveCount(0);

  // roteiro:erro-lista:ok a consulta de apoio (lojas) cai com o relatório no ar: não é o passo de uma lista (CasoDeErro)
  const f = await falharLista(page, LOJAS, 1);
  await page.goto("/relatorios/estoque/custo-que-subiu");
  await expect(page.getByRole("heading", { level: 1, name: "Custo em alta" })).toBeVisible();
  const tentar = await conferirFaixa(page, "Não foi possível carregar as lojas.", "faixa das lojas do relatório", toque);
  await tentar.click();
  await expect(faixa(page)).toHaveCount(0);
  expect(f.falhas()).toBe(1);
  await f.parar();
});
