import { empresaPorApi } from "./helpers/api-empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { hoje, somarDias } from "./datas";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CON-01: conciliação de cartões (Stone). Importar o arquivo de conciliação (captura), conectar a Stone na Central (o servidor é o falso
// montado em /v1/teste/stone), buscar o arquivo do dia do pagamento pela API, ver a taxa divergente e conciliar o repasse com a linha do
// extrato do banco (as contas a receber são baixadas com a taxa como despesa). Nenhuma chamada real. Roda no computador e nos perfis
// de toque (o nome mobile-*.spec.ts liga os cinco).

const CHAVE = "e2e-stone-key";

const compacto = (iso: string) => iso.replaceAll("-", "");

function captura(nsu: string, capturado: string, previsto: string) {
  return `<?xml version="1.0" encoding="UTF-8"?>
<Conciliation><Header><GenerationDateTime>${compacto(capturado)}050000</GenerationDateTime><Document>11222333000181</Document><PaymentProfileId>pp-e2e</PaymentProfileId><LayoutVersion>2.5</LayoutVersion><FileId>1</FileId><ReferenceDate>${compacto(capturado)}</ReferenceDate></Header>
<FinancialTransactions><Transaction><Events><Captures>1</Captures></Events><AcquirerTransactionKey>${nsu}</AcquirerTransactionKey><CaptureLocalDateTime>${compacto(capturado)}101500</CaptureLocalDateTime><AccountType>2</AccountType><NumberOfInstallments>1</NumberOfInstallments><CapturedAmount>100.000000</CapturedAmount><IssuerAuthorizationCode>E2E123</IssuerAuthorizationCode><BrandId>1</BrandId><PaymentMethod>Card</PaymentMethod>
<Installments><Installment><InstallmentNumber>1</InstallmentNumber><GrossAmount>100.000000</GrossAmount><NetAmount>96.750000</NetAmount><PrevisionPaymentDate>${compacto(previsto)}</PrevisionPaymentDate><MdrAmount>3.250000</MdrAmount></Installment></Installments></Transaction></FinancialTransactions><Payments/></Conciliation>`;
}

function liquidacao(nsu: string, pago: string) {
  return `<?xml version="1.0" encoding="UTF-8"?>
<Conciliation><Header><GenerationDateTime>${compacto(pago)}050000</GenerationDateTime><Document>11222333000181</Document><PaymentProfileId>pp-e2e</PaymentProfileId><LayoutVersion>2.5</LayoutVersion><FileId>2</FileId><ReferenceDate>${compacto(pago)}</ReferenceDate></Header>
<FinancialTransactionsAccounts><Transaction><Events><Payments>1</Payments></Events><AcquirerTransactionKey>${nsu}</AcquirerTransactionKey><PaymentMethod>Card</PaymentMethod>
<Installments><Installment><InstallmentNumber>1</InstallmentNumber><GrossAmount>100.000000</GrossAmount><NetAmount>96.750000</NetAmount><PaymentDate>${compacto(pago)}</PaymentDate><MdrAmount>3.250000</MdrAmount><PaymentKey>pk-e2e</PaymentKey></Installment></Installments></Transaction></FinancialTransactionsAccounts>
<Payments><Payment><Id>770001</Id><WalletTypeId>3</WalletTypeId><TotalAmount>96.750000</TotalAmount></Payment></Payments></Conciliation>`;
}

