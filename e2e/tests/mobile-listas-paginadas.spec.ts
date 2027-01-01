import { conferirAlturaDeToque } from "./helpers/layout";
import { test, expect } from "@playwright/test";
import { perfil } from "./helpers/perfil";
import { contarRequisicoes } from "./helpers/requisicoes";
import { hoje as hojeBR } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// PAG-01: no toque (celular e tablet) a lista de Vendas pede 30 por vez e «Carregar mais» traz a página seguinte;
// no computador continua uma chamada só com per_page=200 e sem botão. O total do rodapé não muda.
test("Vendas pagina de 30 em 30 no toque e pede 200 de uma vez no computador", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const email = emailUnico("paginadas", info);
  await cadastrarEmpresa(page, "Teste paginação", email, { nome: "Admin paginação" });
  const { get, post } = await apiLogada(page.request, email);
  const cliente = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente paginação" });
  const lojas = await get("/lojas");
  const produto = await post("/produtos", { nome: "Produto paginação", lojas: [{ loja_id: lojas[0].id, atual: "500" }] });
  const hoje = hojeBR();
  const total = 70;
  for (let i = 0; i < total; i++) {
    await post("/vendas", { cliente_id: cliente.id, data: hoje, itens: [{ item_id: produto.id, quantidade: "1", valor_unit: "10,00" }], condicao: "sem" });
  }

  const pedidos = contarRequisicoes(page, "GET", "/v1/vendas");
  await page.goto("/vendas");
  const linhas = page.locator('[data-testid="linha-venda"]');
  // no celular a quantidade fica no total do alto e a próxima página vem sozinha perto do fim (o botão segue ali)
  const { celular } = perfil(info);
  const rodape = celular ? page.getByTestId("total-da-lista") : page.locator(".pager", { hasText: "vendas" });

  // o toque é a regra (celular e tablet, inclusive o de 1024 px sem isMobile), não o isMobile
  if (!perfil(info).toque) {
    await expect(linhas).toHaveCount(total);
    await expect(rodape).toContainText(`${total} vendas`);
    await expect(page.getByTestId("carregar-mais")).toHaveCount(0);
    expect(pedidos.some((p) => p.includes("per_page=200"))).toBe(true);
    expect(pedidos.some((p) => p.includes("per_page=30"))).toBe(false);
    return;
  }

  await expect(linhas).toHaveCount(30);
  expect(pedidos.some((p) => p.includes("per_page=30") && p.includes("page=1"))).toBe(true);
  expect(pedidos.some((p) => p.includes("per_page=200"))).toBe(false);
  await expect(rodape).toContainText(`${total} vendas`);
  const botao = page.getByTestId("carregar-mais");
  await expect(botao).toHaveText("Carregar mais 30");
  conferirAlturaDeToque((await botao.boundingBox())!.height);
  const carregarMais = () => (celular ? botao.scrollIntoViewIfNeeded() : botao.click());
  await carregarMais();
  await expect(linhas).toHaveCount(60);
  expect(pedidos.some((p) => p.includes("per_page=30") && p.includes("page=2"))).toBe(true);
  await expect(rodape).toContainText(`${total} vendas`);
  await expect(botao).toHaveText("Carregar mais 10");
  await carregarMais();
  await expect(linhas).toHaveCount(total);
  await expect(botao).toHaveCount(0);
  await expect(rodape).toContainText(`${total} vendas`);
});
