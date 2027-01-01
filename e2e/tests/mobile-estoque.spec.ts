import { expect, test } from "@playwright/test";
import { verificaAbasRolaveis, verificaLayout, verificaNaTela, semRolagemLateral, aplicarTema } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { hoje as hojeBR } from "./datas";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { definirQtdEstoque, salvarAjuste } from "./helpers/estoque-celular";
import { TEMPO } from "./helpers/tempos";

test("estoque: listas, lote, detalhes e formularios por toque", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const touch = perfil(info).toque;
  const celular = perfil(info).celular;
  const email = emailUnico("m11", info);
  await cadastrarEmpresa(page, "Estoque M11", email, { nome: "Admin M11" });
  const { get, post } = await apiLogada(page.request, email);
  const lojas = await get("/lojas");
  const fornecedor = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor M11" });
  const produto = await post("/produtos", { nome: "Produto M11", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "20" }] });
  const servico = await post("/servicos", { nome: "Servico M11", lojas: [{ loja_id: lojas[0].id }] });
  const destino = await post("/lojas", { nome: "Destino M11" });
  const itens = [{ item_id: produto.id, quantidade: "2" }];
  const hoje = hojeBR();
  await post("/ajustes-estoque", { tipo: "entrada", itens });
  await post("/transferencias", { loja_origem_id: lojas[0].id, loja_destino_id: destino.id, itens });
  const cotacao = await post("/cotacoes", { data: hoje, fornecedores: [{ fornecedor_id: fornecedor.id, email: "fornecedor@nitrous.test" }], itens });
  for (const [rota, item] of [["compras-produtos", produto], ["compras-servicos", servico]] as const) {
    await post(`/${rota}`, { fornecedor_id: fornecedor.id, data_emissao: hoje, itens: [{ item_id: item.id, quantidade: "1", custo_unit: "10" }] });
  }
  for (const rota of ["movimentacoes", "ajustes", "transferencias", "cotacoes", "compras-produtos", "compras-servicos"]) {
    const cel10 = celular && ["cotacoes", "compras-produtos", "compras-servicos"].includes(rota);
    await page.goto(`/estoque/${rota}`);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    const celNova = celular && ["movimentacoes", "ajustes", "transferencias"].includes(rota);
    await expect(page.locator(celNova ? ".cel-lista > li"
      : cel10 ? '[data-testid="linha-compra"], [data-testid="linha-cotacao"]'
      : celular ? ".lista-cartao" : "tbody tr").first()).toBeVisible();
    for (const theme of ["light", "dark"]) {
      await aplicarTema(page, theme);
      if (touch) await verificaLayout(page, { navegacao: ".top, .gv, .lista-cartao input, .lista-cartao .icon-btn" });
      await page.screenshot({ path: info.outputPath(`${rota}-${theme}.png`), fullPage: true });
    }
    // G-01: no tablet em pé o valor nunca sai da tela; as abas do módulo avisam que rolam
    if (touch && rota === "transferencias" && perfil(info).tabletEstreito) await verificaNaTela(page.getByRole("columnheader", { name: "Valor total" }), "Valor total");
    if (touch && !celNova && !cel10) await verificaAbasRolaveis(page);
    if (celular && ["cotacoes", "compras-produtos", "compras-servicos"].includes(rota)) {
      // CEL-10: no celular a seleção entra por «Mais ações» → «Selecionar» (TopoSelecao + RodapeTarefa)
      const linhaCel = page.locator('[data-testid="linha-compra"], [data-testid="linha-cotacao"]').first();
      await page.getByRole("button", { name: "Mais ações" }).click();
      await page.getByRole("button", { name: "Selecionar", exact: true }).click();
      await linhaCel.getByRole("checkbox").click();
      await expect(page.getByRole("button", { name: "Excluir selecionadas", exact: true })).toBeVisible();
      await page.getByRole("button", { name: "Fechar seleção", exact: true }).click();
    }
    if (celular && rota === "compras-produtos") {
      const linhaCel = page.getByTestId("linha-compra").first();
      await expect(linhaCel.locator(".cel-situacao")).toBeVisible();
      await page.getByRole("button", { name: "Mais ações" }).click();
      await page.getByRole("button", { name: "Selecionar", exact: true }).click();
      await linhaCel.getByRole("checkbox").click();
      await page.getByRole("button", { name: "Excluir selecionadas", exact: true }).click();
      await page.getByRole("dialog").getByRole("button", { name: "Excluir", exact: true }).click();
      await expect(page.getByTestId("linha-compra")).toHaveCount(0);
    }
  }
  for (const rota of ["ajustes/novo", "transferencias/nova", "cotacoes/nova", "compras-produtos/nova", "compras-servicos/nova", "auxiliares?aba=config"]) {
    await page.goto(`/estoque/${rota}`);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    if (touch) await verificaLayout(page, { formularios: true });
    if (rota === "ajustes/novo") {
      const busca = page.getByLabel("Buscar produto por nome, código ou leitor", { exact: true });
      if (touch) {
        await page.getByRole("button", { name: "Buscar produto por nome, c\u00f3digo ou leitor", exact: true }).click();
        await page.getByRole("dialog").getByRole("textbox").fill("Produto M11");
      } else await busca.fill("Produto M11");
      await page.getByRole("option", { name: /Produto M11/ }).first().click();
      await definirQtdEstoque(page, celular, "Produto M11", "3");
      if (touch) await verificaLayout(page, { formularios: true });
      await salvarAjuste(page, celular);
      await expect(page.getByText(/Ajuste.*salvo/)).toBeVisible();
    }
  }
  if (touch) {
    // G-04: nota importada (Importar XML) com item sem vínculo: a busca "Vincular a…" não pode empurrar a página para os lados
    await page.goto("/estoque/compras-produtos");
    await page.evaluate((hoje) => sessionStorage.setItem("compra-xml", JSON.stringify({
      data_emissao: hoje, total: "100.00", frete: "5.00", transportadora_id: "", ja_importada: null, nfe_numero: "000123456", nfe_chave: "35".repeat(22),
      fornecedor: { id: "", nome: "Distribuidora Atacadista Nacional de Produtos Alimenticios Ltda", fantasia: "", documento: "12345678000199", ie: "" },
      itens: [
        { item_id: "", item_nome: "", nome: "Mercadoria importada com descrição longa sem vínculo ao cadastro", codigo: "COD-0001-LONGO", ean: "", ncm: "", unidade: "UN", quantidade: "10", custo_unit: "12.50", valor_nota: "125.00" },
        { item_id: "", item_nome: "", nome: "Outro item da nota", codigo: "X2", ean: "", ncm: "", unidade: "CX", quantidade: "3", custo_unit: "9.00", valor_nota: "27.00" },
      ],
      parcelas: [{ vencimento: hoje, valor: "50.00", forma: "boleto" }, { vencimento: hoje, valor: "55.00", forma: "boleto" }],
    })), hoje);
    await page.goto("/estoque/compras-produtos/nova");
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
    await expect(page.getByText("2 itens da nota sem produto no cadastro")).toBeVisible();
    if (celular) {
      // CEL-10: no celular o vínculo abre numa folha a partir do botão «Vincular» da linha
      await page.getByTestId("xml-vincular").first().click();
      await expect(page.getByRole("button", { name: "Vincular a…" }).first()).toBeVisible();
      await page.keyboard.press("Escape");
    } else {
      await expect(page.getByRole("button", { name: "Vincular a…" }).first()).toBeVisible();
    }
    await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1, mensagem: "rolagem horizontal da compra importada" });
  }
  await page.goto(`/estoque/cotacoes/${cotacao.id}`);
  await expect(page.getByTestId("comparativo")).toContainText("Fornecedor M11");
  if (touch) await verificaLayout(page);
  const link = await page.getByTestId("link-Fornecedor M11").getAttribute("href");
  expect(link).toBeTruthy();
  await page.goto(link!);
  await page.getByLabel("Pre\u00e7o de Produto M11").fill("9,00");
  if (touch) await verificaLayout(page, { formularios: true });
  await page.getByTestId("enviar-resposta").click();
  await expect(page.getByTestId("resposta-ok")).toBeVisible();
});
