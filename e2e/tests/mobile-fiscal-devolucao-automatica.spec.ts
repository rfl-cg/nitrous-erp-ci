import { DIA_FISCAL } from "./datas";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { verificaNaTela, emTodasAsLarguras } from "./helpers/layout";
import { API_BASE as base } from "./helpers/ambiente";
import { chave as chaveNfe } from "./helpers/nfe-xml";
import { abrirSecao } from "./helpers/pedido-celular";
import { parteDaNota } from "./helpers/nota-celular";

const emitente = "04221987000125";
const lojaDoc = "11222333000181";
// chave pelo helper comum (o AAMM é o do dhEmi, que não é o dia fiscal)
const DIA_EMISSAO = "2026-11-05";
const chave = chaveNfe(emitente, 1, DIA_EMISSAO);
// nfe:ok XML de compra do fornecedor (raiz NFe, ICMS00 sem PIS/COFINS, destinatário só com o CNPJ, sem protocolo), lido por /v1/compras/xml; só a chave vem do helper
const xml = `<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe Id="NFe${chave}">
  <ide><mod>55</mod><serie>1</serie><nNF>1</nNF><dhEmi>${DIA_EMISSAO}T10:00:00-03:00</dhEmi><tpNF>1</tpNF><finNFe>1</finNFe><tpAmb>2</tpAmb></ide>
  <emit><CNPJ>${emitente}</CNPJ><xNome>Fornecedor Fiscal</xNome><IE>123456789</IE><enderEmit><xLgr>Rua do Fornecedor</xLgr><nro>1</nro><xBairro>Centro</xBairro><cMun>3550308</cMun><xMun>São Paulo</xMun><UF>SP</UF><CEP>01001000</CEP></enderEmit></emit>
  <dest><CNPJ>${lojaDoc}</CNPJ></dest>
  <det nItem="1"><prod><cProd>FORN-001</cProd><xProd>Esponja devolvida</xProd><NCM>39249000</NCM><CFOP>5102</CFOP><uCom>UN</uCom><qCom>2.0000</qCom><vUnCom>10.00</vUnCom><vProd>20.00</vProd></prod>
    <imposto><ICMS><ICMS00><orig>0</orig><CST>00</CST><vBC>20.00</vBC><pICMS>18.00</pICMS><vICMS>3.60</vICMS></ICMS00></ICMS></imposto></det>
  <total><ICMSTot><vNF>20.00</vNF></ICMSTot></total></infNFe></NFe>`;

async function prepararFiscal(page: Page, info: TestInfo, crt: 1 | 3, extra: Record<string, unknown> = {}) {
  const empresaApi = await empresaPorApi(page.request, { prefixo: "fiscal.dev", empresa: "Devolução Fiscal E2E", nome: "Dono Fiscal", base, verificarGet: true }, info);
  await empresaApi.put("/fiscal/config", {
    razao_social: "Devolução Fiscal Ltda", cnpj: lojaDoc, fantasia: "Devolução Fiscal", ie: "123456789", im: "", cnae: "4711302", crt,
    cep: "01001000", logradouro: "Rua da Loja", numero: "10", complemento: "", bairro: "Centro", cidade: "São Paulo", uf: "SP", codigo_municipio: "3550308",
    telefone: "1130000000", email: "fiscal@nitrous.test",
    nfe: { ambiente: 2, serie: 1, ultimo: 0, icms_fora_base_piscofins: false, danfe_simplificado: false, info_complementar: "" },
    nfce: { ambiente: 2, serie: 2, ultimo: 0, id_token: "000001", info_complementar: "" },
    xml_autorizados: [], ...extra,
  });
  return empresaApi;
}

