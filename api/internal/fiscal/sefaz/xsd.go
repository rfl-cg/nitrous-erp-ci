package sefaz

import (
	"context"
	"fmt"
	"github.com/beevik/etree"
	"nitrous/api/internal/fiscal/xmlfiscal"
)

// validarXSD usa o pacote embutido no binário, salvo se Config.DiretorioSchemas apontar outra pasta.
func (c *Cliente) validarXSD(ctx context.Context, esquema string, xml []byte) error {
	dir := c.cfg.DiretorioSchemas
	if dir == "" {
		var err error
		if dir, err = diretorioEsquemasEmbutidos(); err != nil {
			return err
		}
	}
	return xmlfiscal.ValidarXSD(ctx, dir, c.cfg.ExecutavelXMLLint, esquema, xml)
}

// esquemasDetEvento relaciona o tpEvento ao esquema oficial do seu detEvento.
var esquemasDetEvento = map[string]string{
	"110111": "e110111_v1.00.xsd", "110112": "e110112_v1.00.xsd", "110110": "e110110_v1.00.xsd",
	"110300": "e110300_v1.00.xsd", "110001": "e110001_v1.00.xsd",
	"210200": "e210200_v1.00.xsd", "210210": "e210210_v1.00.xsd", "210220": "e210220_v1.00.xsd", "210240": "e210240_v1.00.xsd",
}

func (c *Cliente) validarPayload(ctx context.Context, servico string, b []byte) error {
	esquemas := map[string]string{
		"ConsultaCadastro": "CadConsultaCadastro/consCad_v2.00.xsd",
		"Distribuicao":     "distDFeInt_v1.01.xsd",
		"Autorizacao":      "enviNFe_v4.00.xsd", "Inutilizacao": "inutNFe_v4.00.xsd",
		"Consulta": "consSitNFe_v4.00.xsd", "Status": "consStatServ_v4.00.xsd", "RetAutorizacao": "consReciNFe_v4.00.xsd",
	}
	// A manifestação do destinatário é um evento comum (envEvento) enviado ao Ambiente Nacional.
	if servico == "Evento" || servico == "Manifestacao" {
		d := etree.NewDocument()
		if err := d.ReadFromBytes(b); err != nil || d.Root() == nil {
			return fmt.Errorf("XML de evento inválido")
		}
		tipo := find(d.Root(), "tpEvento")
		if tipo == nil {
			return fmt.Errorf("tipo de evento ausente")
		}
		detalhe, ok := esquemasDetEvento[tipo.Text()]
		if !ok {
			return fmt.Errorf("tipo de evento sem esquema suportado")
		}
		// O pacote oficial vigente valida o envelope pelo esquema genérico de evento (que já aceita
		// chave e CNPJ alfanuméricos) e o detEvento pelo esquema próprio do tipo.
		if err := c.validarXSD(ctx, "envEvento_v1.00.xsd", b); err != nil {
			return err
		}
		det := find(d.Root(), "detEvento")
		if det == nil {
			return fmt.Errorf("detalhe do evento ausente")
		}
		cp := det.Copy()
		cp.CreateAttr("xmlns", namespace)
		isolado := etree.NewDocument()
		isolado.SetRoot(cp)
		bd, err := isolado.WriteToBytes()
		if err != nil {
			return err
		}
		return c.validarXSD(ctx, detalhe, bd)
	}
	esquema, ok := esquemas[servico]
	if !ok {
		return fmt.Errorf("serviço sem esquema XSD suportado")
	}
	return c.validarXSD(ctx, esquema, b)
}