function ofx(data: string, valor: string) {
  return [
    "OFXHEADER:100\nDATA:OFXSGML\nVERSION:102\nSECURITY:NONE\nENCODING:USASCII\nCHARSET:1252\nCOMPRESSION:NONE\nOLDFILEUID:NONE\nNEWFILEUID:NONE\n",
    "<OFX>",
    `<SIGNONMSGSRSV1><SONRS><STATUS><CODE>0<SEVERITY>INFO</STATUS><DTSERVER>${compacto(data)}120000[-3:BRT]<LANGUAGE>POR<FI><ORG>Banco Teste<FID>999</FI></SONRS></SIGNONMSGSRSV1>`,
    "<BANKMSGSRSV1><STMTTRNRS><TRNUID>1<STATUS><CODE>0<SEVERITY>INFO</STATUS><STMTRS><CURDEF>BRL",
    "<BANKACCTFROM><BANKID>0999<BRANCHID>1234<ACCTID>00056789-0<ACCTTYPE>CHECKING</BANKACCTFROM>",
    `<BANKTRANLIST><DTSTART>${compacto(somarDias(hoje(), -10))}<DTEND>${compacto(data)}`,
    `<STMTTRN><TRNTYPE>CREDIT<DTPOSTED>${compacto(data)}000000[-3:BRT]<TRNAMT>${valor}<FITID>E2ESTONE1<MEMO>CRED STONE REPASSE</STMTTRN>`,
    `</BANKTRANLIST><LEDGERBAL><BALAMT>1000.00<DTASOF>${compacto(data)}</LEDGERBAL></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>`,
  ].join("\n");
}

