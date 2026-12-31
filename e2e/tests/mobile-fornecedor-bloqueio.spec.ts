import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { abrirParte } from "./helpers/cadastro";

// COM-02: fornecedor em espera avisa na compra; bloqueado recusa. Ficha com seletor, motivo e data; etiqueta na lista; faixa na compra.
// Roda no computador e nos perfis de toque (alvos de 44 px, sem rolagem lateral).

test("fornecedor em espera e bloqueado: ficha, lista e faixa na compra", async ({ page, request }, info) => {
  const { email, get, post, put, resposta } = await empresaPorApi(request, { prefixo: "fornbloq", empresa: "Fornecedor Bloqueio E2E", nome: "Dono Bloqueio", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const item = (await post("/produtos", { nome: "Arroz do bloqueio", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "20,00", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] })).id as string;
  const forn = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Pausado", documento: "04221987000125" })).id as string;
  const compra = (await post("/compras-produtos", { fornecedor_id: forn, data_emissao: hoje(), itens: [{ item_id: item, quantidade: "1", custo_unit: "5,00" }] })).id as string;

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // ficha: em espera exige o motivo
  await page.goto(`/cadastros/fornecedores/${forn}/editar`);
  await abrirParte(page, "Compras"); // CEL-04: no celular o formulário é por partes
  const sit = page.getByTestId("compra-situacao");
  await expect(sit).toHaveValue("liberado");
  await expect(page.getByTestId("compra-motivo")).toHaveCount(0);
  await sit.selectOption("em_espera");
  const alvo = await sit.boundingBox();
  if (info.project.use.isMobile || (page.viewportSize()?.width ?? 1280) < 900) conferirAlturaDeToque(alvo!.height);
  await page.getByRole("button", { name: /Salvar/ }).first().click();
  await expect(page.getByText("Informe o motivo.")).toBeVisible();
  await page.getByTestId("compra-motivo").fill("Atraso na entrega");
  await page.getByRole("button", { name: /Salvar/ }).first().click();
  await expect.poll(async () => (await get(`/fornecedores/${forn}`)).compra_situacao).toBe("em_espera");
  await semRolagemLateral(page);

  // lista: etiqueta
  await page.goto("/cadastros/fornecedores");
  await expect(page.getByText("Em espera").first()).toBeVisible();

  // compra: faixa com confirmação (alvo de toque de 44 px)
  await page.goto(`/estoque/compras-produtos/${compra}/editar`);
  const faixa = page.getByTestId("aviso-fornecedor-compra");
  await expect(faixa).toContainText("em espera");
  await expect(faixa).toContainText("Atraso na entrega");
  const caixa = await page.getByTestId("confirmar-espera").locator("xpath=..").boundingBox();
  conferirAlturaDeToque(caixa!.height);
  await semRolagemLateral(page);

  // bloqueado: faixa sem confirmação e a API recusa gravar
  await put(`/fornecedores/${forn}`, { tipo_pessoa: "PJ", nome: "Fornecedor Pausado", documento: "04221987000125", compra_situacao: "bloqueado", compra_motivo: "Calote" });
  await page.reload();
  await expect(page.getByTestId("aviso-fornecedor-compra")).toContainText("bloqueado");
  await expect(page.getByTestId("confirmar-espera")).toHaveCount(0);
  const nova = await resposta("POST", "/compras-produtos", { fornecedor_id: forn, data_emissao: hoje(), confirmar_fornecedor_em_espera: true, itens: [{ item_id: item, quantidade: "1", custo_unit: "5,00" }] });
  expect(nova.status()).toBe(422);

  // a compra já gravada segue legível
  expect((await resposta("GET", `/compras-produtos/${compra}`)).ok()).toBeTruthy();

  // ficha mostra a etiqueta
  await page.goto(`/cadastros/fornecedores/${forn}`);
  await expect(page.getByTestId("ficha-compra-situacao")).toContainText("Bloqueado");
  await semRolagemLateral(page);
});