test("compra: gera rascunho e navega entre devolução e NF-e", async ({ browser }, info) => {
  const page = await browser.newPage();
  try {
    const empresaApi = await prepararFiscal(page, info, 3);
    const [lojas, unidades, situacoes] = await Promise.all([
      empresaApi.get("/lojas"), empresaApi.get("/unidades"), empresaApi.get("/situacoes-compra"),
    ]);
    const produto = await empresaApi.post("/produtos", { nome: "Esponja devolvida", ncm: "39249000", unidade_id: unidades[0].id, custo: "10", lojas: [{ loja_id: lojas[0].id, atual: "5" }] });
    const fornecedor = await empresaApi.post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Fiscal", documento: emitente, email: "fornecedor@nitrous.test" });
    const previa = await page.request.post(base + "/v1/compras/xml", { headers: empresaApi.cabecalho, multipart: {
      arquivo: { name: "compra.xml", mimeType: "text/xml", buffer: Buffer.from(xml) },
    } });
    expect(previa.ok(), await previa.text()).toBeTruthy();
    const compraXML = await previa.json();
    const compra = await empresaApi.post("/compras-produtos", {
      fornecedor_id: fornecedor.id, data_emissao: DIA_FISCAL, situacao_id: situacoes[2].id,
      nfe_chave: chave, comprovante_xml: compraXML.comprovante_xml,
      itens: [{ item_id: produto.id, quantidade: "2", custo_unit: "10", n_item_xml: 1 }],
    });
    await page.goto(`/estoque/compras-produtos?compra=${compra.id}`);
    await page.getByTestId("devolver-ao-fornecedor").click();
    await page.getByLabel("Quantidade a devolver de Esponja devolvida").fill("1");
    await page.getByTestId("confirmar-devolucao-compra").click();
    const modal = page.getByTestId("devolucao-compra-feita");
    const gerar = modal.getByRole("button", { name: "Gerar NF-e de devolução" });
    const perfil = page.viewportSize()!;
    const larguras = info.project.use.hasTouch ? [perfil.width] : [1920, 1366];
    await emTodasAsLarguras(page, async () => {
      await verificaNaTela(gerar);
    }, { larguras, altura: perfil.height });
    await gerar.click();
    const abrir = modal.getByRole("link", { name: "Ver NF-e de devolução" });
    await expect(abrir).toBeVisible();
    const href = (await abrir.getAttribute("href"))!;
    await abrir.click();
    await expect(page).toHaveURL(new RegExp(href + "$"));
    const nota = await empresaApi.get(href);
    expect(nota).toMatchObject({ status: "rascunho", finalidade: 4, tipo_operacao: 1, nfe_referenciadas: [chave] });
    expect(nota.itens[0].impostos.icms).toMatchObject({ situacao: "00", base: "10.00", valor: "1.80" });
    await page.getByRole("link", { name: "Ver devolução ao fornecedor" }).click();
    const devolucoes = page.getByTestId("devolucoes-da-compra");
    await expect(devolucoes.getByRole("link", { name: "Ver NF-e de devolução" })).toHaveAttribute("href", href);
  } finally {
    await page.close();
  }
});

test("venda: gera NF-e pelo assistente e consulta o vínculo pela lista e pela venda", async ({ browser, isMobile }, info) => {
  const page = await browser.newPage();
  try {
    const empresaApi = await prepararFiscal(page, info, 1);
    const [lojas, unidades] = await Promise.all([empresaApi.get("/lojas"), empresaApi.get("/unidades")]);
    const produto = await empresaApi.post("/produtos", {
      nome: "Arroz devolvido", ncm: "10063021", unidade_id: unidades[0].id, custo: "10",
      lojas: [{ loja_id: lojas[0].id, atual: "5" }],
    });
    const cliente = await empresaApi.post("/clientes", {
      nome: "Cliente Fiscal", tipo_pessoa: "PJ", documento: "11444777000161",
    });
    const venda = await empresaApi.post("/vendas", {
      cliente_id: cliente.id, data: DIA_FISCAL, itens: [{ item_id: produto.id, quantidade: "2", valor_unit: "20" }],
    });
    const origem = await empresaApi.post("/fiscal/nfe/de-venda", { pedido_id: venda.id });
    const rotaOrigem = `/fiscal/nfe/${origem.id}`;
    await empresaApi.put(rotaOrigem, {
      natureza_id: origem.natureza_id,
      itens: [{ item_id: produto.id, quantidade: "2", valor_unit: "20" }],
      destinatario: {
        pessoa_id: cliente.id, nome: "Cliente Fiscal", documento: "11444777000161", indicador_ie: 9,
        cep: "01001000", logradouro: "Rua Fiscal", numero: "1", bairro: "Centro", cidade: "São Paulo", uf: "SP", codigo_municipio: "3550308",
      },
    });
    const autorizada = await empresaApi.post(rotaOrigem + "/emitir");
    expect(autorizada.status).toBe("autorizada");
    await page.goto(`/vendas/devolucoes/nova?venda=${venda.numero_venda}`);
    await page.getByLabel("Quantidade a devolver de Arroz devolvido").fill("1");
    await page.getByTestId("destino-vale").click();
    await page.getByTestId("confirmar-devolucao").click();
    const feita = page.getByTestId("devolucao-feita");
    const gerar = feita.getByRole("button", { name: "Gerar NF-e de devolução" });
    const viewport = page.viewportSize()!;
    await emTodasAsLarguras(page, async () => {
      await verificaNaTela(gerar);
    }, { larguras: isMobile || info.project.use.hasTouch ? [viewport.width] : [1920, 1366], altura: viewport.height });
    await gerar.click();
    const abrir = feita.getByRole("link", { name: "Ver NF-e de devolução" });
    await expect(abrir).toBeVisible();
    const href = (await abrir.getAttribute("href"))!;
    await abrir.click();
    await expect(page).toHaveURL(new RegExp(href + "$"));
    const nota = await empresaApi.get(href);
    expect(nota).toMatchObject({ status: "rascunho", finalidade: 4, tipo_operacao: 0, nfe_referenciadas: [autorizada.chave] });

    await page.goto("/vendas/devolucoes");
    // no computador e no tablet, o número na tabela; no celular, o cartão inteiro abre a devolução
    await page.getByRole("button", { name: "Ver devolução nº 1" })
      .or(page.getByTestId("linha-devolucao").filter({ hasText: /Nº 1 ·/ }).getByRole("button"))
      .click();
    const linkDaNota = page.getByRole("dialog").getByRole("link", { name: "Ver NF-e de devolução" });
    await expect(linkDaNota).toHaveAttribute("href", href);

    await page.goto(`/vendas/${venda.id}`);
    await abrirSecao(page, info, "Devoluções");
    await page.getByRole("link", { name: "Devolução nº 1" }).click();
    await expect(linkDaNota).toHaveAttribute("href", href);
  } finally {
    await page.close();
  }
});

