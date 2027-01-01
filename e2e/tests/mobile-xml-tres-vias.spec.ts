import { DIA_FISCAL } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";
import { expect, test } from "@playwright/test";

// COM-03: ao importar o XML da NF-e, a tela mostra a conferência com o pedido de compra aberto do fornecedor
// (pedido × nota × recebido). Só informa: dá para seguir com a compra. Computador e todos os perfis de toque.

// nfe:ok o helper xmlNota só gera 2 × 10,00; aqui a quantidade e o valor da nota variam para divergir do pedido de compra (COM-03)
const nota = (qtd: string, valor: string) =>
  Buffer.from(`<?xml version="1.0" encoding="UTF-8"?><nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe29261104221987000125550010000300011000300011" versao="4.00">
<ide><nNF>30001</nNF><dhEmi>2026-11-06T10:00:00-03:00</dhEmi></ide><emit><CNPJ>04221987000125</CNPJ><xNome>Papelaria Tres Vias Ltda</xNome></emit>
<det nItem="1"><prod><cProd>C1</cProd><cEAN>SEM GTIN</cEAN><xProd>CANETA TRES VIAS</xProd><NCM>39249000</NCM><uCom>UN</uCom><qCom>${qtd}</qCom><vUnCom>1</vUnCom><vProd>${valor}</vProd></prod><imposto></imposto></det>
<total><ICMSTot><vNF>${valor}</vNF></ICMSTot></total></infNFe></NFe></nfeProc>`);

test("importar XML mostra a conferência com o pedido de compra e deixa seguir", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email, get, post } = await empresaPorApi(page.request, { prefixo: "tresvias", empresa: "Três vias E2E", nome: "Dono Três Vias", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const caneta = (await post("/produtos", { nome: "Caneta tres vias", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, minimo: "0", maximo: "0", atual: "5" }] })).id as string;
  const forn = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Papelaria Tres Vias", razao_social: "Papelaria Tres Vias Ltda", documento: "04221987000125", email: "tv@nitrous.test" })).id as string;
  const sits = await get("/situacoes-compra");
  await post("/compras-produtos", { fornecedor_id: forn, data_emissao: DIA_FISCAL, situacao_id: sits[0].id, itens: [{ item_id: caneta, quantidade: "100", custo_unit: "5,00" }] });
  // um segundo pedido aberto, mais novo: é o escolhido sozinho; o primeiro aparece como outro pedido para vincular
  await post("/compras-produtos", { fornecedor_id: forn, data_emissao: DIA_FISCAL, situacao_id: sits[0].id, itens: [{ item_id: caneta, quantidade: "50", custo_unit: "5,00" }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto("/estoque/compras-produtos");
  await page.getByTestId("arquivo-xml").setInputFiles({ name: "nota.xml", mimeType: "text/xml", buffer: nota("90", "495.00") });
  const faixa = page.getByTestId("conferencia-nota");
  await expect(faixa).toBeVisible();
  await expect(faixa).toContainText("Conferência com o pedido nº 2");
  // vincular a outro pedido refaz a conferência
  await faixa.getByTestId("conferencia-trocar-pedido").selectOption({ index: 1 });
  await expect(faixa).toContainText("Conferência com o pedido nº 1");
  await expect(faixa.getByTestId("conferencia-linha")).toContainText("Caneta tres vias");
  await expect(faixa.getByTestId("conferencia-linha")).toContainText("quantidade, preço");
  if (info.project.use.isMobile) {
    const largura = await faixa.evaluate((el) => ({ sw: el.scrollWidth, cw: el.clientWidth }));
    expect(largura.sw).toBeLessThanOrEqual(largura.cw + 1);
  }
  // sem rolagem lateral também em 360 px (a faixa e o seletor quebram linha)
  await semRolagemLateral(page);
  // divergência não trava: o formulário da compra segue editável
  await expect(page.getByTestId("salvar-compra")).toBeVisible();
  // trocar o fornecedor tira a faixa e o vínculo: salvar continua funcionando
  await page.getByRole("button", { name: "Alterar fornecedor" }).click();
  await expect(faixa).toHaveCount(0);
});
