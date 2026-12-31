// UX-48: as consultas de apoio de Vendas (situações, canais de venda, formas de pagamento, centros de custo, motivos de perda e
// configuração) que falham dão UMA faixa para o conjunto, no alto do formulário e da lista («Não foi possível carregar os canais de
// venda e as formas de pagamento.»), não uma por consulta e não o campo vazio como se não houvesse cadastro. O «Tentar de novo» refaz
// só as que falharam e a faixa some; com a API no ar, não aparece. Computador e perfis de toque (alvo de 44 px no toque).
import { expect, test, type Page } from "@playwright/test";
import { cadastrarEmpresa } from "./helpers/empresa";
import { falharLista } from "./helpers/falhar-rota";
import { conferirAlturaDeToque, verificaLayout, verificaNaTela } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

const SITUACOES = /\/v1\/situacoes-pedido(\?|$)/;
const CANAIS = /\/v1\/canais-venda(\?|$)/;
const FORMAS = /\/v1\/formas-pagamento(\?|$)/;
const MOTIVOS = /\/v1\/motivos-perda(\?|$)/;

type Tela = {
  nome: string;
  url: string;
  /** o que mostra que a tela abriu */
  aberta: (p: Page) => ReturnType<Page["getByRole"]>;
  /** as consultas que o caso derruba, na ordem em que a faixa as nomeia */
  falhas: { api: RegExp; nome: string }[];
};

const TELAS: Tela[] = [
  {
    nome: "formulário da venda",
    url: "/vendas/novo?completo=1",
    aberta: (p) => p.getByRole("heading", { name: "Nova venda" }),
    // o formulário passa [situações, canais, formas, centros, configuração] ao ErroApoio: a faixa segue essa ordem
    falhas: [{ api: CANAIS, nome: "os canais de venda" }, { api: FORMAS, nome: "as formas de pagamento" }],
  },
  {
    nome: "lista de orçamentos",
    url: "/orcamentos",
    aberta: (p) => p.getByRole("heading", { level: 1, name: "Orçamentos" }),
    // a lista passa [situações, canais, motivos de perda (só no orçamento), centros]
    falhas: [{ api: SITUACOES, nome: "as situações" }, { api: CANAIS, nome: "os canais de venda" }, { api: MOTIVOS, nome: "os motivos de perda" }],
  },
  {
    nome: "lista de vendas",
    url: "/vendas",
    aberta: (p) => p.getByRole("heading", { level: 1, name: "Vendas" }),
    falhas: [{ api: SITUACOES, nome: "as situações" }, { api: CANAIS, nome: "os canais de venda" }],
  },
];

const faixa = (page: Page) => page.getByTestId("erro-opcoes");

const juntar = (nomes: string[]) => (nomes.length < 2 ? (nomes[0] ?? "") : `${nomes.slice(0, -1).join(", ")} e ${nomes[nomes.length - 1]}`);

test("vendas: várias consultas de apoio que falham dão UMA faixa; «Tentar de novo» refaz e a faixa some", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque } = perfil(info);
  await cadastrarEmpresa(page, "Erro Apoio Vendas", `tdapoiov.${info.project.name}.${Date.now()}@nitrous.test`);

  for (const t of TELAS) {
    await test.step(`${t.nome}: com a API no ar não há faixa`, async () => {
      await page.goto(t.url);
      await expect(t.aberta(page)).toBeVisible();
      await expect(faixa(page)).toHaveCount(0);
    });

    await test.step(`${t.nome}: as consultas falham, uma faixa só com todos os nomes`, async () => {
      // roteiro:erro-lista:ok várias consultas de apoio caem juntas e a faixa é uma só: não é o passo de uma lista (CasoDeErro)
      const rotas = await Promise.all(t.falhas.map((f) => falharLista(page, f.api, 1)));
      await page.goto(t.url);
      await expect(t.aberta(page)).toBeVisible();
      await expect(faixa(page)).toHaveCount(1);
      await expect(faixa(page)).toContainText(`Não foi possível carregar ${juntar(t.falhas.map((f) => f.nome))}.`);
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

test("vendas: só uma das consultas de apoio falha, a faixa nomeia só ela", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  await cadastrarEmpresa(page, "Erro Apoio Vendas 1", `tdapoiov1.${info.project.name}.${Date.now()}@nitrous.test`);
  // roteiro:erro-lista:ok só uma das consultas de apoio cai e a faixa nomeia só ela: não é o passo de uma lista (CasoDeErro)
  const f = await falharLista(page, CANAIS, 1);
  await page.goto("/vendas/novo?completo=1");
  await expect(faixa(page)).toHaveCount(1);
  await expect(faixa(page)).toContainText("Não foi possível carregar os canais de venda.");
  await expect(faixa(page)).not.toContainText("formas de pagamento");
  await faixa(page).getByRole("button", { name: "Tentar novamente" }).click();
  await expect(faixa(page)).toHaveCount(0);
  expect(f.falhas()).toBe(1);
  await f.parar();
});
