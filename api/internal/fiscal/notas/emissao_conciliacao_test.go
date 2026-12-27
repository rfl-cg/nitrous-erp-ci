package notas

import (
	"strconv"
	"testing"
	"time"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
)

const cnpjTesteConciliacao = "22333444000181"

func chaveTeste(t *testing.T, cnf string, numero int) string {
	t.Helper()
	k, _, err := sefaz.GerarChave(fiscal.Nota{UF: "BA", Modelo: 55, Serie: 1, Numero: numero, Ambiente: fiscal.Homologacao, Emissao: time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC), TipoEmissao: 1, CodigoNumerico: cnf, Emitente: fiscal.Emitente{CNPJ: cnpjTesteConciliacao}})
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func procTeste(idNFe, chNFe, cStat string, numero int, cnpj string) string {
	return `<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe` + idNFe + `"><ide><mod>55</mod><serie>1</serie><nNF>` + strconv.Itoa(numero) +
		`</nNF><tpAmb>2</tpAmb></ide><emit><CNPJ>` + cnpj + `</CNPJ></emit><total><ICMSTot><vNF>20.00</vNF></ICMSTot></total></infNFe><Signature><SignedInfo><Reference URI="#NFe` + idNFe + `"/></SignedInfo></Signature></NFe>` +
		`<protNFe><infProt><tpAmb>2</tpAmb><chNFe>` + chNFe + `</chNFe><nProt>135000000000001</nProt><cStat>` + cStat + `</cStat><xMotivo>Autorizado</xMotivo></infProt></protNFe></nfeProc>`
}

// M2: o nfeProc que seria gravado, com o documento de uma chave e o protocolo de outra, é detectado pela conferência do XML final.
func TestChaveDoProtocoloDivergenteNoNfeProcMisto(t *testing.T) {
	y, x := chaveTeste(t, "11111111", 77), chaveTeste(t, "99999999", 77)
	misto := procTeste(y, x, "100", 77, cnpjTesteConciliacao)
	if got := chaveDoProtocoloDivergente(y, fiscal.Retorno{XMLAutorizado: []byte(misto)}); got != x {
		t.Fatalf("XML de uma chave com protocolo de outra deveria acusar %s, veio %q", x, got)
	}
	if got := chaveDoProtocoloDivergente(y, fiscal.Retorno{XMLAutorizado: []byte(procTeste(y, y, "100", 77, cnpjTesteConciliacao))}); got != "" {
		t.Fatalf("o proc coerente não diverge: %q", got)
	}
	// documento e protocolo coerentes entre si, mas de outra chave que a da reserva
	if got := chaveDoProtocoloDivergente(y, fiscal.Retorno{XMLAutorizado: []byte(procTeste(x, x, "100", 77, cnpjTesteConciliacao))}); got != x {
		t.Fatalf("proc de outra chave que a da reserva deveria divergir: %q", got)
	}
}
