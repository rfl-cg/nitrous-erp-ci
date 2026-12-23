package sefaz

import (
	"testing"

	"nitrous/api/internal/fiscal"
)

// ORIGEM.md contém as fontes oficiais. Teste documental: não acessa a SEFAZ.
func TestHomologacaoEnderecosBahiaENacional(t *testing.T) {
	for servico, caminho := range map[string]string{
		"Autorizacao":    "NFeAutorizacao4/NFeAutorizacao4.asmx",
		"RetAutorizacao": "NFeRetAutorizacao4/NFeRetAutorizacao4.asmx",
		"Consulta":       "NFeConsultaProtocolo4/NFeConsultaProtocolo4.asmx",
		"Status":         "NFeStatusServico4/NFeStatusServico4.asmx",
		"Evento":         "NFeRecepcaoEvento4/NFeRecepcaoEvento4.asmx",
		"Inutilizacao":   "NFeInutilizacao4/NFeInutilizacao4.asmx",
	} {
		u, e := URLServico("BA", fiscal.Homologacao, 55, servico, "")
		if e != nil || u != "https://hnfe.sefaz.ba.gov.br/webservices/"+caminho {
			t.Fatalf("%s: %s %v", servico, u, e)
		}
	}
	for servico, caminho := range map[string]string{
		"Autorizacao":    "NfeAutorizacao/NFeAutorizacao4.asmx",
		"RetAutorizacao": "NfeRetAutorizacao/NFeRetAutorizacao4.asmx",
		"Consulta":       "NfeConsulta/NfeConsulta4.asmx",
		"Status":         "NfeStatusServico/NfeStatusServico4.asmx",
		"Evento":         "recepcaoevento/recepcaoevento4.asmx",
		"Inutilizacao":   "nfeinutilizacao/nfeinutilizacao4.asmx",
	} {
		u, e := URLServico("BA", 2, 65, servico, "")
		if e != nil || u != "https://nfce-homologacao.svrs.rs.gov.br/ws/"+caminho {
			t.Fatalf("%s: %s %v", servico, u, e)
		}
	}
	for _, servico := range []string{"Distribuicao", "Manifestacao"} {
		caminho := "NFeDistribuicaoDFe/NFeDistribuicaoDFe.asmx"
		if servico == "Manifestacao" {
			caminho = "NFeRecepcaoEvento4/NFeRecepcaoEvento4.asmx"
		}
		u, e := URLServico("BA", 2, 55, servico, "")
		if e != nil || u != "https://hom1.nfe.fazenda.gov.br/"+caminho {
			t.Fatalf("%s: %s %v", servico, u, e)
		}
	}
	if servicos["Manifestacao"] != servicos["Evento"] {
		t.Fatal("Manifestação deve usar o contrato 4.00 de recepção de eventos")
	}
}
