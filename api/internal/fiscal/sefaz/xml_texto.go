package sefaz

import (
	"bytes"
	"encoding/xml"
	"strings"
)

// TextosXML percorre um trecho de XML e entrega, ao fechar cada elemento, o seu nome local e o texto direto dele,
// sem espaços nas pontas. O texto junta todos os pedaços (CharData e CDATA) e ignora comentários, como a C14N da
// assinatura: `<vIPI>10<!--x-->5</vIPI>` e `<vIPI><![CDATA[10]]>5</vIPI>` valem "105", nunca "10" e "5" separados.
// A leitura para no primeiro erro do XML; elementos ainda abertos nesse ponto não são entregues.
func TextosXML(trecho []byte, visitar func(nome, texto string)) {
	d := xml.NewDecoder(bytes.NewReader(trecho))
	var pilha []*strings.Builder
	for {
		tok, err := d.Token()
		if err != nil {
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			pilha = append(pilha, &strings.Builder{})
		case xml.CharData:
			if len(pilha) > 0 {
				pilha[len(pilha)-1].Write(t)
			}
		case xml.EndElement:
			if len(pilha) == 0 {
				return
			}
			texto := pilha[len(pilha)-1].String()
			pilha = pilha[:len(pilha)-1]
			visitar(t.Name.Local, strings.TrimSpace(texto))
		}
	}
}
