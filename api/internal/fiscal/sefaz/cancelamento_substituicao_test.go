package sefaz

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beevik/etree"

	"nitrous/api/internal/fiscal"
)

func TestCancelamentoPorSubstituicaoXML(t *testing.T) {
	n := notaTeste()
	n.Modelo = 65
	chave, _, err := GerarChave(n)
	if err != nil {
		t.Fatal(err)
	}
	n.Numero++
	n.TipoEmissao = 9
	n.Emissao = n.Emissao.Add(time.Minute)
	n.DataContingencia = n.Emissao
	n.JustificativaContingencia = "Falha de comunicação com a SEFAZ"
	substituta, _, err := GerarChave(n)
	if err != nil {
		t.Fatal(err)
	}
	var captura atomic.Value
	c, chamadas := clienteOficialCapturando(t, 65, ConfigNFCe{}, &captura)
	ev := fiscal.Evento{Chave: chave, ChaveSubstituta: substituta, CNPJ: n.Emitente.CNPJ, Protocolo: "135260000000001",
		Sequencia: 1, Data: n.Emissao, Justificativa: "Operação coberta pela NFC-e offline"}
	ctx := context.Background()
	_, err = c.Cancelar(ctx, ev)
	passou(t, chamadas, 0, err, func() string { return "" })
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(captura.Load().([]byte)); err != nil {
		t.Fatal(err)
	}
	inf := find(doc.Root(), "infEvento")
	if inf == nil || inf.SelectAttrValue("Id", "") != "ID110112"+chave+"01" || texto(inf, "chNFe") != chave || texto(inf, "tpEvento") != "110112" || find(doc.Root(), "Signature") == nil {
		t.Fatal("evento 110112 sem identificação ou assinatura")
	}
	det := etree.NewDocument()
	det.SetRoot(inf.SelectElement("detEvento").Copy())
	det.Root().CreateAttr("xmlns", namespace)
	detalhe, err := det.WriteToBytes()
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(`<detEvento versao="1.00" xmlns="http://www.portalfiscal.inf.br/nfe"><descEvento>Cancelamento por substituicao</descEvento><cOrgaoAutor>35</cOrgaoAutor><tpAutor>1</tpAutor><verAplic>Nitrous-1.0</verAplic><nProt>135260000000001</nProt><xJust>Operação coberta pela NFC-e offline</xJust><chNFeRef>%s</chNFeRef></detEvento>`, substituta)
	if string(detalhe) != want {
		t.Fatalf("detEvento = %s\nesperado = %s", detalhe, want)
	}

	envelope := etree.NewDocument()
	envelope.SetRoot(find(doc.Root(), "envEvento").Copy())
	b, err := envelope.WriteToString()
	if err != nil {
		t.Fatal(err)
	}
	semRef := strings.Replace(b, "<chNFeRef>"+substituta+"</chNFeRef>", "", 1)
	if err := c.validarPayload(ctx, "Evento", []byte(semRef)); err == nil || !strings.Contains(err.Error(), "e110112") {
		t.Fatalf("esperava o XSD oficial reprovar o evento sem chNFeRef: %v", err)
	}
}
