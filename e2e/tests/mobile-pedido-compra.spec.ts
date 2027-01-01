import { DIA_FISCAL, MEIO_DIA_FISCAL } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { entrar } from "./helpers/empresa";
import { semRolagemLateral } from "./helpers/layout";
import { contextoDoPerfil } from "./helpers/perfil";
import { expect, test } from "@playwright/test";

// COM-01: «Enviar ao fornecedor» na gaveta da compra e a página pública do pedido (/pedido/$token).
// Roda no computador e em todos os perfis de toque; sem rolagem lateral em nenhum. O e-mail vai para o servidor de teste (nunca real).

test("compra: enviar o pedido ao fornecedor, abrir o link e confirmar", async ({ page, request, browser }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "pedido", empresa: "Pedido Compra E2E", nome: "Dono Pedido", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const prod = (await post("/produtos", { nome: "Detergente do pedido", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "5" }] })).id as string;
  const forn = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Pedido", razao_social: "Fornecedor Pedido Ltda", documento: "04221987000125", email: "forn@nitrous.test" })).id as string;
  const sits = await get("/situacoes-compra");
  await post("/compras-produtos", { fornecedor_id: forn, data_emissao: DIA_FISCAL, situacao_id: sits[0].id, itens: [{ item_id: prod, quantidade: "10", custo_unit: "5,00" }] });

  await entrar(page, email, { exato: true, aguardarSaida: true });

  await page.clock.setFixedTime(MEIO_DIA_FISCAL); // a lista abre no mês do navegador: o mesmo da compra
  await page.goto("/estoque/compras-produtos");
  await page.getByTestId("linha-compra").first().click();
  await page.getByTestId("enviar-ao-fornecedor").click();
  await page.getByLabel("Prazo de entrega").fill("2030-12-20");
  await page.getByLabel("Mensagem ao fornecedor").fill("Entregar pela doca 2");
  await semRolagemLateral(page);
  await page.getByTestId("confirmar-envio-pedido").click();
  const resultado = page.getByTestId("enviar-pedido-resultado");
  await expect(resultado).toContainText("forn@nitrous.test");
  const link = await resultado.getByLabel("Link de confirmação do pedido").inputValue();
  expect(link).toContain("/pedido/");
  await page.getByTestId("enviar-pedido-fechar").click();
  await expect(page.getByTestId("envios-pedido")).toContainText("Ainda não aberto pelo fornecedor");

  // o fornecedor abre o link (sem login), vê o pedido e confirma
  // contexto limpo, no perfil do teste: o fornecedor não tem a sessão do comprador
  const ctxPub = await contextoDoPerfil(browser, info);
  const pub = await ctxPub.newPage();
  await pub.goto(new URL(link).pathname);
  await expect(pub.getByTestId("pedido-publico")).toContainText("Pedido de compra nº 1");
  await expect(pub.getByTestId("pedido-publico")).toContainText("Detergente do pedido");
  await expect(pub.getByTestId("pedido-publico")).toContainText("Entregar pela doca 2");
  await semRolagemLateral(pub);
  await pub.getByLabel("Previsão de entrega").fill("2030-12-18");
  await pub.getByTestId("confirmar-pedido").click();
  await expect(pub.getByTestId("pedido-confirmado-ok")).toBeVisible();
  await ctxPub.close();

  // o comprador vê que abriu e confirmou
  await page.reload();
  await page.getByTestId("linha-compra").first().click();
  await expect(page.getByTestId("envios-pedido")).toContainText("Aberto pelo fornecedor");
  await expect(page.getByTestId("envios-pedido")).toContainText("Confirmado em");

  // link que não existe: a mesma página de erro, sem vazar nada
  await page.goto("/pedido/" + "x".repeat(32));
  await expect(page.getByText("Este link não existe")).toBeVisible();
});
