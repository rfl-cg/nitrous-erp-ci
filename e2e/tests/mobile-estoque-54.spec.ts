import { expect, test, type Page } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { escolherOpcaoToque, passoDoAssistente } from "./helpers/campos";
import { entrar } from "./helpers/empresa";
import { medirLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// estoque-54: localização no estoque, filtros das listas de itens, compras e cotações (com «Exportar»), reajuste por número de
// compra, anexos da cotação e fornecedor novo na compra de serviço. Computador e perfis de toque; nada amarra o perfil pelo nome.

async function semRolagem(page: Page) {
  expect((await medirLayout(page, {})).filter((x) => x.startsWith("rolagem"))).toEqual([]);
}

/** Abre o chip de filtro da barra (o cabeçalho da tabela pode ter o mesmo nome). */
const chip = (page: Page, nome: string) => page.locator(".toolbar").getByRole("button", { name: nome, exact: true });

async function filtrarTexto(page: Page, nome: string, valor: string) {
  await chip(page, nome).click();
  await page.getByRole("textbox", { name: nome, exact: true }).fill(valor);
  await page.getByRole("button", { name: "OK", exact: true }).click();
}

test("localização no produto e filtros das listas de itens", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const { celular } = perfil(info);
  const { email, get, post, put } = await empresaPorApi(request, { prefixo: "local54", empresa: "Localização 54 E2E", nome: "Dona Local", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const unidade = (await get("/unidades"))[0].id as string;
  const cfg = await get("/estoque/configuracoes");
  await put("/estoque/configuracoes", { ...cfg, localizacao: true });
  const modelo = (await post("/campos-extras", { entidade: "produto", nome: "Modelo", tipo: "texto" })).id as string;
  const importado = (await post("/campos-extras", { entidade: "produto", nome: "Importado", tipo: "sim_nao" })).id as string;
  const produto = (nome: string, extra: Record<string, unknown>) => post("/produtos", { nome, unidade_id: unidade, custo: "1,00", despesas_acessorias: "0", lojas: [{ loja_id: loja, atual: "1" }], ...extra });
  const parafuso = (await produto("Parafuso 54", { localizacao: "C-07", campos_extras: { [modelo]: "XR-200", [importado]: true } })).id as string;
  await produto("Bucha 54", { campos_extras: { [importado]: false } });
  await post("/servicos", { nome: "Ajuste barato 54", valor_venda: "30", lojas: [{ loja_id: loja }] });
  await post("/servicos", { nome: "Revisão cara 54", valor_venda: "300", lojas: [{ loja_id: loja }] });

  await entrar(page, email, { exato: true, titulo: "Dona" });
  await page.goto("/itens/produtos");
  await expect(page.getByText("Bucha 54", { exact: true })).toBeVisible();
  const filtrarCel = async (acao: (dlg: ReturnType<Page["getByRole"]>) => Promise<unknown>) => {
    await page.getByRole("button", { name: /^Filtros/ }).click();
    const dlg = page.getByRole("dialog", { name: "Filtrar produtos" });
    await acao(dlg);
    await dlg.getByRole("button", { name: "Aplicar filtros", exact: true }).click();
  };
  if (celular) await filtrarCel((d) => d.getByLabel("Localização no estoque", { exact: true }).fill("c-0"));
  else await filtrarTexto(page, "Localização", "c-0");
  await expect(page.getByText("Parafuso 54", { exact: true })).toBeVisible();
  await expect(page.getByText("Bucha 54", { exact: true })).toHaveCount(0);
  await semRolagem(page);
  await page.getByRole("button", { name: "Limpar filtros" }).first().click();
  await expect(page.getByText("Bucha 54", { exact: true })).toBeVisible();
  if (celular) await filtrarCel((d) => d.getByLabel("Modelo", { exact: true }).fill("xr"));
  else await filtrarTexto(page, "Modelo", "xr");
  await expect(page.getByText("Bucha 54", { exact: true })).toHaveCount(0);
  await expect(page.getByText("Parafuso 54", { exact: true })).toBeVisible();
  // sim/não é uma escolha, e acha o que está guardado
  await page.getByRole("button", { name: "Limpar filtros" }).first().click();
  await expect(page.getByText("Bucha 54", { exact: true })).toBeVisible();
  if (celular) {
    await filtrarCel((d) => d.getByRole("combobox", { name: "Importado", exact: true }).selectOption({ label: "Não" }));
  } else {
    await chip(page, "Campos extras").click();
    await page.getByRole("combobox", { name: "Importado", exact: true }).selectOption({ label: "Não" });
    await page.getByRole("button", { name: "Filtrar", exact: true }).click();
  }
  await expect(page.getByText("Parafuso 54", { exact: true })).toHaveCount(0);
  await expect(page.getByText("Bucha 54", { exact: true })).toBeVisible();
  await semRolagem(page);

  await page.goto(`/itens/produtos/${parafuso}/editar`);
  const campo = page.getByTestId("localizacao");
  await expect(campo).toHaveValue("C-07");
  await campo.fill("C-08");
  await semRolagem(page);
  await page.getByTestId("salvar").first().click();
  await expect.poll(async () => (await get(`/produtos/${parafuso}`)).localizacao).toBe("C-08");

  await page.goto("/itens/servicos");
  await expect(page.getByText("Ajuste barato 54", { exact: true })).toBeVisible();
  await chip(page, "Preço").click();
  await page.getByLabel("De (R$)").fill("100");
  await page.getByRole("button", { name: "Filtrar", exact: true }).click();
  await expect(page.getByText("Revisão cara 54", { exact: true })).toBeVisible();
  await expect(page.getByText("Ajuste barato 54", { exact: true })).toHaveCount(0);
  await semRolagem(page);
});

test("compras e cotações: filtros, exportar, anexos e reajuste por compra", async ({ page, request, isMobile, hasTouch }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = isMobile || hasTouch;
  const { celular } = perfil(info);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "compra54", empresa: "Compras 54 E2E", nome: "Dono Compra", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const unidade = (await get("/unidades"))[0].id as string;
  const tabela = (await get("/tabelas-preco"))[0].id as string;
  const produto = async (nome: string) => (await post("/produtos", { nome, unidade_id: unidade, custo: "5,00", despesas_acessorias: "0", lojas: [{ loja_id: loja, atual: "0" }], precos: [{ tabela_id: tabela, valor: "10" }] })).id as string;
  const comprado = await produto("Cimento 54");
  await produto("Areia 54");
  const forn = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Depósito 54", razao_social: "Depósito 54 Ltda", documento: "04221987000125", email: "deposito54@nitrous.test" })).id as string;
  const sits = await get("/situacoes-compra");
  // data-real: as listas de compras e cotações abrem no mês de hoje
  const compra = await post("/compras-produtos", { fornecedor_id: forn, data_emissao: hoje(), situacao_id: sits[0].id, itens: [{ item_id: comprado, quantidade: "3", custo_unit: "5,00" }] });
  // data-real: as listas de compras e cotações abrem no mês de hoje
  const cotacao = await post("/cotacoes", { data: hoje(), fornecedores: [{ fornecedor_id: forn, email: "deposito54@nitrous.test" }], itens: [{ item_id: comprado, quantidade: "2" }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto("/estoque/compras-produtos");
  await expect(page.getByText("Depósito 54", { exact: true }).first()).toBeVisible();
  if (celular) {
    // CEL-10: no celular o filtro de produto fica na folha «Filtrar compras» e a exportação em «Mais ações»
    await page.getByRole("button", { name: /^Filtros/ }).click();
    await page.getByRole("dialog", { name: "Filtrar compras" }).getByRole("button", { name: "Produto", exact: true }).click();
    await escolherOpcaoToque(page, toque, "Buscar produto", "Areia 54", /Areia 54/);
    await page.getByRole("button", { name: "Exibir compras", exact: true }).click();
  } else {
    await chip(page, "Produto").click();
    await escolherOpcaoToque(page, toque, "Buscar produto", "Areia 54", /Areia 54/);
  }
  await expect(page.getByText("Depósito 54", { exact: true })).toHaveCount(0);
  await semRolagem(page);
  await page.goto("/estoque/compras-produtos");
  await page.getByRole("button", { name: celular ? "Mais ações" : "Mais", exact: true }).click();
  const [arquivo] = await Promise.all([page.waitForEvent("download"), page.getByRole("button", { name: "Exportar CSV" }).click()]);
  expect(arquivo.suggestedFilename()).toContain(".csv");

  await page.goto("/estoque/cotacoes");
  if (celular) {
    await page.getByRole("searchbox", { name: "Número da cotação" }).fill(String(cotacao.numero));
  } else {
    await filtrarTexto(page, "Número", String(cotacao.numero));
  }
  await expect(page.getByText("Depósito 54").first()).toBeVisible();
  await page.getByRole("button", { name: celular ? "Mais ações" : "Mais", exact: true }).click();
  const [planilha] = await Promise.all([page.waitForEvent("download"), page.getByRole("button", { name: celular ? "Exportar Excel" : "Exportar Excel (.xlsx)" }).click()]);
  expect(planilha.suggestedFilename()).toContain(".xlsx");

  await page.goto(`/estoque/cotacoes/${cotacao.id}`);
  if (celular) await page.locator("summary", { hasText: "Anexos" }).click();
  const anexos = page.getByTestId("cotacao-anexos");
  await anexos.scrollIntoViewIfNeeded();
  await anexos.getByTestId("anexar").setInputFiles({ name: "proposta-54.txt", mimeType: "text/plain", buffer: Buffer.from("proposta") });
  await expect(anexos.getByRole("row", { name: /proposta-54\.txt/ })).toBeVisible();
  await semRolagem(page);

  await page.goto("/itens/reajuste-precos");
  // CEL-09B: no celular os filtros de produtos ficam na folha «Filtrar produtos»
  if (celular) await page.getByRole("button", { name: "Filtrar produtos", exact: true }).click();
  await page.getByTestId("reajuste-compra").fill(String(compra.numero));
  if (celular) await page.getByRole("button", { name: "Concluir", exact: true }).click();
  await page.getByTestId("reajuste-valor").fill("10");
  await page.getByTestId("reajuste-ver-previa").click();
  await expect(page.getByTestId("reajuste-afetados")).toHaveText("1");
  await semRolagem(page);
});

test("compra de serviço: fornecedor novo sem sair do formulário", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const { celular } = perfil(info);
  const { email, get } = await empresaPorApi(request, { prefixo: "serv54", empresa: "Serviço 54 E2E", nome: "Dono Serviço", base }, info);
  await entrar(page, email, { exato: true, titulo: "Dono" });
  await page.goto("/estoque/compras-servicos/nova");
  const emissao = page.locator('input[aria-label="Data de emissão"]');
  // CEL-10: no celular as observações ficam na última etapa; o campo digitado na primeira etapa é o número da NF-e
  const mantido = celular ? page.getByLabel("Número da NF-e") : page.getByPlaceholder("Sai impressa na compra");
  const texto = celular ? "4521" : "Instalação combinada por telefone";
  await emissao.fill("2026-01-15");
  await mantido.fill(texto);
  await page.getByTestId("novo-fornecedor").click();
  await expect(passoDoAssistente(page)).toContainText("Documento");
  await page.getByTestId("etapa-documento").fill("52998224725");
  await page.getByTestId("assistente-proximo").click();
  await page.getByTestId("nome").fill("Instalador 54");
  await expect(async () => {
    if (!(await page.getByTestId("revisao").isVisible())) await page.getByTestId("assistente-proximo").click();
    await expect(page.getByTestId("revisao")).toBeVisible({ timeout: 500 });
  }).toPass();
  await page.getByTestId("salvar").click();
  await expect(page.getByRole("button", { name: "Alterar fornecedor" })).toBeVisible();
  await expect(page.getByRole("textbox", { name: "Fornecedor", exact: true })).toHaveValue(/Instalador 54/i);
  // o que já estava preenchido continua lá depois do cadastro do fornecedor
  await expect(emissao).toHaveValue("2026-01-15");
  await expect(mantido).toHaveValue(texto);
  await semRolagem(page);
  expect((await get("/fornecedores?q=Instalador")).total).toBe(1);
});
