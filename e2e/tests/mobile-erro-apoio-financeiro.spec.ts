// UX-45: as consultas de apoio do financeiro (plano de contas, contas bancárias, formas, centros de custo…) que falham mostram UMA
// faixa para o conjunto («Não foi possível carregar o plano de contas e as contas bancárias.»), não uma por consulta e não o campo
// vazio como se não houvesse cadastro. O «Tentar de novo» refaz só as que falharam e a faixa some; com a API no ar, não aparece.
// Telas-tipo: um filtro (Boletos e Lançamentos, busca avançada), um formulário (Adiantamentos e lançamento novo) e uma janela (regra de
// conciliação). UX-46: o lançamento novo ganha um caso próprio (a faixa vem antes de «Cadastrar» e o botão não é desabilitado).
// Computador e os perfis de toque; o alvo do «Tentar de novo» tem 44 px no toque.
import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa } from "./helpers/empresa";
import { falharLista } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, verificaLayout, verificaNaTela } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { abrirFiltrosFin } from "./helpers/financeiro-celular";

const PLANO = /\/v1\/financeiro\/plano-contas(\?|$)/;
const CONTAS = /\/v1\/financeiro\/contas-bancarias(\?|$)/;
const FORMAS = /\/v1\/financeiro\/formas-pagamento(\?|$)/;

type Tela = {
  nome: string;
  url: string;
  abrir: (p: Page, info: Parameters<typeof perfil>[0]) => Promise<void>;
  /** as consultas que o caso derruba, na ordem em que a faixa as nomeia */
  falhas: { api: RegExp; nome: string }[];
  /** o campo que fica vazio quando o apoio falha: só confere que a tela abriu */
  campo: (p: Page, celular: boolean) => ReturnType<Page["getByTestId"]>;
};

const TELAS: Tela[] = [
  {
    nome: "boletos (busca avançada)",
    url: "/financeiro/boletos",
    abrir: (p, info) => (perfil(info).celular ? p.getByRole("button", { name: /^Filtros/ }).click() : p.getByRole("button", { name: "Busca avançada" }).click()),
    falhas: [{ api: PLANO, nome: "o plano de contas" }, { api: CONTAS, nome: "as contas bancárias" }],
    campo: (p, cel) => (cel ? p.getByRole("dialog", { name: "Filtrar boletos" }) : p.getByTestId("busca-boleto")),
  },
  {
    nome: "adiantamentos (formulário)",
    url: "/financeiro/adiantamentos",
    abrir: async () => {},
    falhas: [{ api: CONTAS, nome: "as contas bancárias" }, { api: FORMAS, nome: "as formas de pagamento" }],
    campo: (p) => p.getByTestId("adiantamento-valor"),
  },
  {
    nome: "regra de conciliação (janela)",
    url: "/financeiro/conciliacao/regras",
    abrir: (p) => p.getByTestId("regra-nova").first().click(),
    // a janela passa [contas, plano, formas, centros] ao ErroApoio: a faixa segue essa ordem
    falhas: [{ api: CONTAS, nome: "as contas bancárias" }, { api: PLANO, nome: "o plano de contas" }],
    campo: (p) => p.getByTestId("regra-nome"),
  },
  {
    nome: "contas a pagar (busca avançada)",
    url: "/financeiro/contas-a-pagar",
    abrir: (p, info) => abrirFiltrosFin(p, info),
    // a busca passa [plano, situações, contas, centros, formas]: a faixa segue essa ordem
    falhas: [{ api: PLANO, nome: "o plano de contas" }, { api: CONTAS, nome: "as contas bancárias" }],
    campo: (p) => p.getByTestId("busca-lancamento"),
  },
  {
    nome: "lançamento novo (formulário)",
    url: "/financeiro/contas-a-pagar/novo",
    abrir: async () => {},
    // o formulário passa [plano, centros, formas, contas]
    falhas: [{ api: PLANO, nome: "o plano de contas" }, { api: CONTAS, nome: "as contas bancárias" }],
    campo: (p) => p.getByTestId("lanc-descricao"),
  },
];

const faixa = (page: Page) => page.getByTestId("erro-opcoes");