test("venda: corrige a UF do destinatário da devolução de NFC-e sem cliente", async ({ browser }, info) => {
  const page = await browser.newPage();
  try {
    const empresaApi = await prepararFiscal(page, info, 1, { csc: "12345678901234567890123456789012" });
    const [lojas, unidades, formas] = await Promise.all([empresaApi.get("/lojas"), empresaApi.get("/unidades"), empresaApi.get("/formas-pagamento")]);
    const produto = await empresaApi.post("/produtos", {
      nome: "Feijão devolvido", ncm: "10063021", unidade_id: unidades[0].id, custo: "5",
      lojas: [{ loja_id: lojas[0].id, atual: "5" }],
    });
    const consumidor = await empresaApi.post("/clientes", { tipo_pessoa: "PF", nome: "Consumidor final" });
    const venda = await empresaApi.post("/vendas", {
      cliente_id: consumidor.id, data: DIA_FISCAL, condicao: "avista", itens: [{ item_id: produto.id, quantidade: "2", valor_unit: "10" }],
      parcelas: [{ vencimento: DIA_FISCAL, valor: "20.00", forma_id: formas.find((f: { tipo: string }) => f.tipo === "dinheiro").id }],
    });
    const cupom = await empresaApi.post("/fiscal/nfce/de-venda", { pedido_id: venda.id });
    const emitida = await empresaApi.post(`/fiscal/nfce/${cupom.id}/emitir`);
    expect(emitida.status).toBe("autorizada");
    const devolucao = await empresaApi.post("/devolucoes", { pedido_id: venda.id, tipo: "devolucao", destino: "vale", itens: [{ ordem: 1, quantidade: "1" }] });
    const rascunho = await empresaApi.post("/fiscal/nfe/de-devolucao", { id: devolucao.id, tipo: "venda" });
    expect(rascunho.destinatario ?? null).toBeNull();
    const rota = `/fiscal/nfe/${rascunho.id}`;
    // Primeiro salvamento com a UF errada: a devolução fica interestadual.
    const errada = await empresaApi.put(rota, {
      natureza_id: rascunho.natureza_id,
      itens: [{ item_id: produto.id, quantidade: "1", valor_unit: rascunho.itens[0].valor_unit }],
      destinatario: {
        documento: "52998224725", nome: "Consumidor Identificado", indicador_ie: 9,
        cep: "20040002", logradouro: "Rua do Ouvidor", numero: "1", bairro: "Centro", cidade: "Rio de Janeiro", uf: "RJ", codigo_municipio: "3304557",
      },
    });
    expect(errada).toMatchObject({ destino: 2, itens: [{ cfop: "2202" }] });

    await page.goto(`${rota}/editar`);
    await expect(page.getByRole("heading", { name: "Editar NF-e" })).toBeVisible();
    await parteDaNota(page, "Destinatário");
    const estado = page.getByLabel("Estado", { exact: true });
    await expect(estado).toHaveValue("RJ");
    await estado.selectOption("SP");
    await page.getByLabel("Cidade", { exact: true }).fill("São Paulo");
    await page.getByLabel("Código IBGE do município").fill("3550308");
    await page.getByLabel("CEP", { exact: true }).fill("01001000");
    const salvar = page.getByTestId("salvar-nota");
    await verificaNaTela(salvar);
    await salvar.click();
    await expect(page).toHaveURL(new RegExp(rota + "$"));
    const corrigida = await empresaApi.get(rota);
    expect(corrigida).toMatchObject({ destino: 1, destinatario: { uf: "SP" }, nfe_referenciadas: [emitida.chave], itens: [{ cfop: "1202", quantidade: "1" }] });
  } finally {
    await page.close();
  }
});
