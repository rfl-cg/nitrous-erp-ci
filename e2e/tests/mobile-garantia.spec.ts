import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { configFiscal } from "./helpers/nfse";

// GAR-01: «Garantia (meses)» na ficha do item, garantia impressa na venda e consulta Vendas › Garantia.
// Roda no computador e em todos os perfis de toque; nada amarrado ao nome do perfil.

test("garantia: prazo no item, impressa na venda e consulta por cliente", async ({ page, request, isMobile }, info) => {
  const { email, get, post, put } = await empresaPorApi(request, { prefixo: "garantia", empresa: "Garantia E2E", nome: "Dono Garantia", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const prod = await post("/produtos", { nome: "Furadeira garantida", unidade_id: unidades[0].id, custo: "100,00", despesas_acessorias: "0", garantia_meses: 12, lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "5" }] });
  const cli = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Garantia", documento: "52998224725", email: "garantia@nitrous.test" });
  const venda = await post("/vendas", { cliente_id: cli.id, data: hoje(), itens: [{ item_id: prod.id, quantidade: "1" }] });
  // venda antiga: com o prazo do item (12 meses) já passou da garantia
  const antiga = await post("/vendas", { cliente_id: cli.id, data: "2024-01-10", itens: [{ item_id: prod.id, quantidade: "1" }] });
  // orçamento que vira venda também ganha a garantia
  const orc = await post("/orcamentos", { cliente_id: cli.id, data: hoje(), itens: [{ item_id: prod.id, quantidade: "1" }] });
  const gerada = await post(`/orcamentos/${orc.id}/gerar-venda`, {});
  expect((await get(`/vendas/${gerada.id}`)).itens[0].garantia_ate).toBeTruthy();

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // a ficha mostra o prazo gravado
  await page.goto(`/itens/produtos/${prod.id}/editar`);
  await expect(page.getByTestId("garantia-meses")).toHaveValue("12");

  // a impressão da venda traz a garantia por linha
  await page.goto(`/imprimir/venda?ids=${venda.id}`);
  await expect(page.getByTestId("documento")).toContainText("Garantia válida até");

  // o DANFE da nota da venda traz a garantia num bloco fora do documento fiscal
  await put("/fiscal/config", configFiscal("Garantia E2E Ltda", "Garantia E2E"));
  const nota = await post("/fiscal/nfe/de-venda", { pedido_id: venda.id });
  await page.goto(`/imprimir/danfe?modelo=55&ids=${nota.id}`);
  const garantiaDanfe = page.getByTestId("danfe-garantia");
  await expect(garantiaDanfe).toContainText("Garantia da loja (não faz parte do DANFE)");
  await expect(garantiaDanfe).toContainText(/Furadeira garantida: válida até \d{2}\/\d{2}\/\d{4}/);
  if (isMobile) {
    await semRolagemLateral(page, { referencia: "janela" });
  }

  // consulta por CPF (com máscara) e abertura da devolução
  await page.goto("/vendas/garantia");
  await page.getByTestId("garantia-busca").fill("529.982.247-25");
  const linha = page.getByTestId("linha-garantia");
  await expect(linha).toHaveCount(3);
  await expect(page.locator('[data-situacao="vencida"]')).toHaveCount(1);
  await expect(page.locator('[data-situacao="em_garantia"]')).toHaveCount(2);
  await expect(linha.first()).toContainText("Furadeira garantida");
  await page.getByTestId("abrir-devolucao").first().click();
  await expect(page).toHaveURL(/\/vendas\/devolucoes\/nova/);

  // por número da venda, sem rolagem lateral no celular
  await page.goto("/vendas/garantia");
  await page.getByTestId("garantia-numero").fill(String(antiga.numero_venda));
  await expect(page.getByTestId("linha-garantia")).toHaveCount(1);
  await expect(page.getByTestId("linha-garantia")).toHaveAttribute("data-situacao", "vencida");
  await expect(page.getByTestId("abrir-devolucao")).toHaveCount(0);
  if (isMobile) {
    await semRolagemLateral(page, { referencia: "janela" });
  }
});
