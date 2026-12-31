import { expect, test } from "@playwright/test";
import { DIA_FISCAL, diaDe, MEIO_DIA_FISCAL } from "./datas";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { CNPJ_LOJA, configFiscal } from "./helpers/nfse";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { escolherDaLista } from "./helpers/listas";
import { notaNoCelular } from "./helpers/nota-celular";

// NFS-e recebida (serviço contratado) em Notas de compras: quadro de retenções e lançamento da conta a pagar pelo valor líquido.
// Roda no desktop e nos 5 perfis de toque, sem rolagem lateral e com alvos de 44 px.

const PREST = "22333444000181";

const DIA = DIA_FISCAL;

/** NFS-e de produção com ISS, IRRF, CSLL, INSS, PIS e COFINS retidos: serviço 1000,00, vLiq 845,00 e conta a pagar 808,50 (PIS/COFINS saem à parte). */
function xmlRecebida(nNFSe: number) {
  const chave = `355030${PREST}${String(nNFSe).padStart(30, "0")}`;
  return `<?xml version="1.0" encoding="UTF-8"?>
<NFSe xmlns="http://www.sped.fazenda.gov.br/nfse" versao="1.01"><infNFSe Id="NFS${chave}">
<xLocEmi>Sao Paulo</xLocEmi><nNFSe>${nNFSe}</nNFSe><cLocIncid>3550308</cLocIncid><xLocIncid>Sao Paulo</xLocIncid><ambGer>1</ambGer><cStat>100</cStat><dhProc>${DIA}T00:05:30-03:00</dhProc>
<emit><CNPJ>${PREST}</CNPJ><IM>123456</IM><xNome>Beta Consultoria Ltda</xNome><enderNac><xLgr>Rua das Flores</xLgr><nro>100</nro><xBairro>Centro</xBairro><cMun>3550308</cMun><UF>SP</UF><CEP>01001000</CEP></enderNac></emit>
<valores><vBC>1000.00</vBC><pAliqAplic>2.00</pAliqAplic><vISSQN>20.00</vISSQN><vTotalRet>155.00</vTotalRet><vLiq>845.00</vLiq></valores>
<DPS versao="1.01"><infDPS Id="DPS${nNFSe}"><tpAmb>1</tpAmb><dhEmi>${DIA}T00:05:00-03:00</dhEmi><serie>1</serie><nDPS>${nNFSe}</nDPS><dCompet>${DIA}</dCompet><tpEmit>1</tpEmit><cLocEmi>3550308</cLocEmi>
<prest><CNPJ>${PREST}</CNPJ></prest>
<toma><CNPJ>${CNPJ_LOJA}</CNPJ><xNome>Mercado NFSe Recebida Ltda</xNome><end><endNac><cMun>3550308</cMun><CEP>01001000</CEP></endNac><xLgr>Avenida Central</xLgr><nro>50</nro><xBairro>Centro</xBairro></end></toma>
<serv><locPrest><cLocPrestacao>3550308</cLocPrestacao></locPrest><cServ><cTribNac>010101</cTribNac><xDescServ>Manutencao de sistemas sob demanda.</xDescServ></cServ></serv>
<valores><vServPrest><vServ>1000.00</vServ></vServPrest><trib><tribMun><tribISSQN>1</tribISSQN><tpRetISSQN>2</tpRetISSQN></tribMun><tribFed><piscofins><vPis>6.50</vPis><vCofins>30.00</vCofins><tpRetPisCofins>1</tpRetPisCofins></piscofins><vRetCP>110.00</vRetCP><vRetIRRF>15.00</vRetIRRF><vRetCSLL>10.00</vRetCSLL></tribFed></trib></valores>
</infDPS></DPS></infNFSe></NFSe>`;
}

