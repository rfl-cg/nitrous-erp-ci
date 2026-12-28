// UX-50: as consultas de apoio dos Canais de venda que falham dão UMA faixa («Não foi possível carregar as contas dos canais.»), no alto
// da tela ou da janela, e não o filtro sumido como se não houvesse conta. Os cinco totais do painel (anúncios e pedidos) falam numa
// faixa só («os totais de anúncios e pedidos»). O «Tentar de novo» refaz só o que falhou e a faixa some; com a API no ar não aparece.
// Mercado Livre FALSO (api/cmd/mlfake, subido pela scripts/ci-local.sh; nunca o real) só para ter uma conta conectada.
// Computador e perfis de toque (alvo de 44 px no toque).
import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { usaFakesDosCanais } from "./helpers/fake-exclusivo";
import { falharLista } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, verificaLayout, verificaNaTela } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { API_BASE as api } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

const ml = process.env.E2E_ML_URL ?? "";

test.skip(!ml, "sem E2E_ML_URL (Mercado Livre falso): suba a pilha pela scripts/ci-local.sh");
usaFakesDosCanais(); // um spec de canais por vez: os falsos têm estado único

const CONTAS = /\/v1\/canais\/contas(\?|$)/;
const ANUNCIOS = /\/v1\/canais\/anuncios(\?|$)/;
const PEDIDOS = /\/v1\/canais\/pedidos(\?|$)/;
const LOJAS = /\/v1\/lojas(\?|$)/;
const DISPONIVEIS = /\/v1\/canais\/disponiveis(\?|$)/;
const CONTAS_BANCARIAS = /\/v1\/financeiro\/contas-bancarias(\?|$)/;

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
  await tentar.click();
  await expect(faixa(page)).toHaveCount(0);
}