test("financeiro: várias consultas de apoio que falham dão UMA faixa; «Tentar de novo» refaz e a faixa some", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque, celular } = perfil(info);
  await cadastrarEmpresa(page, "Erro Apoio Fin", `tdapoio.${info.project.name}.${Date.now()}@nitrous.test`);

  for (const t of TELAS) {
    await test.step(`${t.nome}: com a API no ar não há faixa`, async () => {
      await page.goto(t.url);
      await t.abrir(page, info);
      await expect(t.campo(page, celular)).toBeVisible();
      await expect(faixa(page)).toHaveCount(0);
    });

    await test.step(`${t.nome}: duas falham, uma faixa só com os dois nomes`, async () => {
      // roteiro:erro-lista:ok várias consultas de apoio caem juntas e a faixa é uma só: não é o passo de uma lista (CasoDeErro)
      const rotas = await Promise.all(t.falhas.map((f) => falharLista(page, f.api, 1)));
      await page.goto(t.url);
      await t.abrir(page, info);
      await expect(t.campo(page, celular)).toBeVisible();
      await expect(faixa(page)).toHaveCount(1);
      const [um, dois] = t.falhas;
      await expect(faixa(page)).toContainText(`Não foi possível carregar ${um.nome} e ${dois.nome}.`);
      await verificaNaTela(faixa(page), `faixa de apoio de ${t.nome}`);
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
  }
});

test("financeiro: só uma das consultas de apoio falha, a faixa nomeia só ela", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  await cadastrarEmpresa(page, "Erro Apoio Fin 1", `tdapoio1.${info.project.name}.${Date.now()}@nitrous.test`);
  // roteiro:erro-lista:ok só uma das consultas de apoio cai e a faixa nomeia só ela: não é o passo de uma lista (CasoDeErro)
  const f = await falharLista(page, FORMAS, 1);
  await page.goto("/financeiro/adiantamentos");
  await expect(faixa(page)).toHaveCount(1);
  await expect(faixa(page)).toContainText("Não foi possível carregar as formas de pagamento.");
  await expect(faixa(page)).not.toContainText("contas bancárias");
  await faixa(page).getByRole("button", { name: "Tentar novamente" }).click();
  await expect(faixa(page)).toHaveCount(0);
  expect(f.falhas()).toBe(1);
  await f.parar();
});

test("financeiro: lançamento novo com o apoio fora do ar mostra a faixa antes de «Cadastrar» e não desabilita o botão", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  await cadastrarEmpresa(page, "Erro Apoio Lanc", `tdapoiol.${info.project.name}.${Date.now()}@nitrous.test`);
  // roteiro:erro-lista:ok várias consultas de apoio caem juntas e a faixa é uma só: não é o passo de uma lista (CasoDeErro)
  const rotas = await Promise.all([PLANO, CONTAS].map((r) => falharLista(page, r, 1)));
  await page.goto("/financeiro/contas-a-pagar/novo");
  await expect(page.getByTestId("lanc-descricao")).toBeVisible();
  await expect(faixa(page)).toHaveCount(1);
  await expect(faixa(page)).toContainText("Não foi possível carregar o plano de contas e as contas bancárias.");
  const salvar = page.getByTestId("salvar-lancamento");
  // regra 11: o botão segue habilitado (hoje já grava sem classificação); só o aviso é novo, e ele fica logo acima do botão
  await expect(salvar).toBeEnabled();
  // a barra de «Cadastrar» é fixa no pé da janela e a faixa pode estar abaixo da dobra: compara a ordem na página, não a posição na janela
  const faixaVemAntes = await faixa(page).evaluate((f, botao) => !!(f.compareDocumentPosition(botao as Node) & Node.DOCUMENT_POSITION_FOLLOWING), await salvar.elementHandle());
  expect(faixaVemAntes).toBe(true);
  await faixa(page).scrollIntoViewIfNeeded();
  await verificaNaTela(faixa(page), "faixa de apoio do lançamento novo");
  await faixa(page).getByRole("button", { name: "Tentar novamente" }).click();
  await expect(faixa(page)).toHaveCount(0);
  for (const r of rotas) {
    expect(r.falhas()).toBe(1);
    await r.parar();
  }
});
