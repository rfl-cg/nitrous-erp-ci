package sefaz

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"fmt"
	"github.com/beevik/etree"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/rede"
	"strconv"
)

// Fonte dos hosts e do contrato 4.00 de manifestação: ORIGEM.md.
func urlNacional(amb fiscal.Ambiente, servico string) string {
	host := "https://www.nfe.fazenda.gov.br"
	if servico == "Distribuicao" {
		host = "https://www1.nfe.fazenda.gov.br"
	}
	if int(amb) == 2 {
		host = "https://hom1.nfe.fazenda.gov.br"
	}
	if servico == "Manifestacao" {
		return host + "/NFeRecepcaoEvento4/NFeRecepcaoEvento4.asmx"
	}
	return host + "/NFeDistribuicaoDFe/NFeDistribuicaoDFe.asmx"
}
func (c *Cliente) Distribuir(ctx context.Context, cnpj, nsu string) (fiscal.Distribuicao, error) {
	var r fiscal.Distribuicao
	if !cnpjNFe(cnpj) || !br.DigitosExatos(nsu, 15) {
		return r, fmt.Errorf("CNPJ ou NSU inválido")
	}
	d := requisicao("distDFeInt")
	d.Root().SelectAttr("versao").Value = "1.01"
	numero(d.Root(), "tpAmb", int(c.cfg.Ambiente))
	tag(d.Root(), "cUFAutor", br.CodigoUF(c.cfg.UF))
	tag(d.Root(), "CNPJ", cnpj)
	tag(d.Root().CreateElement("distNSU"), "ultNSU", nsu)
	b, _ := d.WriteToBytes()
	e, _, err := c.enviar(ctx, "Distribuicao", b)
	if err != nil {
		return r, err
	}
	ret := find(e, "retDistDFeInt")
	if ret == nil {
		return r, fmt.Errorf("resposta sem distribuição")
	}
	r.CStat, err = strconv.Atoi(texto(ret, "cStat"))
	if err != nil {
		return r, err
	}
	r.Motivo = texto(ret, "xMotivo")
	r.UltNSU = texto(ret, "ultNSU")
	r.MaxNSU = texto(ret, "maxNSU")
	if r.CStat == 138 || r.CStat == 137 {
		if !br.DigitosExatos(r.UltNSU, 15) || !br.DigitosExatos(r.MaxNSU, 15) || r.UltNSU < nsu || r.MaxNSU < r.UltNSU {
			return r, fmt.Errorf("cursor NSU inválido")
		}
	}
	err = lerLote(ret, &r)
	return r, err
}

var _ fiscal.EmissorXMLPorChave = (*Cliente)(nil)

// BaixarXMLPorChave consulta a distribuição nacional pela chave (consChNFe) e devolve os documentos entregues (o nfeProc, schema
// procNFe). Não mexe no cursor NSU. A SEFAZ limita as consultas repetidas da mesma chave (cStat 656): o chamador não deve insistir.
func (c *Cliente) BaixarXMLPorChave(ctx context.Context, cnpj, chave string) (fiscal.Distribuicao, error) {
	var r fiscal.Distribuicao
	if !cnpjNFe(cnpj) {
		return r, fmt.Errorf("CNPJ inválido")
	}
	if err := ValidarChave(chave); err != nil {
		return r, err
	}
	d := requisicao("distDFeInt")
	d.Root().SelectAttr("versao").Value = "1.01"
	numero(d.Root(), "tpAmb", int(c.cfg.Ambiente))
	tag(d.Root(), "cUFAutor", br.CodigoUF(c.cfg.UF))
	tag(d.Root(), "CNPJ", cnpj)
	tag(d.Root().CreateElement("consChNFe"), "chNFe", chave)
	b, _ := d.WriteToBytes()
	e, _, err := c.enviar(ctx, "Distribuicao", b)
	if err != nil {
		return r, err
	}
	ret := find(e, "retDistDFeInt")
	if ret == nil {
		return r, fmt.Errorf("resposta sem distribuição")
	}
	if r.CStat, err = strconv.Atoi(texto(ret, "cStat")); err != nil {
		return r, err
	}
	r.Motivo = texto(ret, "xMotivo")
	r.UltNSU = texto(ret, "ultNSU")
	r.MaxNSU = texto(ret, "maxNSU")
	err = lerLote(ret, &r)
	return r, err
}

// lerLote descompacta (base64 + gzip, até 5 MiB cada) os docZip do lote da distribuição.
func lerLote(ret *etree.Element, r *fiscal.Distribuicao) error {
	lote := find(ret, "loteDistDFeInt")
	if lote == nil {
		return nil
	}
	for _, doc := range lote.ChildElements() {
		z, err := base64.StdEncoding.DecodeString(doc.Text())
		if err != nil {
			return err
		}
		gz, err := gzip.NewReader(bytes.NewReader(z))
		if err != nil {
			return err
		}
		xml, err := rede.LerCorpo(gz, 5<<20)
		gz.Close()
		if err != nil {
			return fmt.Errorf("documento distribuído acima do limite ou inválido")
		}
		r.Documentos = append(r.Documentos, fiscal.DocumentoDFe{NSU: doc.SelectAttrValue("NSU", ""), Schema: doc.SelectAttrValue("schema", ""), XML: xml})
	}
	return nil
}