test("canais: contas, totais, lojas e canais disponíveis que falham dão UMA faixa; «Tentar de novo» refaz e a faixa some", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { toque } = perfil(info);
  const run = `${Date.now().toString(36)}${info.project.name.replace(/[^a-z0-9]/g, "")}`;
  const vendedor = `8${String(Date.now()).slice(-8)}`;
  const sku = `UX50-${run}`.toUpperCase();

  // ---- preparo por API: empresa, um produto e o Mercado Livre falso com um anúncio; uma conta conectada pela tela ----
  const { email, cabecalho: h, get } = await empresaPorApi(request, { prefixo: "apoiocanais", empresa: "Apoio Canais E2E", nome: "Dono Apoio", base: api }, info);
  const lojas = await get("/lojas");
  const tabelas = await get("/tabelas-preco");
  const unidades = await get("/unidades");
  const prod = await request.post(api + "/v1/produtos", { headers: h, data: { nome: "Camiseta Apoio", codigo: sku, ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00", precos: [{ tabela_id: tabelas[0].id, valor: "60,00" }], lojas: [{ loja_id: lojas[0].id, atual: "30" }] } });
  expect(prod.ok(), await prod.text()).toBeTruthy();
  await request.post(`${ml}/__fake/reset`);
  await request.post(`${ml}/__fake/vendedor`, { data: { id: vendedor, tipo: "PJ" } });
  await request.post(`${ml}/__fake/anuncios`, { data: [{ ExtID: `MLB${vendedor}1`, Titulo: "Camiseta Apoio Tamanho M", SKU: sku, Estado: "ativo", Preco: "60.00", Qtd: 5 }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });
  await page.goto("/canais");
  await page.getByTestId("conectar-conta").click();
  await page.getByRole("dialog", { name: "Conectar uma conta de canal" }).getByTestId("conectar-continuar").click();
  await expect(page).toHaveURL(/\/canais(\?|$)/, { timeout: 30_000 });
  await expect(page.getByTestId("conta-canal")).toHaveCount(1);

  // ---- as contas dos canais: o filtro de conta de cada tela de canais ----
  const telas = [
    { nome: "anúncios", url: "/canais/anuncios", aberta: page.getByRole("heading", { level: 1, name: "Anúncios" }) },
    { nome: "pedidos", url: "/canais/pedidos", aberta: page.getByRole("heading", { level: 1, name: "Pedidos dos canais" }) },
    { nome: "etiquetas", url: "/canais/etiquetas", aberta: page.getByRole("heading", { level: 1, name: "Etiquetas e separação" }) },
    { nome: "perguntas", url: "/canais/perguntas", aberta: page.getByRole("heading", { level: 1, name: "Perguntas e mensagens" }) },
    { nome: "repasses", url: "/canais/repasses", aberta: page.getByRole("heading", { level: 1, name: "Tarifas e repasses" }) },
  ];
  for (const t of telas) {
    await test.step(`${t.nome}: com a API no ar não há faixa`, async () => {
      await page.goto(t.url);
      await expect(t.aberta).toBeVisible();
      await expect(faixa(page)).toHaveCount(0);
    });
    await test.step(`${t.nome}: as contas falham, uma faixa só`, async () => {
      // roteiro:erro-lista:ok a consulta de apoio (contas do filtro) cai e a faixa é uma só: não é o passo de uma lista (CasoDeErro)
      const rota = await falharLista(page, CONTAS, 1);
      await page.goto(t.url);
      await expect(t.aberta).toBeVisible();
      await conferirFaixa(page, "Não foi possível carregar as contas dos canais.", `faixa de apoio de ${t.nome}`, toque);
      expect(rota.falhas()).toBe(1);
      await rota.parar();
    });
  }

  // ---- o painel: os cinco totais (3 de anúncios, 2 de pedidos) numa faixa só ----
  await test.step("painel: os totais de anúncios e pedidos falham, UMA faixa e não cinco", async () => {
    await page.goto("/canais");
    await expect(page.getByTestId("canais-resumo")).toBeVisible();
    await expect(faixa(page)).toHaveCount(0);
    // roteiro:erro-lista:ok os cinco totais do painel caem juntos e a faixa é uma só: não é o passo de uma lista (CasoDeErro)
    const an = await falharLista(page, ANUNCIOS, 3);
    const pd = await falharLista(page, PEDIDOS, 2);
    await page.goto("/canais");
    await expect(page.getByTestId("canais-resumo")).toBeVisible();
    await conferirFaixa(page, "Não foi possível carregar os totais de anúncios e pedidos.", "faixa dos totais do painel", toque);
    expect(an.falhas()).toBe(3);
    expect(pd.falhas()).toBe(2);
    await an.parar();
    await pd.parar();
  });

  // ---- a janela «Conectar uma conta»: lojas e canais disponíveis numa faixa só ----
  await test.step("conectar conta: lojas e canais disponíveis falham, uma faixa com os dois nomes", async () => {
    // roteiro:erro-lista:ok duas consultas de apoio da janela caem juntas e a faixa é uma só: não é o passo de uma lista (CasoDeErro)
    // As duas falham em TODA chamada até o `parar()`, não só na primeira: a página pede os «canais disponíveis» logo ao montar, antes de
    // o «quem sou eu» chegar, e a janela (filha de `CanaisPagina`, que só monta com a permissão) os pede de novo ao montar. Se a primeira
    // falha já tiver voltado quando a janela monta, o react-query refaz a consulta com erro (comportamento certo) e uma falha única seria
    // gasta pela página: a faixa mostraria só as lojas, conforme a pressa da carga. Falhando em toda chamada, a faixa tem os dois nomes
    // em qualquer ordem; o «Tentar de novo» só vale depois de soltar as rotas.
    const lj = await falharLista(page, LOJAS, 9);
    const dp = await falharLista(page, DISPONIVEIS, 9);
    await page.goto("/canais");
    await page.getByTestId("conectar-conta").click();
    const janela = page.getByRole("dialog", { name: "Conectar uma conta de canal" });
    await expect(janela).toBeVisible();
    await expect(janela.getByTestId("erro-opcoes")).toHaveCount(1);
    await expect(janela.getByTestId("erro-opcoes")).toContainText("Não foi possível carregar as lojas e os canais disponíveis.");
    await verificaNaTela(janela.getByTestId("erro-opcoes"), "faixa de apoio da janela de conectar conta");
    expect(lj.falhas()).toBeGreaterThanOrEqual(1);
    expect(dp.falhas()).toBeGreaterThanOrEqual(1);
    await lj.parar();
    await dp.parar();
    await janela.getByTestId("erro-opcoes").getByRole("button", { name: "Tentar novamente" }).click();
    await expect(janela.getByTestId("erro-opcoes")).toHaveCount(0);
  });

  // ---- Tarifas e repasses: a janela de importar o relatório sem as contas bancárias ----
  await test.step("repasses: as contas bancárias da janela de importar falham, uma faixa", async () => {
    // roteiro:erro-lista:ok a consulta de apoio (contas bancárias) cai e a faixa é uma só: não é o passo de uma lista (CasoDeErro)
    const cb = await falharLista(page, CONTAS_BANCARIAS, 1);
    await page.goto("/canais/repasses");
    await page.getByTestId("repasses-importar").click();
    const janela = page.getByRole("dialog", { name: /Importar relatório de liberações/ });
    await expect(janela).toBeVisible();
    await expect(janela.getByTestId("erro-opcoes")).toHaveCount(1);
    await expect(janela.getByTestId("erro-opcoes")).toContainText("Não foi possível carregar as contas bancárias.");
    await janela.getByTestId("erro-opcoes").getByRole("button", { name: "Tentar novamente" }).click();
    await expect(janela.getByTestId("erro-opcoes")).toHaveCount(0);
    expect(cb.falhas()).toBe(1);
    await cb.parar();
  });
});
