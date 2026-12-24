package sefaz

import (
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
)

// dvReferencia refaz o módulo 11 da chave por fora do código: valor do caractere = ASCII - 48, pesos 2 a 9 da direita para a esquerda.
func dvReferencia(base string) string {
	soma, peso := 0, 2
	for i := len(base) - 1; i >= 0; i-- {
		soma += (int(base[i]) - 48) * peso
		if peso++; peso == 10 {
			peso = 2
		}
	}
	if dv := 11 - soma%11; dv < 10 {
		return string(rune('0' + dv))
	}
	return "0"
}

func TestChaveCNPJAlfanumerico(t *testing.T) {
	n := notaTeste()
	n.Emitente.CNPJ = "12ABC34501DE35"
	k, _, err := GerarChave(n)
	if err != nil {
		t.Fatal(err)
	}
	if len(k) != 44 || k[6:20] != "12ABC34501DE35" || k[43:] != dvReferencia(k[:43]) {
		t.Fatalf("chave alfanumérica inesperada: %s", k)
	}
	if err := ValidarChave(k); err != nil {
		t.Fatal(err)
	}
	// DV errado, letra fora do CNPJ e minúscula são recusados
	if ValidarChave(k[:43]+"X") == nil || ValidarChave(k[:43]+string(rune('0'+(int(k[43]-'0')+1)%10))) == nil {
		t.Fatal("aceitou DV incorreto")
	}
	if ValidarChave("A"+k[1:]) == nil || ValidarChave(strings.ToLower(k)) == nil {
		t.Fatal("aceitou letra fora do CNPJ do emitente ou minúscula")
	}
	// a chave numérica continua igual
	n.Emitente.CNPJ = "12345678000195"
	if k, _, err = GerarChave(n); err != nil || k != "35261112345678000195550010000001231123456788" {
		t.Fatal(k, err)
	}
	// letra no DV do CNPJ não gera chave
	n.Emitente.CNPJ = "12ABC34501DEA5"
	if _, _, err = GerarChave(n); err == nil {
		t.Fatal("aceitou letra no DV do CNPJ")
	}
}

func TestXMLCNPJAlfanumericoEmDestinatario(t *testing.T) {
	n := notaTeste()
	n.Emitente.CNPJ = "12ABC34501DE35"
	n.Destinatario.Documento = "12ABC34501DE35"
	b, _, err := GerarXML(n)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(b), "<CNPJ>12ABC34501DE35</CNPJ>"); got != 2 {
		t.Fatalf("CNPJ alfanumérico em maiúsculas, sem pontuação, no emitente e no destinatário (%d)", got)
	}
}

func TestXMLNormalizaCNPJCartaoEResponsavel(t *testing.T) {
	n := notaTeste()
	n.Pagamentos = []fiscal.Pagamento{{Meio: "03", Valor: "10.00", Integracao: 2, CNPJCredenciadora: "12.abc.345/01de-35"}}
	n.ResponsavelTecnico = &fiscal.ResponsavelTecnico{CNPJ: "12.abc.345/01de-35", Contato: "Teste", Email: "fiscal@nitrous.test", Telefone: "7532221111"}
	b, _, err := GerarXML(n)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(b), "<CNPJ>12ABC34501DE35</CNPJ>") != 2 {
		t.Fatal("CNPJ n?o normalizado no cart?o e respons?vel t?cnico")
	}
}

// cNF sorteado: sempre oito dígitos (com zeros à esquerda) e a chave sai válida.
func TestGerarChaveCNFSorteadoTemOitoDigitos(t *testing.T) {
	n := notaTeste()
	n.CodigoNumerico = ""
	for i := 0; i < 200; i++ {
		k, cn, err := GerarChave(n)
		if err != nil || !br.DigitosExatos(cn, 8) || ValidarChave(k) != nil || k[35:43] != cn {
			t.Fatal(k, cn, err)
		}
	}
}
