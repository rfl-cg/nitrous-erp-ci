import { hoje, somarDias } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// ORC-02: orçamento perto da validade vira item da Agenda do vendedor (camada «Retomar orçamentos») e aviso no sino, só depois que a
// empresa liga a rotina em Vendas › Auxiliares › Configurações. Nada é enviado ao cliente. Roda no computador e nos perfis de toque.

test("retomar orçamento: liga a rotina, o item aparece na agenda e abre o orçamento", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const toque = !!info.project.use.hasTouch;
  const { email, get, post } = await empresaPorApi(request, { prefixo: "retomar", empresa: "Retomar E2E", nome: "Dono Retomar", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const p = await post("/produtos", { nome: "Arroz do retomar", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "20,00", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] });
  const item = p.id as string;
  const c = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Retomar", email: "cliente.retomar@nitrous.test" });
  const cliente = c.id as string;
  const o = await post("/orcamentos", { cliente_id: cliente, data: hoje(), validade_ate: somarDias(hoje(), 2), itens: [{ item_id: item, quantidade: "1" }] });
  const orcamento = o.id as string;

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // Desligado (padrão): a lista de retomar vem vazia.
  expect((await get("/orcamentos/retomar")).itens).toHaveLength(0);

  // Ligar na tela de configurações.
  await page.goto("/vendas/auxiliares?aba=config");
  const chave = page.getByRole("switch", { name: "Lembrar o vendedor de retomar orçamentos" });
  await expect(chave).toBeVisible();
  await chave.click();
  await expect(page.getByLabel("Dias sem resposta para retomar o orçamento")).toBeVisible();
  await expect(page.getByLabel("Dias antes da validade para retomar o orçamento")).toHaveValue("2");
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo: toque ? 44 : 0 });
  await page.getByRole("button", { name: /Salvar/ }).first().click();
  await expect(page.getByText("Configurações salvas")).toBeVisible();

  // A agenda mostra o orçamento na camada «Retomar orçamentos» e o item abre o orçamento.
  await page.goto("/agenda");
  await page.getByTestId("agenda-visao-lista").click();
  const linha = page.getByTestId("agenda-item").filter({ hasText: "Retomar orçamento nº" });
  await expect(linha.first()).toBeVisible();
  await expect(linha.first()).toHaveAttribute("data-camada", "retomadas");
  await semRolagemLateral(page);
  await linha.first().click();
  await expect(page.getByTestId("agenda-detalhe")).toContainText("somente leitura");
  await expect(page.getByTestId("agenda-abrir-origem")).toBeVisible();
  expect((await get("/orcamentos/retomar")).itens.map((i: { id: string }) => i.id)).toContain(orcamento);
});
