import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { entrar } from "./helpers/empresa";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";

// OE-02: o aviso do custo na compra e o rateio de frete visível na compra. Roda no computador e nos perfis de toque.

test("compra: aviso de custo não atualizado e rateio do frete no detalhe", async ({ page, request }, info) => {
  const { email, cabecalho: h, get } = await empresaPorApi(request, { prefixo: "custo", empresa: "Custo Compra E2E", nome: "Dono Custo", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const prod = async (nome: string) => {
    const p = await request.post(base + "/v1/produtos", { headers: h, data: { nome, unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "5" }] } });
    expect(p.ok(), await p.text()).toBeTruthy();
    return (await p.json()).id as string;
  };
  const a = await prod("Arroz do custo");
  const b = await prod("Feijão do custo");
  const f = await request.post(base + "/v1/fornecedores", { headers: h, data: { tipo_pessoa: "PJ", nome: "Fornecedor Custo", razao_social: "Fornecedor Custo Ltda", documento: "04221987000125", email: "forn@nitrous.test" } });
  expect(f.ok(), await f.text()).toBeTruthy();
  const forn = (await f.json()).id as string;

  const cfg = await get("/estoque/configuracoes");
  cfg.compra_ratear = "valor";
  expect((await request.put(base + "/v1/estoque/configuracoes", { headers: h, data: cfg })).ok()).toBeTruthy();
  const c = await request.post(base + "/v1/compras-produtos", {
    headers: h,
    data: { fornecedor_id: forn, data_emissao: hoje(), frete: "20,00", itens: [{ item_id: a, quantidade: "1", custo_unit: "30,00" }, { item_id: b, quantidade: "1", custo_unit: "10,00" }] },
  });
  expect(c.ok(), await c.text()).toBeTruthy();
  const itens = (await c.json()).itens as { rateio: string }[];
  expect(itens.map((i) => i.rateio)).toEqual(["15.00", "5.00"]);

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto("/estoque/compras-produtos");
  // no celular a compra vira cartão (.lista-cartao); no computador e no tablet largo, linha da tabela
  await page.locator('[data-testid="linha-compra"], .lista-cartao').locator("visible=true").first().click();
  await expect(page.getByText(/de frete e impostos no custo/).first()).toBeVisible();

  // com "Não atualizar" (o padrão) a compra nova avisa que o custo não muda
  await page.goto("/estoque/compras-produtos");
  if (perfil(info).celular) await page.getByRole("link", { name: "Nova compra", exact: true }).click();
  else await page.getByTestId("nova-compra").click();
  await expect(page.getByRole("note")).toContainText("não é atualizado");
});
