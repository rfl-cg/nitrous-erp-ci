import { expect, test } from "@playwright/test";
import { cadastrarEmpresa } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// DUP-84: a prévia da compra lida do XML viaja para o formulário pelo armazenamento da sessão. Com ele bloqueado
// (aba privada, política da empresa), importar o XML avisa «Não foi possível abrir a prévia neste navegador» e fica na
// lista, em vez do aviso enganoso «Não foi possível ler o arquivo». Vale no computador e nos perfis de toque (o input do arquivo é o mesmo).
// nfe:ok XML mínimo de compra (fornecedor, um item, sem protocolo nem destinatário) com a chave literal da nota real de teste; a leitura é /v1/compras/xml, não a importação fiscal do helper
const NFE = `<?xml version="1.0" encoding="UTF-8"?>
<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe29261104221987000125550010000418411000418416" versao="4.00">
<ide><nNF>41841</nNF><dhEmi>2026-11-05T10:00:00-03:00</dhEmi></ide>
<emit><CNPJ>04221987000125</CNPJ><xNome>DISTRIBUIDORA SUL LTDA</xNome><xFant>SUL</xFant><IE>203887769</IE></emit>
<det nItem="1"><prod><cProd>LIMP-1</cProd><cEAN>SEM GTIN</cEAN><xProd>DETERGENTE 500ML</xProd><NCM>34022000</NCM><uCom>UN</uCom><qCom>10</qCom><vUnCom>3.00</vUnCom><vProd>30.00</vProd></prod><imposto></imposto></det>
<total><ICMSTot><vFrete>0.00</vFrete><vDesc>0.00</vDesc><vNF>30.00</vNF></ICMSTot></total>
</infNFe></NFe></nfeProc>`;

test("importar XML de compra com o armazenamento da sessão bloqueado avisa e não quebra", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxo);
  await cadastrarEmpresa(page, "Compra XML Bloq", `dup84.${info.project.name}.${Date.now().toString(36)}@nitrous.test`);
  // Daqui em diante gravar no sessionStorage lança (o localStorage segue normal).
  await page.addInitScript(() => {
    const gravar = Storage.prototype.setItem;
    Storage.prototype.setItem = function (this: Storage, k: string, v: string) {
      if (this === window.sessionStorage) throw new DOMException("bloqueado", "SecurityError");
      return gravar.call(this, k, v);
    };
  });
  await page.goto("/estoque/compras-produtos");
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  await page.getByTestId("arquivo-xml").setInputFiles({ name: "nota.xml", mimeType: "text/xml", buffer: Buffer.from(NFE) });
  await expect(page.getByText("Não foi possível abrir a prévia neste navegador.")).toBeVisible();
  await expect(page).not.toHaveURL(/compras-produtos\/nova/);
  await expect(page.getByText("Esta tela encontrou um erro")).toHaveCount(0);
});
