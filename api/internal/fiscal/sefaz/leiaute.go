package sefaz

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/beevik/etree"

	txt "nitrous/api/internal/platform/texto"
)

// ValidarAssinado confere o XML assinado da NF-e/NFC-e no esquema oficial, antes de reservar o envio: o que a transmissão
// recusaria volta com a nota ainda editável. Havendo caractere fora do leiaute, o erro diz em que campos.
func (c *Cliente) ValidarAssinado(ctx context.Context, xml []byte) error {
	err := c.validarXSD(ctx, "nfe_v4.00.xsd", xml)
	if err == nil || ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if onde := camposForaDoLeiaute(xml); len(onde) > 0 {
		return fmt.Errorf("há um caractere que a NF-e não aceita (emoji, travessão, aspas curvas, «№» e semelhantes) em: %s", strings.Join(onde, ", "))
	}
	return err
}

// Nomes, para a mensagem, dos campos de texto livre e dos grupos em que aparecem.
var (
	nomesCampoXML = map[string]string{"xProd": "descrição", "cProd": "código", "uCom": "unidade", "uTrib": "unidade", "infAdProd": "informações",
		"xNome": "nome", "xFant": "nome fantasia", "xLgr": "endereço", "nro": "endereço", "xCpl": "endereço", "xBairro": "endereço", "xMun": "endereço",
		"email": "e-mail", "natOp": "natureza da operação", "infCpl": "informações complementares", "infAdFisco": "informações ao fisco"}
	nomesGrupoXML = map[string]string{"emit": " da loja", "dest": " do destinatário", "transporta": " da transportadora", "entrega": " do local de entrega", "retirada": " do local de retirada"}
)

func camposForaDoLeiaute(xml []byte) []string {
	d := etree.NewDocument()
	if d.ReadFromBytes(xml) != nil {
		return nil
	}
	var onde []string
	for _, e := range d.FindElements("//infNFe//*") {
		if len(e.ChildElements()) > 0 || !strings.ContainsFunc(e.Text(), txt.ForaDoLeiaute) {
			continue
		}
		nome := nomesCampoXML[e.Tag]
		if nome == "" {
			nome = "campo " + e.Tag
		}
		for p := e.Parent(); p != nil; p = p.Parent() {
			if p.Tag == "det" {
				nome += " do item " + p.SelectAttrValue("nItem", "")
				break
			}
			if g := nomesGrupoXML[p.Tag]; g != "" {
				nome += g
				break
			}
		}
		if !slices.Contains(onde, nome) {
			onde = append(onde, nome)
		}
	}
	return onde
}
