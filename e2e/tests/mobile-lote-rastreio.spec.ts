import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { medirLayout, type OpcoesLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { hoje, somarDias } from "./datas";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// LOT-02: rastreabilidade do lote (recall). Roda no computador e nos perfis de toque (sem amarrar nada ao nome do perfil). Cobre o
// botão «Rastrear» em A vencer, a busca de lote já vendido, a história (de onde veio, para onde foi), o consumidor sem cadastro e a
// lista de clientes com os botões de exportar e «Avisar clientes» (que só prepara o público).

test("rastreio do lote: de onde veio, para quem foi, clientes e aviso preparado", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "lote.rastreio", empresa: "Rastreio E2E", nome: "Dono Rastreio", base }, info);
  const toque = perfil(info).toque;
  const layout = async (o: OpcoesLayout = {}) => {
    const problemas = await medirLayout(page, o);
    expect(toque ? problemas : problemas.filter((x) => x.startsWith("rolagem"))).toEqual([]);
  };
  const loja = (await get("/lojas"))[0].id as string;
  const unidades = await get("/unidades");
  const controle = { ativo: true, alerta_dias: 30, saida: "fefo", vencido: "bloquear", validade_obrigatoria: true };
  const produto = await post("/produtos", { nome: "Iogurte Recall 170 g", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "20,00", lojas: [{ loja_id: loja, atual: "0" }], controle_lote: controle });
  await post("/ajustes-estoque", { tipo: "entrada", itens: [{ item_id: produto.id, quantidade: "30", lote: "RC1", validade: somarDias(hoje(), 30) }] });
  // A API de vendas exige o cliente: a venda sem ficha («Consumidor») só nasce de canal e fica no teste Go (lotes_rastreio_test.go)
  const cli = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente do Recall" });
  await post("/vendas", { cliente_id: cli.id, data: hoje(), itens: [{ item_id: produto.id, quantidade: "30" }] }); // o lote zera

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // o lote já saiu todo: não está em «A vencer», mas a busca do rastreio o acha
  await page.goto("/estoque/lotes");
  if (perfil(info).celular) {
    await page.getByRole("button", { name: "Mais ações" }).click();
    await page.getByRole("button", { name: "Rastrear lote" }).click();
  } else {
    await page.getByTestId("rastrear-lote").click();
  }
  const busca = page.getByRole("dialog", { name: "Rastrear um lote" });
  await busca.getByLabel("Buscar lote para rastrear").fill("rc1");
  await layout();
  await busca.getByTestId("rastro-busca-lista").getByRole("button", { name: /RC1/ }).click();

  const rastreio = page.getByRole("dialog", { name: "Rastreio do lote" });
  const corpo = rastreio.getByTestId("rastreio-lote");
  await expect(corpo).toContainText("Iogurte Recall 170 g");
  await expect(corpo.getByTestId("rastro-tras")).toContainText("Ajuste de entrada");
  await expect(corpo.getByTestId("rastro-frente")).toContainText("Venda");
  await expect(corpo.getByTestId("rastro-frente")).toContainText("Cliente do Recall");
  await expect(corpo.getByTestId("rastro-clientes")).toContainText("Cliente do Recall");
  await expect(corpo.getByTestId("rastro-clientes-titulo")).toContainText("(1)");
  await layout();

  // exportar a lista (CSV) e preparar o público sem enviar nada
  const baixa = page.waitForEvent("download").catch(() => null);
  await corpo.getByRole("button", { name: "CSV" }).click();
  expect(await baixa).not.toBeNull();
  await corpo.getByTestId("avisar-clientes").click();
  await expect(page.getByText("Público preparado em Marketing. Nada foi enviado.")).toBeVisible();
  const publicos = await get("/marketing/publicos");
  expect(publicos.items.some((p: { nome: string }) => p.nome.includes("Recall lote RC1"))).toBeTruthy();
});
