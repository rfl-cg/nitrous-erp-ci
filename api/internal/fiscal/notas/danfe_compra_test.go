package notas

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
)

func TestDanfeDoXMLDoFornecedor(t *testing.T) {
	base := "3526110422198700012555001000000071" + "112345678"
	dv, err := sefaz.DigitoVerificador(base)
	if err != nil {
		t.Fatal(err)
	}
	chave := fmt.Sprintf("%s%d", base, dv)
	xml := fmt.Sprintf(`<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe" versao="4.00"><NFe><infNFe Id="NFe%s" versao="4.00">
<ide><natOp>Venda</natOp><mod>55</mod><serie>1</serie><nNF>71</nNF><dhEmi>2026-11-01T10:00:00-03:00</dhEmi><dhSaiEnt>2026-11-02T08:00:00-03:00</dhSaiEnt><tpNF>1</tpNF><tpAmb>1</tpAmb></ide>
<emit><CNPJ>04221987000125</CNPJ><xNome>ATACADO BRASIL LTDA</xNome><IE>123</IE><enderEmit><xLgr>Rua B</xLgr><nro>1</nro><xMun>Salvador</xMun><UF>BA</UF></enderEmit></emit>
<det nItem="1"><prod><cProd>A1</cProd><xProd>Cola</xProd><NCM>22021000</NCM><CFOP>5102</CFOP><uCom>cx</uCom><qCom>2.0000</qCom><vUnCom>10.0000000000</vUnCom><vProd>20.00</vProd></prod><imposto></imposto></det>
<total><ICMSTot><vProd>20.00</vProd><vNF>20.00</vNF></ICMSTot></total><infAdic><infCpl>Texto do fornecedor</infCpl></infAdic></infNFe></NFe>
<protNFe><infProt><tpAmb>1</tpAmb><chNFe>%s</chNFe><dhRecbto>2026-11-01T10:00:05-03:00</dhRecbto><nProt>135</nProt><cStat>100</cStat></infProt></protNFe></nfeProc>`, chave, chave)
	d, err := (&Service{}).danfeDoXML(context.Background(), uuid.Nil, []byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	if d.Emitente.Nome != "ATACADO BRASIL LTDA" || d.Emitente.Fantasia != d.Emitente.Nome || d.Emitente.Municipio != "Salvador" || d.Numero != 71 || d.Aviso != "" {
		t.Fatalf("cabeçalho: %+v aviso %q", d.Emitente, d.Aviso)
	}
	if d.DataSaida == nil || d.AutorizadaEm == nil || d.InfoComplementar != "Texto do fornecedor" || d.Totais.Total != "20.00" {
		t.Fatalf("dados: %+v", d)
	}
	if len(d.Itens) != 1 || d.Itens[0].Quantidade != "2" || d.Itens[0].ValorUnit != "10" || d.Itens[0].Unidade != "CX" {
		t.Fatalf("itens: %+v", d.Itens)
	}
	if _, err := arquivoDanfe(d); err != nil {
		t.Fatal(err)
	}
}

func TestDanfeDoResumoDaSefaz(t *testing.T) {
	_, err := (&Service{}).danfeDoXML(context.Background(), uuid.Nil, []byte(`<resNFe xmlns="http://www.portalfiscal.inf.br/nfe"><chNFe>1</chNFe></resNFe>`))
	e, ok := apperr.As(err)
	if !ok || !strings.Contains(e.Error(), "resumo") {
		t.Fatalf("resumo: %v", err)
	}
}

func TestAjusteTotalNaoValeNaDevolucao(t *testing.T) {
	id := uuid.New()
	in := NotaInput{AjusteTotal: &NotaAjusteTotal{Frete: "1"}, Itens: []NotaItemInput{{}}}
	err := preservarDevolucao(&in, NotaFiscal{NaturezaID: &id, Destinatario: &NotaDestinatario{}, Itens: []NotaItem{{}}}, false)
	if err == nil {
		t.Fatal("o ajuste não pode mudar os valores da devolução")
	}
}