test("Cartões Stone: importar o arquivo, buscar o repasse pela API, conferir a taxa e conciliar com o extrato", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = !!info.project.use.hasTouch;
  const api = await empresaPorApi(request, { prefixo: "cartoes", empresa: "Cartões Stone E2E", nome: "Operador Cartões", cnpj: "11222333000181", base: base }, info);

  const nsu = "E2ENSU" + Date.now().toString(36).toUpperCase();
  // StoneCode próprio da rodada: a Stone falsa guarda os arquivos por código e dia para a API inteira. Com um código fixo, o
  // arquivo que outro perfil cadastrou num dia anterior (a rodada atravessou a meia-noite) virava um repasse a mais, sem conta.
  const codigo = String(Date.now()); // data-real: só gera um código único da rodada; nada confere data
  const pago = somarDias(hoje(), -1);
  const capturado = somarDias(hoje(), -4);
  // preparo por API: a conta a receber de cartão (R$ 100,00, no dia da previsão) e o extrato do banco com o depósito líquido
  const contaId = await contaBancaria(api);
  const conta = await api.post("/financeiro/contas-a-receber", { descricao: "Venda no cartão 1001", competencia: capturado, vencimento: pago, valor: "100,00",
    plano_conta_id: await planoDeContas(api, "receita"), forma_pagamento_id: await formaDePagamento(api, "cartao_credito"), conta_bancaria_id: contaId });
  const extrato = await request.post(base + "/v1/financeiro/extratos", { headers: api.cabecalho, multipart: { conta_id: contaId, arquivo: { name: "extrato.ofx", mimeType: "application/x-ofx", buffer: Buffer.from(ofx(pago, "96.75")) } } });
  expect(extrato.ok(), await extrato.text()).toBeTruthy();
  const despesa = await planoDeContas(api, "despesa");

  await entrar(page, api.email, { exato: true, titulo: "Operador" });

  // 1) a tela, vazia, com o caminho para a configuração
  await page.goto("/financeiro/conciliacao/cartoes");
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Conciliação de cartões");
  await expect(page.getByTestId("cartoes-sem-conta")).toBeVisible();
  if (toque) await semRolagemLateral(page);

  // 2) configurar: conta do banco, conta do plano da taxa e a taxa esperada no crédito (2%: a Stone cobrou 3,25%)
  await page.getByTestId("cartoes-config").click();
  // roteiro:cartoes:ok importa XML, outro formato (configuração própria, com plano e MDR)
  await page.getByTestId("cartoes-cfg-codigo").fill(codigo);
  await page.getByTestId("cartoes-cfg-conta").selectOption({ index: 1 });
  await page.getByTestId("cartoes-cfg-plano").selectOption(despesa);
  await page.getByTestId("cartoes-cfg-mdr-credito").fill("2,00");
  await page.getByTestId("cartoes-config-salvar").click();
  await expect(page.getByText("Configuração salva.")).toBeVisible();

  // 3) importar o arquivo de captura: a parcela entra, casada com a conta a receber (valor e data), com a taxa divergente
  await page.getByTestId("cartoes-importar").click();
  // roteiro:cartoes:ok importa XML, outro formato
  await page.getByTestId("cartoes-arquivo").setInputFiles({ name: `stone-${compacto(capturado)}.xml`, mimeType: "application/xml", buffer: Buffer.from(captura(nsu, capturado, pago)) });
  await page.getByTestId("cartoes-enviar").click();
  await expect(page.getByTestId("cartoes-resultado")).toContainText("1 venda lida");
  await page.getByRole("dialog").getByRole("button", { name: "Fechar", exact: true }).last().click(); // o X do cabeçalho também se chama «Fechar»
  const linha = page.getByTestId("cartoes-linha-parcela").filter({ hasText: nsu });
  await expect(linha).toContainText("Visa");
  await expect(linha).toContainText("Conta");
  await expect(linha.getByTestId("cartoes-divergente")).toBeVisible();
  if (toque) await semRolagemLateral(page);
  // o mesmo arquivo de novo não repete nada
  await page.getByTestId("cartoes-importar").click();
  // roteiro:cartoes:ok importa XML, outro formato
  await page.getByTestId("cartoes-arquivo").setInputFiles({ name: "de-novo.xml", mimeType: "application/xml", buffer: Buffer.from(captura(nsu, capturado, pago)) });
  await page.getByTestId("cartoes-enviar").click();
  await expect(page.getByText("já foi importado antes").first()).toBeVisible();
  await page.getByRole("dialog").getByRole("button", { name: "Fechar", exact: true }).last().click(); // o X do cabeçalho também se chama «Fechar»
  expect(((await api.get("/financeiro/cartoes/parcelas?per_page=50")) as { total: number }).total).toBe(1);

  // 4) conectar a Stone na Central (chave e StoneCode) e buscar o arquivo do dia do pagamento pela API
  // a Stone falsa só conhece o StoneCode que já tem arquivo: semeia antes de conectar (o teste da conexão baixa um dia)
  const semear = async (data: string, xml: string) => {
    const x = await request.post(base + `/v1/teste/stone/_arquivo/${codigo}/${compacto(data)}`, { data: xml, headers: { "content-type": "application/xml" } });
    expect(x.ok(), await x.text()).toBeTruthy();
  };
  await semear(pago, liquidacao(nsu, pago));
  const con = await request.post(base + "/v1/integracoes/provedores/stone/conexoes", { headers: api.cabecalho, data: { campos: { chave_api: CHAVE, codigo_afiliacao: codigo } } });
  expect(con.ok(), await con.text()).toBeTruthy();
  await page.reload();
  await page.getByTestId("cartoes-sincronizar").click();
  await expect(page.getByText(/7 dias conferidos/)).toBeVisible();

  // 5) o repasse: pronto para conciliar, com a linha do extrato
  await page.getByRole("tab", { name: /Repasses/ }).click();
  const repasse = page.getByTestId("cartoes-linha-repasse").first();
  await expect(repasse).toContainText("Visa Crédito");
  await expect(repasse).toContainText("Pronto para conciliar");
  if (toque) await semRolagemLateral(page);
  await repasse.getByTestId("cartoes-conciliar").click();
  await page.getByTestId("cartoes-escolher-linha").first().click();
  await expect(page.getByText("Repasse conciliado")).toBeVisible();
  await expect(page.getByTestId("cartoes-linha-repasse").first()).toContainText("Conciliado");

  // 6) a conta a receber foi baixada pelo bruto, com a taxa como tarifa na conta do plano escolhida
  const lanc = (await api.get("/financeiro/contas-a-receber/" + conta.id)) as { baixas: { valor: string; tarifa: string; estornada_em: string | null }[] };
  const ativas = lanc.baixas.filter((b) => !b.estornada_em);
  expect(ativas).toHaveLength(1);
  expect(Number(ativas[0].valor)).toBe(100);
  expect(Number(ativas[0].tarifa)).toBeCloseTo(3.25, 2);
  // 7) a Conciliação bancária mostra a linha conciliada pelo repasse
  const extratos = (await api.get("/financeiro/extratos")) as { items: { id: string; conciliadas: number }[] };
  expect(extratos.items[0].conciliadas).toBe(1);
  if (toque) await semRolagemLateral(page);
});
