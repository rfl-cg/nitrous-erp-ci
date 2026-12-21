import { hoje, somarDias } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// COM-04: previsão de entrega da compra, «confirmado pelo fornecedor» e a lista «Compras atrasadas». Roda no computador e em todos os
// perfis de toque. Nada é enviado ao fornecedor: a confirmação é só um registro.

test("previsão de entrega: registra, confirma e a compra vencida aparece em «Atrasadas»", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email, cabecalho: h, get } = await empresaPorApi(request, { prefixo: "atrasada", empresa: "Atrasadas E2E", nome: "Dono Atrasadas", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const p = await request.post(base + "/v1/produtos", {
    headers: h,
    data: { nome: "Caderno atrasado", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, minimo: "0", maximo: "0", atual: "5" }] },
  });
  expect(p.ok(), await p.text()).toBeTruthy();
  const item = (await p.json()).id as string;
  const f = await request.post(base + "/v1/fornecedores", { headers: h, data: { tipo_pessoa: "PJ", nome: "Papelaria Atraso", razao_social: "Papelaria Atraso Ltda", documento: "04221987000125", email: "atraso@nitrous.test" } });
  expect(f.ok(), await f.text()).toBeTruthy();
  const forn = (await f.json()).id as string;
  const sits = await get("/situacoes-compra");
  const c = await request.post(base + "/v1/compras-produtos", {
    headers: h,
    data: { fornecedor_id: forn, data_emissao: hoje(), situacao_id: sits[0].id, itens: [{ item_id: item, quantidade: "10", custo_unit: "5,00" }] },
  });
  expect(c.ok(), await c.text()).toBeTruthy();

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto("/estoque/compras-produtos");
  await expect(page.getByTestId("filtro-compras-atrasadas")).toHaveCount(0); // sem previsão vencida, o filtro nem aparece
  await page.getByTestId("linha-compra").first().click();
  const previsao = page.getByTestId("previsao-da-compra");
  await expect(previsao).toBeVisible();
  await page.getByTestId("previsao-data").fill(somarDias(hoje(), -2));
  await page.getByTestId("previsao-confirmado").check();
  await page.getByTestId("previsao-salvar").click();
  await expect(page.getByText("Previsão de entrega salva")).toBeVisible();
  await expect(page.getByTestId("compra-atrasada-aviso")).toContainText("Atrasada há 2 dias");
  await expect(previsao).toContainText("Confirmado em");

  // sem rolagem lateral nos perfis de toque
  if (info.project.use.isMobile) {
    const largura = await previsao.evaluate((el) => ({ sw: el.scrollWidth, cw: el.clientWidth }));
    expect(largura.sw).toBeLessThanOrEqual(largura.cw + 1);
  }
  await page.keyboard.press("Escape");

  // o filtro com a contagem aparece e leva só às atrasadas, mesmo fora do período
  const filtro = page.getByTestId("filtro-compras-atrasadas");
  await expect(filtro).toContainText("1");
  await filtro.click();
  await expect(page.getByTestId("linha-compra")).toHaveCount(1);
  await expect(page.getByTestId("compra-atrasada").first()).toContainText("atrasada 2 dias");

  // a mesma lista abre direto pelo link da Agenda e do sino
  await page.goto("/estoque/compras-produtos/atrasadas");
  await expect(page.getByTestId("linha-compra")).toHaveCount(1);

  // recebida por inteiro, a compra sai da lista
  const id = (await c.json()).id as string;
  const rec = await request.post(base + `/v1/compras-produtos/${id}/recebimentos`, { headers: h, data: { restante: true } });
  expect(rec.ok(), await rec.text()).toBeTruthy();
  await page.reload();
  await expect(page.getByTestId("linha-compra")).toHaveCount(0);
});
