package nfse

import (
	"context"
	"os"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
)

func TestLerNFSeAutorizada(t *testing.T) {
	b, err := os.ReadFile("testdata/nfse_autorizada.xml")
	if err != nil {
		t.Fatal(err)
	}
	l, err := Ler(b)
	if err != nil {
		t.Fatal(err)
	}
	if l.Chave != "35503082211444777000161000000000000126110123456789" || l.NumeroNFSe != "12" || l.Ambiente != 2 || l.Serie != "1" || l.NumeroDPS != "12" {
		t.Fatalf("identificação: %+v", l)
	}
	if l.Prestador.Documento() != "11444777000161" || l.Prestador.Nome != "Comercial Serra Ltda" || l.Prestador.CodMun != "3550308" {
		t.Fatalf("prestador: %+v", l.Prestador)
	}
	if l.Tomador == nil || l.Tomador.Documento() != "11222333000181" || l.Tomador.CodMun != "3304557" || l.Tomador.Logradouro != "Avenida Central" {
		t.Fatalf("tomador: %+v", l.Tomador)
	}
	if l.VServ != "1000.00" || l.VISS != "20.00" || l.AliquotaISS != "2.00" || l.VLiq != "1000.00" || l.CodTribNac != "010101" || l.TribISSQN != 1 || l.CodMunIncid != "3550308" {
		t.Fatalf("valores: %+v", l)
	}
	if l.EmitidaEm.Format("2006-01-02") != "2026-11-20" || l.Competencia != "2026-11-20" || l.Assinada {
		t.Fatalf("datas ou assinatura: %+v", l)
	}
}

func TestLerNFSeRecusa(t *testing.T) {
	b, _ := os.ReadFile("testdata/nfse_autorizada.xml")
	casos := map[string]struct {
		xml, erro string
	}{
		"vazio":       {"  ", "vazio"},
		"lixo":        {"nada", "XML válido"},
		"dtd":         {`<!DOCTYPE NFSe [<!ENTITY a "b">]><NFSe/>`, "DTD"},
		"outra raiz":  {`<CompNfse xmlns="http://www.abrasf.org.br/nfse.xsd"/>`, "padrão nacional"},
		"sem espaço":  {strings.Replace(string(b), ` xmlns="http://www.sped.fazenda.gov.br/nfse"`, "", 1), "padrão nacional"},
		"id curto":    {strings.Replace(string(b), `Id="NFS35503082211444777000161000000000000126110123456789"`, `Id="NFS123"`, 1), "chave de acesso"},
		"cancelada":   {strings.Replace(string(b), "<cStat>100</cStat>", "<cStat>101</cStat>", 1), "não está autorizada"},
		"sem prestad": {strings.Replace(string(b), "<CNPJ>11444777000161</CNPJ>\n<IM>", "<IM>", 1), "prestador"},
		"sem valor":   {strings.Replace(string(b), "<vServ>1000.00</vServ>", "<vServ>abc</vServ>", 1), "valor dos serviços"},
	}
	casos["segunda raiz"] = struct{ xml, erro string }{string(b) + "<NFSe/>", "depois da NFS-e"}
	casos["texto solto"] = struct{ xml, erro string }{string(b) + "\nlixo", "depois da NFS-e"}
	for nome, c := range casos {
		_, err := Ler([]byte(c.xml))
		if err == nil || !strings.Contains(err.Error(), c.erro) {
			t.Errorf("%s: esperava erro com %q, veio %v", nome, c.erro, err)
		}
	}
}

// O esquema da NFS-e (NFSe_v1.01.xsd) é aceito pelo validador; a amostra sem Signature não passa nele.
func TestValidarXSDNFSe(t *testing.T) {
	b, _ := os.ReadFile("testdata/nfse_autorizada.xml")
	err := ValidarXSD(context.Background(), fiscal.Homologacao, "NFSe_v1.01.xsd", b, "")
	if err == nil || strings.Contains(err.Error(), "não suportado") {
		t.Fatalf("a amostra sem assinatura deveria reprovar no XSD, não ser recusada como esquema desconhecido: %v", err)
	}
}

func TestLerNFSeAceitaComentarioFinal(t *testing.T) {
	b, _ := os.ReadFile("testdata/nfse_autorizada.xml")
	if _, err := Ler([]byte(string(b) + "\n<!-- fim -->\n")); err != nil {
		t.Fatal(err)
	}
}
