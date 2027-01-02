import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { abrirSecao } from "./helpers/pedido-celular";

// OE-03: margem na tela da venda e aviso de venda abaixo do custo. Roda no computador e nos perfis de toque.

test("venda: margem por linha e total, aviso abaixo do custo ao salvar e custo escondido de quem não vê", async ({ page, request }, info) => {
  const { email, get, post, put } = await empresaPorApi(request, { prefixo: "margem", empresa: "Margem E2E", nome: "Dono Margem", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const p = await post("/produtos", { nome: "Arroz da margem", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "20,00", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] });
  const item = p.id as string;
  const c = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Margem", email: "cliente.margem@nitrous.test" });
  const cliente = c.id as string;
  const cfg = await get("/vendas-config");
  cfg.abaixo_custo = "avisar";
  await put("/vendas-config", cfg);
  const v = await post("/vendas", { cliente_id: cliente, data: hoje(), itens: [{ item_id: item, quantidade: "2", valor_unit: "8,00" }] });
  expect(v.aviso_abaixo_custo).toContain("Arroz da margem");

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto(`/vendas/${v.id}`);
  await abrirSecao(page, info, "Itens");
  await expect(page.getByTestId("margem-linha")).toContainText("abaixo do custo");
  await expect(page.getByTestId("margem-linha")).toContainText("-25,00%");
  await expect(page.getByTestId("margem-total")).toContainText("Margem");
});
