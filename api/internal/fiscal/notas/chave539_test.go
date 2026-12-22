package notas

import (
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
)

// TEST-128: `chaveDoMotivo539`, a chave que a SEFAZ diz ter para a numeração, lida do motivo da rejeição 539.

// chave539 gera uma chave válida: a nossa é a nota 1 da série 1; `mudar` troca o que o caso precisa.
func chave539(t *testing.T, mudar func(*fiscal.Nota)) string {
	t.Helper()
	n := fiscal.Nota{UF: "BA", Modelo: 55, Serie: 1, Numero: 1, Ambiente: fiscal.Homologacao, Emissao: time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC),
		TipoEmissao: 1, CodigoNumerico: "10000001", Emitente: fiscal.Emitente{CNPJ: "11222333000181"}}
	if mudar != nil {
		mudar(&n)
	}
	k, _, err := sefaz.GerarChave(n)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// dvErrado troca o dígito verificador da chave.
func dvErrado(k string) string { return k[:43] + string('0'+(k[43]-'0'+1)%10) }

func TestChaveDoMotivo539(t *testing.T) {
	nossa := chave539(t, nil)
	// mesma numeração, outra chave: outro sistema usou outro código numérico, em outro mês
	outra := chave539(t, func(n *fiscal.Nota) {
		n.CodigoNumerico, n.Emissao = "20000002", time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	})
	terceira := chave539(t, func(n *fiscal.Nota) { n.CodigoNumerico = "30000003" })
	outroCNPJ := chave539(t, func(n *fiscal.Nota) { n.Emitente.CNPJ = "12345678000195" })
	outroModelo := chave539(t, func(n *fiscal.Nota) { n.Modelo = 65 })
	outraSerie := chave539(t, func(n *fiscal.Nota) { n.Serie = 2 })
	outroNumero := chave539(t, func(n *fiscal.Nota) { n.Numero = 2 })

	chNFe := func(k string) string {
		return "Rejeicao: Duplicidade de NF-e, com diferenca na Chave de Acesso [chNFe:" + k + "][nRec:352600000000001]"
	}
	bahia := func(k string) string {
		return "Rejeicao: Duplicidade de NF-e com diferenca na Chave de Acesso. " + k + " diferente de " + nossa
	}
	casos := []struct{ nome, motivo, nossa, quer string }{
		{"motivo sem chave", "Rejeicao: Duplicidade de NF-e, com diferenca na Chave de Acesso", nossa, ""},
		{"motivo vazio", "", nossa, ""},
		{"chNFe com a chave da SEFAZ", chNFe(outra), nossa, outra},
		{"chNFe em caixa alta e com espaço", "CHNFE: " + outra, nossa, outra},
		{"chNFe com a nossa própria chave", chNFe(nossa), nossa, ""},
		// o formato "chNFe:" é a SEFAZ dizendo qual chave tem: vale sem outra conferência (CNPJ e dígito)
		{"chNFe de outro CNPJ vale assim mesmo", chNFe(outroCNPJ), nossa, outroCNPJ},
		{"chNFe com a nossa e outra solta depois", "[chNFe:" + nossa + "] " + outra, nossa, outra},
		{"chave solta (SEFAZ-BA)", bahia(outra), nossa, outra},
		{"só a nossa chave solta", "Chave de Acesso " + nossa, nossa, ""},
		{"solta de outro CNPJ", bahia(outroCNPJ), nossa, ""},
		{"solta de outro modelo", bahia(outroModelo), nossa, ""},
		{"solta de outra série", bahia(outraSerie), nossa, ""},
		{"solta de outro número", bahia(outroNumero), nossa, ""},
		{"solta com dígito verificador errado", bahia(dvErrado(outra)), nossa, ""},
		{"solta grudada em mais dígitos não é chave", "protocolo " + outra + "9", nossa, ""},
		{"a primeira não serve, a segunda serve", "Chaves " + outroCNPJ + " e " + outra, nossa, outra},
		{"duas que servem: a primeira", "Chaves " + terceira + " e " + outra, nossa, terceira},
		// sem a nossa chave não há numeração para comparar: vale qualquer chave válida
		{"sem a nossa chave", "Chave " + outroCNPJ, "", outroCNPJ},
		{"sem a nossa chave e dígito errado", "Chave " + dvErrado(outra), "", ""},
	}
	for _, c := range casos {
		if got := chaveDoMotivo539(c.motivo, c.nossa); got != c.quer {
			t.Errorf("%s: chaveDoMotivo539 = %q, esperado %q", c.nome, got, c.quer)
		}
	}
}

// CNPJ alfanumérico: a chave tem letras, e o motivo em minúsculas é lido do mesmo jeito.
func TestChaveDoMotivo539CNPJAlfanumerico(t *testing.T) {
	alfa := func(n *fiscal.Nota) { n.Emitente.CNPJ = "12ABC34501DE35" }
	nossa := chave539(t, alfa)
	outra := chave539(t, func(n *fiscal.Nota) { alfa(n); n.CodigoNumerico = "20000002" })
	for _, motivo := range []string{"chNFe:" + outra, "Chave de Acesso. " + strings.ToLower(outra) + " diferente de " + nossa} {
		if got := chaveDoMotivo539(motivo, nossa); got != outra {
			t.Errorf("%q: chaveDoMotivo539 = %q, esperado %q", motivo, got, outra)
		}
	}
}
