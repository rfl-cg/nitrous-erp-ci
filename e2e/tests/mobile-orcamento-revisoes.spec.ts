import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { API_BASE as base } from "./helpers/ambiente";
import { abrirSecao } from "./helpers/pedido-celular";

// ORC-01: revisões do orçamento: «Nova revisão», histórico e comparação lado a lado (coluna única no celular).
// Roda no computador e em todos os perfis de toque; a asserção de layout usa a largura da janela, não o nome do perfil.

test("orçamento: nova revisão, histórico e comparação sem rolagem lateral", async ({ page, request }, info) => {
  const { email, get, post, put } = await empresaPorApi(request, { prefixo: "revisoes", empresa: "Revisoes E2E", nome: "Dono Revisoes", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const produto = async (nome: string, valor: string) => {
    const p = await post("/produtos", { nome, unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: valor, lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] });
    return p.id as string;
  };
  const arroz = await produto("Arroz da revisao", "20,00");
  const feijao = await produto("Feijao da revisao", "30,00");
  const c = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Revisao", email: "cliente.revisao@nitrous.test" });
  const cliente = c.id as string;
  const corpo = (itens: { item_id: string; quantidade: string }[], observacoes: string) => ({ cliente_id: cliente, data: "2026-11-08", observacoes, itens });
  const o = await post("/orcamentos", corpo([{ item_id: arroz, quantidade: "2" }], "Entrega em 5 dias"));
  const orc = o.id as string;
  // revisão 1 pela API, depois renegocia e guarda a revisão 2 pela tela
  await post(`/orcamentos/${orc}/revisoes`, { motivo: "Primeira proposta" });
  await put(`/orcamentos/${orc}`, corpo([{ item_id: arroz, quantidade: "5" }, { item_id: feijao, quantidade: "1" }], "Entrega em 2 dias"));

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto(`/orcamentos/${orc}`);
  await abrirSecao(page, info, "Revisões");
  await expect(page.getByTestId("revisao-1")).toContainText("Primeira proposta");

  // nova revisão pela tela
  await page.getByTestId("nova-revisao").click();
  await page.getByTestId("motivo-revisao").fill("Cliente pediu mais");
  await page.waitForTimeout(700); // a camada termina de abrir (animação)
  await page.getByTestId("guardar-revisao").dispatchEvent("click");
  await expect(page.getByTestId("revisao-2")).toContainText("Cliente pediu mais");

  // comparação: a penúltima contra a última
  await expect(page.getByTestId("comparacao")).toBeVisible();
  await expect(page.getByTestId("linha-adicionada")).toContainText("Feijao da revisao");
  await expect(page.getByTestId("linha-alterada")).toContainText("Arroz da revisao");
  await expect(page.getByTestId("campo-observacoes")).toContainText("Entrega em 2 dias");
  await expect(page.getByTestId("comparacao-diferenca")).toContainText("R$");

  // trocar o lado direito para o orçamento atual (igual à revisão 2): sem diferença
  await page.getByTestId("comparar-de").selectOption("2");
  await page.getByTestId("comparar-para").selectOption("0");
  await expect(page.getByTestId("sem-mudanca")).toBeVisible();

  // celular e tablet estreito: coluna única e nada de rolagem lateral
  const largura = page.viewportSize()?.width ?? 1280;
  await page.getByTestId("comparar-de").selectOption("1");
  await page.getByTestId("comparar-para").selectOption("2");
  await expect(page.getByTestId("linha-adicionada")).toBeVisible();
  await semRolagemLateral(page, { tolerancia: 1 });
  if (largura <= 720) {
    const caixas = await page.getByTestId("linha-alterada").locator(".rev-par > div").evaluateAll((els) => els.map((e) => e.getBoundingClientRect().top));
    expect(caixas[1]).toBeGreaterThan(caixas[0]); // um lado embaixo do outro
  } else {
    const caixas = await page.getByTestId("linha-alterada").locator(".rev-par > div").evaluateAll((els) => els.map((e) => e.getBoundingClientRect().top));
    expect(Math.abs(caixas[1] - caixas[0])).toBeLessThan(2); // lado a lado
  }

  // restaurar a revisão 1 devolve o orçamento e grava revisão nova
  await page.getByTestId("restaurar-1").click();
  await page.getByRole("button", { name: "Restaurar", exact: true }).last().click();
  await expect(page.getByTestId("revisao-3")).toContainText("Restaurada a revisão 1");
});
