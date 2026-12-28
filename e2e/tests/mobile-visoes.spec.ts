import { expect, test } from "@playwright/test";
import { API_BASE } from "./helpers/ambiente";
import { buscaDaLista } from "./helpers/cadastro";
import { entrar } from "./helpers/empresa";
import { empresaPorApi } from "./helpers/api-empresa";
import { conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";
import { perfil } from "./helpers/perfil";

// UX-04: visões salvas nas listas (filtros, colunas e ordem). Clientes e Vendas, no computador e nos perfis de toque.

test("visões salvas: salvar, aplicar, padrão e apagar em Clientes e Vendas", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "visoes", empresa: "Visoes E2E", nome: "Dono Visoes", base: API_BASE }, info);
  for (const nome of ["Maria Visao Teste", "Joao Visao Teste"]) {
    await api.post("/clientes", { tipo_pessoa: "PF", nome, email: `${nome.split(" ")[0].toLowerCase()}.visao@nitrous.test` });
  }
  await api.post("/eu/visoes", { tela: "clientes", nome: "So codigo", compartilhada: false, config: { filtros: {}, colunas: ["codigo"] } });
  await entrar(page, api.email, { titulo: "Dono" });

  // sem visão salva a lista é a de sempre
  await page.goto("/cadastros/clientes");
  await expect(page.getByText("Maria Visao Teste").first()).toBeVisible();
  await expect(page.getByText("Joao Visao Teste").first()).toBeVisible();

  // salva a busca «Maria» como visão
  await buscaDaLista(page).fill("Maria");
  await expect(page.getByText("Joao Visao Teste")).toHaveCount(0);
  await page.getByTestId("visoes-botao").click();
  // toque (regra 12): alvos de 44 px e campo de 16 px, para o teclado do celular não dar zoom
  if (await page.evaluate(() => matchMedia("(pointer: coarse)").matches)) {
    for (const alvo of await page.locator(".visoes .vn, .visoes .icon-btn").all()) conferirAlturaDeToque((await alvo.boundingBox())!.height);
    expect(await page.getByTestId("visao-nome").evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeGreaterThanOrEqual(16);
  }
  await page.getByTestId("visao-nome").fill("So a Maria");
  await page.getByTestId("visao-salvar").click();
  await expect(page.getByTestId("visoes-botao")).toContainText("So a Maria");

  // volta à visão normal: os dois clientes aparecem; abre a visão: só a Maria
  await page.getByTestId("visoes-botao").click();
  await page.getByTestId("visao-normal").click();
  await expect(page.getByText("Joao Visao Teste").first()).toBeVisible();
  await page.getByTestId("visoes-botao").click();
  await page.getByTestId("visao-item").filter({ hasText: "So a Maria" }).click();
  await expect(buscaDaLista(page)).toHaveValue("Maria");
  await expect(page.getByText("Joao Visao Teste")).toHaveCount(0);

  // marca como padrão: ao reabrir a lista a visão já vem aplicada
  await page.getByTestId("visoes-botao").click();
  await page.getByRole("button", { name: /Abrir «So a Maria» por padrão/ }).click();
  await expect.poll(async () => (await api.get("/eu/preferencias")).visoes_padrao?.telas?.clientes ?? "").not.toBe("");
  await page.keyboard.press("Escape");
  await page.goto("/cadastros/clientes");
  await expect(buscaDaLista(page)).toHaveValue("Maria");

  // voltar à lista (navegação sem recarregar, com as visões em cache) mantém a visão padrão aplicada
  await page.evaluate(() => {
    history.pushState({}, "", "/cadastros/fornecedores");
    window.dispatchEvent(new PopStateEvent("popstate"));
  });
  await expect(page).toHaveURL(/fornecedores/);
  await page.goBack();
  await expect(page).toHaveURL(/clientes/);
  await expect(buscaDaLista(page)).toHaveValue("Maria");
  await expect(page.getByText("Joao Visao Teste")).toHaveCount(0);

  // aplicar uma visão (ou a «Visão normal») não mexe nas colunas pessoais guardadas no aparelho
  const colunasPessoais = () => page.evaluate(() => localStorage.getItem("nitrous:colunas:clientes"));
  const antes = await colunasPessoais();
  // a lista de clientes do celular não tem colunas: ali não há o que guardar, e a visão continua sem escrever nada
  if (!perfil(info).celular) expect(antes).not.toBeNull();
  await page.getByTestId("visoes-botao").click();
  await page.getByTestId("visao-item").filter({ hasText: "So codigo" }).click();
  expect(await colunasPessoais()).toBe(antes);
  await page.getByTestId("visoes-botao").click();
  await page.getByTestId("visao-normal").click();
  expect(await colunasPessoais()).toBe(antes);

  // Vendas: o menu existe e salva uma visão da lista (sem filtros)
  await page.goto("/vendas");
  await page.getByTestId("visoes-botao").click();
  await page.getByTestId("visao-nome").fill("Vendas do mes");
  await page.getByTestId("visao-salvar").click();
  await expect(page.getByTestId("visoes-botao")).toContainText("Vendas do mes");
  const lista = await api.get("/eu/visoes?tela=vendas");
  expect(lista).toHaveLength(1);
  // a de Clientes não aparece em Vendas
  expect(JSON.stringify(lista)).not.toContain("So a Maria");

  // a visão guarda também as colunas opcionais da lista rica de Vendas, sem tocar nas colunas pessoais do aparelho
  const seletor = page.getByTestId("seletor-colunas");
  const botaoColunas = page.getByRole("button", { name: "Colunas", exact: true });
  const colunasVenda = () => page.evaluate(() => localStorage.getItem("colunas-venda"));
  const pessoaisVenda = await colunasVenda();
  await botaoColunas.click();
  await seletor.getByLabel(/Origem/).check();
  await page.keyboard.press("Escape");
  await page.getByTestId("visoes-botao").click();
  await page.getByTestId("visao-nome").fill("Vendas com origem");
  await page.getByTestId("visao-salvar").click();
  await expect(page.getByTestId("visoes-botao")).toContainText("Vendas com origem");
  const salva = (await api.get("/eu/visoes?tela=vendas")).find((v: { nome: string }) => v.nome === "Vendas com origem");
  expect(salva.config.colunas).toContain("origem");
  expect(await colunasVenda()).toBe(pessoaisVenda); // marcar com a visão aplicada não sobrescreve as colunas pessoais
  await page.getByTestId("visoes-botao").click();
  await page.getByTestId("visao-normal").click();
  await botaoColunas.click();
  await expect(seletor.getByLabel(/Origem/)).not.toBeChecked();
  await page.keyboard.press("Escape");
  await page.getByTestId("visoes-botao").click();
  await page.getByTestId("visao-item").filter({ hasText: "Vendas com origem" }).click();
  await botaoColunas.click();
  await expect(seletor.getByLabel(/Origem/)).toBeChecked();
  await page.keyboard.press("Escape");
  expect(await colunasVenda()).toBe(pessoaisVenda);
  await page.getByTestId("visoes-botao").click();
  await page.getByRole("button", { name: /Excluir «Vendas com origem»/ }).click();
  await page.getByRole("button", { name: "Excluir", exact: true }).click();
  await expect.poll(async () => (await api.get("/eu/visoes?tela=vendas")).length).toBe(1);

  // apaga a de Vendas
  page.once("dialog", (d) => d.accept());
  await page.getByTestId("visoes-botao").click();
  await page.getByRole("button", { name: /Excluir «Vendas do mes»/ }).click();
  await page.getByRole("button", { name: "Excluir", exact: true }).click();
  await expect.poll(async () => (await api.get("/eu/visoes?tela=vendas")).length).toBe(0);

  // sem rolagem lateral em nenhum tamanho
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 1 });
});
