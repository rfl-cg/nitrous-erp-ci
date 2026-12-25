import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// fator-61: a compra gravada mostra e guarda o fator com que entrou, mesmo que o cadastro da caixa tenha mudado. Só a escolha feita
// de novo na tela leva o fator de hoje.

const salvar = async (page: Page) => {
  await page.getByTestId("salvar-compra").click();
  await expect(page).not.toHaveURL(/\/editar$/);
};

test("compra salva de novo mantém o fator da caixa; a escolha feita de novo leva o de hoje", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const touch = perfil(info).toque;
  const { email, get, post, put } = await empresaPorApi(request, { prefixo: "fator", empresa: "Fator E2E", nome: "Dono Fator", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const unidades = await get("/unidades");
  const un = unidades.find((u: { sigla: string }) => u.sigla === "UN") ?? unidades[0];
  const forn = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Atacado Brasil Alimentos", razao_social: "Atacado Brasil Ltda", documento: "04221987000125", email: "atacado.fator@nitrous.test" });
  const produto = (nome: string, extra: Record<string, unknown> = {}) => ({ nome, unidade_id: un.id, custo: "2,00", despesas_acessorias: "0", lojas: [{ loja_id: loja }], ...extra });
  const comprar = async (itemId: string, linha: Record<string, unknown>) =>
    (await post("/compras-produtos", { fornecedor_id: forn.id, data_emissao: "2026-11-10", itens: [{ item_id: itemId, quantidade: "2", custo_unit: "30,00", ...linha }] })).id as string;
  const gravada = async (compra: string, item: string) => {
    const c = await get(`/compras-produtos/${compra}`);
    return [c.itens[0].fator, c.total, Number((await get(`/produtos/${item}`)).lojas[0].atual)];
  };

  // caixa do cadastro (fator de compra) e embalagem cadastrada, as duas de 12, corrigidas depois para 6
  const pano = (await post("/produtos", produto("Pano Multiuso", { fator_compra: "12" }))).id as string;
  const compraPano = await comprar(pano, { em_embalagem: true });
  const esponja = (await post("/produtos", produto("Esponja Dupla"))).id as string;
  const caixa = (await post(`/produtos/${esponja}/embalagens`, { nome: "Caixa fechada", sigla: "CXF", fator: "12", uso: "compra" })).embalagens[0].id as string;
  const compraEsponja = await comprar(esponja, { embalagem_id: caixa });
  await put(`/produtos/${pano}`, produto("Pano Multiuso", { fator_compra: "6" }));
  await put(`/produtos/${esponja}/embalagens/${caixa}`, { nome: "Caixa fechada", sigla: "CXF", fator: "6", uso: "compra" });

  await entrar(page, email, { aguardarSaida: true });

  // ---- sem mexer na linha: a tela mostra 12 e grava 12 ----
  await page.goto(`/estoque/compras-produtos/${compraPano}/editar`);
  await expect(page.getByRole("checkbox", { name: "Por embalagem (×12)" })).toBeChecked();
  await page.getByLabel("Observações", { exact: true }).fill("Conferida na doca");
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  await salvar(page);
  expect(await gravada(compraPano, pano)).toEqual(["12", "60.00", 24]);

  await page.goto(`/estoque/compras-produtos/${compraEsponja}/editar`);
  await expect(page.getByTestId("conta-embalagem")).toContainText("2 CXF × 12 = 24 UN entram no estoque");
  await expect(page.getByTestId("unidade-da-linha").locator("option:checked")).toContainText("12 UN");
  await page.getByLabel("Observações", { exact: true }).fill("Conferida na doca");
  await salvar(page);
  expect(await gravada(compraEsponja, esponja)).toEqual(["12", "60.00", 24]);

  // ---- escolher de novo: a tela passa a mostrar 6 e grava 6 ----
  await page.goto(`/estoque/compras-produtos/${compraPano}/editar`);
  await page.getByRole("checkbox", { name: "Por embalagem (×12)" }).uncheck();
  await page.getByRole("checkbox", { name: "Por embalagem (×6)" }).check();
  await salvar(page);
  expect(await gravada(compraPano, pano)).toEqual(["6", "60.00", 12]);

  await page.goto(`/estoque/compras-produtos/${compraEsponja}/editar`);
  await page.getByTestId("unidade-da-linha").selectOption("");
  await page.getByTestId("unidade-da-linha").selectOption(caixa);
  await expect(page.getByTestId("conta-embalagem")).toContainText("2 CXF × 6 = 12 UN entram no estoque");
  await salvar(page);
  // trocar a unidade converte o custo (30,00 ÷ 12 × 6): a tela mostra o total novo e é ele que grava
  expect(await gravada(compraEsponja, esponja)).toEqual(["6", "30.00", 12]);
});
