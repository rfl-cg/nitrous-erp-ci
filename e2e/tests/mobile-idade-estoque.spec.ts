import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { noCelular } from "./helpers/relatorios";

// EST-07: Idade do estoque e Estoque parado. Roda no computador e nos perfis de toque (cartões no celular, sem rolagem lateral).

test("idade do estoque e estoque parado: faixas, cartões, ação de promoção e sem rolagem lateral", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "idade", empresa: "Idade E2E", nome: "Dono Idade", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  await post("/produtos", { nome: "Leite da idade", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "20,00", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "20" }] });

  // a API: a entrada do cadastro é de hoje, na faixa 0 a 30 dias, e nada está parado há 90 dias
  const idade = await get("/relatorios/idade-estoque?colunas=produto,saldo,dias,faixa");
  expect(idade.total).toBe(1);
  expect(JSON.stringify(idade.blocos[0].linhas)).toContain("0 a 30 dias");
  expect((await get("/relatorios/estoque-parado")).total).toBe(0);

  await entrar(page, email, { exato: true, titulo: "Dono" });


  await page.goto("/relatorios/estoque/idade-estoque");
  await expect(page.getByRole("heading", { level: 1, name: "Idade do estoque" })).toBeVisible();
  await expect(page.getByTestId("rel-cartoes")).toContainText("0 a 30 dias");
  await expect(page.getByTestId("rel-cartoes")).toContainText("Sem entrada");
  await expect(page.getByTestId("rel-tabela")).toContainText("Leite da idade");
  await expect(page.getByTestId("rel-tabela")).toContainText("0 a 30 dias");
  await semRolagemLateral(page, { referencia: "janela" });

  await page.goto("/relatorios/estoque/estoque-parado");
  await expect(page.getByRole("heading", { level: 1, name: "Estoque parado" })).toBeVisible();
  await expect(page.getByTestId("rel-cartoes")).toContainText("Itens sem giro");
  await semRolagemLateral(page, { referencia: "janela" });
  // «Fazer promoção» leva à tela de promoções existente
  if (noCelular(page)) await page.getByTestId("rel-mais").click();
  await page.getByTestId("rel-fazer-promocao").click();
  await expect(page).toHaveURL(/\/marketing\/promocoes/);
});
