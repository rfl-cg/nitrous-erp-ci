import { expect, test, type Page } from "@playwright/test";
import { DIA_FISCAL, MEIO_DIA_FISCAL } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, emTodasAsLarguras, medirLayout } from "./helpers/layout";
import { CNPJ_LOJA, configFiscal, configNfse } from "./helpers/nfse";
import { TEMPO } from "./helpers/tempos";

const PREST = "22333444000181";
const DIA = DIA_FISCAL;
const VENDA = 'A venda desta nota é de 2026 e a competência é de 2027 em diante, então ela sai sem PIS e Cofins. Se o serviço foi prestado em 2026, ajuste a competência.';
const RET = 'PIS e Cofins retidos numa nota de 2026: a retenção vale pela data do pagamento e acabou em 1º/01/2027 (LC 214/2025); só a CSLL continua. Se o pagamento for feito agora, combine o valor antes de pagar ou receber. Os valores da nota não mudaram.';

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

const problemas: string[] = [];

async function fotografar(page: Page, info: import("@playwright/test").TestInfo, nome: string, alvo: string) {
  await emTodasAsLarguras(
    page,
    async ({ width, tema }) => {
      const el = page.getByTestId(alvo).first();
      await el.scrollIntoViewIfNeeded();
      const m = await el.evaluate((raiz) => {
        const out: string[] = [];
        const jan = window.innerWidth;
        for (const n of [raiz, ...raiz.querySelectorAll("*")] as HTMLElement[]) {
          const r = n.getBoundingClientRect();
          if (!r.width) continue;
          if (r.right > jan + 1 || r.left < -1) out.push(`${n.tagName} fora da janela ${Math.round(r.left)}..${Math.round(r.right)} de ${jan}`);
          const cs = getComputedStyle(n);
          if (n.scrollWidth > n.clientWidth + 1 && cs.overflowX !== "visible") out.push(`${n.tagName} corta na largura ${n.scrollWidth}>${n.clientWidth}`);
          if (n.scrollHeight > n.clientHeight + 1 && cs.overflowY === "hidden") out.push(`${n.tagName} corta na altura ${n.scrollHeight}>${n.clientHeight}`);
        }
        const doc = document.documentElement;
        if (doc.scrollWidth > doc.clientWidth + 1) out.push(`rolagem lateral ${doc.scrollWidth}>${doc.clientWidth}`);
        return out;
      });
      for (const p of m) problemas.push(`${nome} ${width} ${tema}: ${p}`);
      for (const p of await medirLayout(page, { minimo: 0 })) problemas.push(`${nome} ${width} ${tema} (layout): ${p}`);
      await info.attach(`${nome}-${width}-${tema}`, { body: await page.screenshot(), contentType: "image/png" });
      await info.attach(`${nome}-${width}-${tema}-el`, { body: await el.screenshot(), contentType: "image/png" });
    },
    { larguras: [1366, 820, 390] },
  );
}

test("sonda: avisos da virada", async ({ page }, info) => {
  test.setTimeout(TEMPO.outro(600_000));
  const api = await empresaPorApi(page.request, { prefixo: "v57-sonda", empresa: "Mercado NFSe Recebida", nome: "Admin Virada" }, info);
  await api.put("/fiscal/config", configFiscal("Mercado NFSe Recebida Ltda", "Mercado NFSe Recebida", undefined, { crt: 3 }));
  await api.put("/fiscal/nfse/config", configNfse());
  const nota = await api.post("/fiscal/nfse", { descricao: "Instalação de equipamento", codigo_tributacao: "010101", valor_servicos: "1000.00", aliquota_iss: "2.00", competencia: "2026-12-01", tomador: { documento: "11444777000161", nome: "Comercial Serra Ltda" } });
  await entrar(page, api.email, { aguardarSaida: true });
  const login = await page.request.post("/v1/auth/login", { data: { email: api.email, senha: SENHA } });
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const imp = await page.request.post("/v1/fiscal/nfse/importar-xml", { headers, multipart: { arquivos: { name: "recebida.xml", mimeType: "text/xml", buffer: Buffer.from(xmlRecebida(9301)) } } });
  expect(imp.ok(), await imp.text()).toBeTruthy();

  // o relógio do servidor é o real (2026): os avisos entram pela resposta, com o texto exato do servidor
  await page.route(new RegExp(`/v1/fiscal/notas-compras/[^/]+/nfse$`), async (rota) => {
    if (rota.request().method() !== "GET") return rota.fallback();
    const r = await rota.fetch();
    const n = await r.json();
    n.avisos = [...(n.avisos ?? []), RET];
    await rota.fulfill({ response: r, json: n });
  });
  await page.route(new RegExp(`/v1/fiscal/nfse/${nota.id}$`), async (rota) => {
    if (rota.request().method() !== "GET") return rota.fallback();
    const r = await rota.fetch();
    const n = await r.json();
    n.competencia = "2027-01-04";
    n.emissao = "2027-01-04T09:00:00-03:00";
    n.informativos = [...(n.informativos ?? []), VENDA, RET];
    await rota.fulfill({ response: r, json: n });
  });

  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  await page.goto("/fiscal/notas-compras");
  const linha = page.getByTestId("linha-nota-compra").filter({ hasText: "9301" });
  await linha.getByTestId("ver-nfse-recebida").click();
  await expect(page.getByTestId("nfse-recebida")).toContainText("Beta Consultoria");
  await expect(page.getByTestId("nfse-recebida")).toContainText("a retenção vale pela data do pagamento");
  await page.clock.setFixedTime(new Date("2027-01-04T09:30:00-03:00"));
  await fotografar(page, info, "recebida", "nfse-recebida");

  await page.goto(`/fiscal/nfse/${nota.id}`);
  await expect(page.getByTestId("informativos-nfse")).toContainText("a retenção vale pela data do pagamento");
  await fotografar(page, info, "ver", "informativos-nfse");

  await page.goto(`/fiscal/nfse/${nota.id}/editar`);
  await expect(page.getByTestId("informativos-nfse")).toContainText("A venda desta nota é de 2026");
  await info.attach("form-texto", { body: await page.getByTestId("informativos-nfse").innerText(), contentType: "text/plain" });
  await fotografar(page, info, "form", "informativos-nfse");

  await info.attach("problemas", { body: problemas.join("\n") || "nenhum", contentType: "text/plain" });
  console.log("PROBLEMAS\n" + (problemas.join("\n") || "nenhum"));
  expect(false, "falha de propósito para o relatório subir").toBeTruthy();
});
