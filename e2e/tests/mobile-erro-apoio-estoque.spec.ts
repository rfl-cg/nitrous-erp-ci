// UX-49: as consultas de apoio do estoque (lojas, grupos de produtos, campos extras, situações e centros de custo da compra, casas
// decimais) que falham mostram UMA faixa para o conjunto («Não foi possível carregar as lojas e os grupos de produtos.»), não uma por
// consulta e não o filtro vazio como se não houvesse cadastro. O «Tentar de novo» refaz só as que falharam e a faixa some; com a API
// no ar, não aparece. Telas-tipo: um filtro de lista (Compras, Movimentações), um formulário (Transferência, Compra).
// Computador e os perfis de toque; o alvo do «Tentar de novo» tem 44 px no toque.
import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa } from "./helpers/empresa";
import { falharLista } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, verificaLayout, verificaNaTela } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

const LOJAS = /\/v1\/lojas(\?|$)/;
const GRUPOS = /\/v1\/grupos-produtos(\?|$)/;
const SITUACOES = /\/v1\/situacoes-compra(\?|$)/;
const CENTROS = /\/v1\/centros-custo(\?|$)/;
const GERAIS = /\/v1\/configuracoes\/gerais(\?|$)/;

type Tela = {
  nome: string;
  url: string;
  /** as consultas que o caso derruba, na ordem em que a faixa as nomeia (a ordem do `ErroApoio` no código) */
  falhas: { api: RegExp; nome: string }[];
  /** o que a tela mostra com ou sem o apoio: só confere que ela abriu */
  campo: (p: Page) => ReturnType<Page["getByTestId"]>;
};

const TELAS: Tela[] = [
  {
    nome: "compras (filtros da lista)",
    url: "/estoque/compras-produtos",
    falhas: [{ api: SITUACOES, nome: "as situações" }, { api: CENTROS, nome: "os centros de custo" }],
    campo: (p) => p.getByTestId("nova-compra"),
  },
  {
    nome: "movimentações (filtros da posição)",
    url: "/estoque/movimentacoes",
    falhas: [{ api: LOJAS, nome: "as lojas" }, { api: GRUPOS, nome: "os grupos de produtos" }],
    campo: (p) => p.getByTestId("busca-posicao"),
  },
  {
    nome: "transferência (formulário)",
    url: "/estoque/transferencias/nova",
    falhas: [{ api: LOJAS, nome: "as lojas" }],
    campo: (p) => p.getByRole("combobox", { name: "Loja de origem" }).or(p.getByTestId("tr-alterar-origem")),
  },
  {
    nome: "compra (formulário)",
    url: "/estoque/compras-produtos/nova",
    // o formulário passa [situações, centros, casas decimais] ao ErroApoio
    falhas: [{ api: SITUACOES, nome: "as situações" }, { api: GERAIS, nome: "as casas decimais" }],
    campo: (p) => p.getByRole("combobox", { name: "Situação" }),
  },
];

const faixa = (page: Page) => page.getByTestId("erro-opcoes");

test("estoque: várias consultas de apoio que falham dão UMA faixa; «Tentar de novo» refaz e a faixa some", async ({ page }, info) => {
  test.setTimeout(TEMPO.varredura);
  const { toque } = perfil(info);
  await cadastrarEmpresa(page, "Erro Apoio Estoque", `tdapoio.${info.project.name}.${Date.now()}@nitrous.test`);

  for (const t of TELAS) {
    await test.step(`${t.nome}: com a API no ar não há faixa`, async () => {
      await page.goto(t.url);
      await expect(t.campo(page)).toBeVisible();
      await expect(faixa(page)).toHaveCount(0);
    });

    await test.step(`${t.nome}: as consultas falham, uma faixa só com os nomes`, async () => {
      // roteiro:erro-lista:ok várias consultas de apoio caem juntas e a faixa é uma só: não é o passo de uma lista (CasoDeErro)
      const rotas = await Promise.all(t.falhas.map((f) => falharLista(page, f.api, 1)));
      await page.goto(t.url);
      await expect(t.campo(page)).toBeVisible();
      await expect(faixa(page)).toHaveCount(1);
      const nomes = t.falhas.map((f) => f.nome);
      const esperado = nomes.length < 2 ? nomes[0] : `${nomes.slice(0, -1).join(", ")} e ${nomes[nomes.length - 1]}`;
      await expect(faixa(page)).toContainText(`Não foi possível carregar ${esperado}.`);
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

test("estoque: só uma das consultas de apoio falha, a faixa nomeia só ela", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  await cadastrarEmpresa(page, "Erro Apoio Estoque 1", `tdapoio1.${info.project.name}.${Date.now()}@nitrous.test`);
  // roteiro:erro-lista:ok só uma das consultas de apoio cai e a faixa nomeia só ela: não é o passo de uma lista (CasoDeErro)
  const f = await falharLista(page, GRUPOS, 1);
  await page.goto("/estoque/movimentacoes");
  await expect(faixa(page)).toHaveCount(1);
  await expect(faixa(page)).toContainText("Não foi possível carregar os grupos de produtos.");
  await expect(faixa(page)).not.toContainText("as lojas");
  await faixa(page).getByRole("button", { name: "Tentar novamente" }).click();
  await expect(faixa(page)).toHaveCount(0);
  expect(f.falhas()).toBe(1);
  await f.parar();
});
