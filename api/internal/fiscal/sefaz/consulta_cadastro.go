package sefaz

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/beevik/etree"
)

type ConsultaCadastroChave struct {
	UF, CNPJ, IE string
}

type CadastroICMS struct {
	IE, Situacao string
}

type ConsultaCadastroRetorno struct {
	CStat      int
	Inscricoes []CadastroICMS
}

func xmlConsultaCadastro(chave ConsultaCadastroChave) ([]byte, error) {
	doc := requisicao("ConsCad")
	doc.Root().SelectAttr("versao").Value = "2.00"
	inf := doc.Root().CreateElement("infCons")
	inf.CreateElement("xServ").SetText("CONS-CAD")
	inf.CreateElement("UF").SetText(chave.UF)
	if chave.CNPJ != "" {
		inf.CreateElement("CNPJ").SetText(chave.CNPJ)
	} else {
		inf.CreateElement("IE").SetText(chave.IE)
	}
	return doc.WriteToBytes()
}

func (c *Cliente) ConsultarCadastro(ctx context.Context, chave ConsultaCadastroChave) (ConsultaCadastroRetorno, error) {
	if chave.UF != c.cfg.UF || c.cfg.Modelo != 55 || c.cfg.Contingencia != "" {
		return ConsultaCadastroRetorno{}, fmt.Errorf("configuração incompatível com a consulta de cadastro")
	}
	xml, err := xmlConsultaCadastro(chave)
	if err != nil {
		return ConsultaCadastroRetorno{}, err
	}
	root, _, err := c.enviar(ctx, "ConsultaCadastro", xml)
	if err != nil {
		return ConsultaCadastroRetorno{}, err
	}
	return lerConsultaCadastro(root, chave)
}

func lerConsultaCadastro(root *etree.Element, chave ConsultaCadastroChave) (ConsultaCadastroRetorno, error) {
	ret := find(root, "retConsCad")
	if ret == nil {
		return ConsultaCadastroRetorno{}, fmt.Errorf("retConsCad ausente")
	}
	inf := ret.SelectElement("infCons")
	if inf == nil {
		return ConsultaCadastroRetorno{}, fmt.Errorf("infCons ausente")
	}
	cstat, err := strconv.Atoi(texto(inf, "cStat"))
	if err != nil || cstat < 100 || cstat > 999 {
		return ConsultaCadastroRetorno{}, fmt.Errorf("cStat inválido na consulta de cadastro")
	}
	out := ConsultaCadastroRetorno{CStat: cstat}
	if cstat != 111 && cstat != 112 {
		return out, nil
	}
	if uf := inf.SelectElement("UF"); uf == nil || uf.Text() != chave.UF {
		return ConsultaCadastroRetorno{}, fmt.Errorf("UF do retorno diverge da consulta")
	}
	cadastros := inf.SelectElements("infCad")
	if len(cadastros) == 0 {
		return ConsultaCadastroRetorno{}, fmt.Errorf("resposta da consulta de cadastro sem inscrições")
	}
	for _, cad := range cadastros {
		if chave.CNPJ != "" && texto(cad, "CNPJ") != chave.CNPJ {
			continue
		}
		ie, sit := strings.TrimSpace(texto(cad, "IE")), texto(cad, "cSit")
		if ie == "" || (sit != "0" && sit != "1") {
			return ConsultaCadastroRetorno{}, fmt.Errorf("inscrição ou situação ausente na consulta de cadastro")
		}
		out.Inscricoes = append(out.Inscricoes, CadastroICMS{IE: ie, Situacao: sit})
	}
	if len(out.Inscricoes) == 0 {
		return ConsultaCadastroRetorno{}, fmt.Errorf("CNPJ do retorno diverge da consulta")
	}
	return out, nil
}
