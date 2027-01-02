import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { abrirParte } from "./helpers/cadastro";

// OE-05: aviso de venda no cliente e no produto: editado na ficha, mostrado no pedido e avisado ao escolher no formulário.
// Roda no computador e nos perfis de toque.

test("avisos de venda: ficha do cliente, aviso no formulário e faixa no pedido", async ({ page, request }, info) => {
  const { email, cabecalho: h, get } = await empresaPorApi(request, { prefixo: "avisosv", empresa: "Avisos Venda E2E", nome: "Dono Avisos", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const p = await request.post(base + "/v1/produtos", { headers: h, data: { nome: "Arroz do aviso", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "20,00", aviso_venda: "Produto descontinuado", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] } });
  expect(p.ok(), await p.text()).toBeTruthy();
  const item = (await p.json()).id as string;
  const c = await request.post(base + "/v1/clientes", { headers: h, data: { tipo_pessoa: "PF", nome: "Cliente do aviso", email: "cliente.aviso@nitrous.test", aviso_venda: "Cliente com pendência" } });
  expect(c.ok(), await c.text()).toBeTruthy();
  const cliente = (await c.json()).id as string;
  const o = await request.post(base + "/v1/orcamentos", { headers: h, data: { cliente_id: cliente, data: hoje(), itens: [{ item_id: item, quantidade: "1" }] } });
  expect(o.ok(), await o.text()).toBeTruthy();
  const orc = await o.json();
  expect(orc.avisos_cadastro).toHaveLength(2);

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // a faixa de avisos aparece no pedido
  await page.goto(`/orcamentos/${orc.id}`);
  const faixa = page.getByTestId("avisos-cadastro");
  await expect(faixa).toContainText("Cliente com pendência");
  await expect(faixa).toContainText("Produto descontinuado");

  // a ficha do cliente mostra o aviso e salvar mantém
  await page.goto(`/cadastros/clientes/${cliente}/editar`);
  const campo = page.getByLabel("Aviso na venda");
  await abrirParte(page, "Complementos");
  await expect(campo).toHaveValue("Cliente com pendência");
  await campo.fill("Cliente com pendência no financeiro");
  await page.getByRole("button", { name: /Salvar/ }).first().click();
  await expect.poll(async () => (await get(`/clientes/${cliente}`)).aviso_venda).toBe("Cliente com pendência no financeiro");

  // a ficha do produto também
  await page.goto(`/itens/produtos/${item}/editar`);
  await expect(page.getByLabel("Aviso na venda")).toHaveValue("Produto descontinuado");
});