test("NFS-e recebida: retenções e conta a pagar pelo valor líquido", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const touch = perfil(info).toque;
  const minimo = 44;
  const email = emailUnico("nfse.recebida", info);
  await cadastrarEmpresa(page, "Mercado NFSe Recebida", email, { nome: "Admin Recebida" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  expect(login.ok()).toBeTruthy();
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const cfg = await page.request.put("/v1/fiscal/config", { headers, data: configFiscal("Mercado NFSe Recebida Ltda", "Mercado NFSe Recebida") });
  expect(cfg.ok(), await cfg.text()).toBeTruthy();
  const imp = await page.request.post("/v1/fiscal/nfse/importar-xml", { headers, multipart: { arquivos: { name: "recebida.xml", mimeType: "text/xml", buffer: Buffer.from(xmlRecebida(9101)) } } });
  expect(imp.ok(), await imp.text()).toBeTruthy();

  await page.clock.setFixedTime(MEIO_DIA_FISCAL); // a lista abre no mês da NFS-e (DIA_FISCAL)
  await page.goto("/fiscal/notas-compras");
  const linha = page.getByTestId("linha-nota-compra").filter({ hasText: "9101" });
  await expect(linha).toContainText("NFS-e");
  // no celular as ações da nota ficam na folha que a linha abre
  const acoes = notaNoCelular(page) ? page.getByRole("dialog") : linha;
  const abrirAcoes = async () => {
    if (notaNoCelular(page)) await linha.click();
  };
  await abrirAcoes();
  await expect(acoes.getByTestId("ver-nfse-recebida")).toBeVisible();
  await expect(acoes.getByTestId("conta-pagar-nota")).toHaveCount(0);
  await acoes.getByTestId("ver-nfse-recebida").click();
  const quadro = page.getByTestId("nfse-recebida");
  await expect(quadro).toContainText("Beta Consultoria Ltda");
  await expect(quadro).toContainText("será cadastrado ao lançar a conta");
  for (const t of ["ISS", "IRRF", "CSLL", "INSS", "PIS", "COFINS"]) await expect(page.getByTestId(`retencao-${t}`)).toContainText("Sim");
  await expect(page.getByTestId("retencao-INSS")).toContainText("110,00");
  await expect(page.getByTestId("valor-pagar")).toContainText("808,50");
  // o resumo cabe na janela, também a 360 px (L5)
  const caixa = await page.getByTestId("valor-pagar").boundingBox();
  const janela = page.viewportSize()!;
  expect(caixa!.x + caixa!.width, "valor a pagar dentro da janela").toBeLessThanOrEqual(janela.width);
  // Nota de 2026 com PIS e Cofins retidos: de 2027 em diante pede a confirmação antes de lançar. Quem decide é o relógio do servidor,
  // que o teste não controla: a data vem da resposta dele.
  const depoisDaVirada = diaDe(new Date(login.headers()["date"])) >= "2027-01-01";
  await expect(page.getByTestId("nfse-confirmacoes")).toHaveCount(depoisDaVirada ? 1 : 0);
  if (depoisDaVirada) {
    await expect(page.getByTestId("nfse-confirmacoes")).toContainText("das contribuições, apenas a CSLL permanece");
    await expect(page.getByTestId("lancar-conta-pagar-nfse")).toBeDisabled();
    await page.getByTestId("nfse-confirmar").check();
  }
  // a coluna «Retida pela empresa» fica à vista: a observação da retenção quebra a linha em vez de empurrar a tabela
  expect(await page.getByRole("table", { name: "Retenções da NFS-e recebida" }).evaluate((t) => t.scrollWidth - t.parentElement!.clientWidth), "tabela sem corte").toBeLessThanOrEqual(1);
  await semRolagemLateral(page);
  if (touch) await verificaLayout(page, { minimo });
  await escolherDaLista(page.getByTestId("nfse-plano"), { index: 1 });
  await page.getByTestId("lancar-conta-pagar-nfse").click();
  await expect(page.getByTestId("conta-pagar-lancada")).toContainText("808,50");
  await expect(page.getByTestId("lancar-conta-pagar-nfse")).toHaveCount(0);
  await page.getByRole("dialog").getByRole("button", { name: "Fechar", exact: true }).last().click(); // o «X» do alto e o «Fechar» do rodapé têm o mesmo nome: vale o do rodapé
  await abrirAcoes();
  await expect(acoes.getByTestId("conta-pagar-nota")).toBeVisible();
  await semRolagemLateral(page);
  if (touch) await verificaLayout(page, { minimo });

  // a conta existe no Financeiro, com o fornecedor cadastrado a partir do prestador
  await acoes.getByTestId("conta-pagar-nota").click();
  await expect(page).toHaveURL(/contas-a-pagar\/[0-9a-f-]+/);
  await expect(page.getByText("Beta Consultoria").first()).toBeVisible();
});
