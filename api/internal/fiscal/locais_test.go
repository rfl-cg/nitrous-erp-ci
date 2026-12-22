package fiscal

import (
	"strings"
	"testing"
)

func localValido() *LocalNota {
	return &LocalNota{Documento: "11222333000181", Nome: "ARMAZEM", IE: "111222333444", Endereco: Endereco{Logradouro: "Av Armazem", Numero: "500", Bairro: "Distrito", CodigoMunicipio: "3509502", Municipio: "CAMPINAS", UF: "SP", CEP: "13000000"}}
}

func TestValidarLocaisRetiradaEntrega(t *testing.T) {
	casos := []struct {
		nome string
		ajus func(n *Nota)
		erro string // trecho esperado; vazio = nota válida
	}{
		{"sem_local", func(n *Nota) {}, ""},
		{"retirada_cnpj_ie", func(n *Nota) { n.Retirada = localValido() }, ""},
		{"entrega_cpf", func(n *Nota) { l := localValido(); l.Documento, l.IE = "52998224725", ""; n.Entrega = l }, ""},
		{"os_dois", func(n *Nota) { n.Retirada, n.Entrega = localValido(), localValido() }, ""},
		{"cnpj_dv_errado", func(n *Nota) { l := localValido(); l.Documento = "11222333000182"; n.Retirada = l }, "Local de retirada: informe um CPF ou CNPJ válido"},
		{"cpf_dv_errado", func(n *Nota) { l := localValido(); l.Documento = "52998224726"; n.Entrega = l }, "Local de entrega: informe um CPF ou CNPJ válido"},
		{"ie_invalida", func(n *Nota) { l := localValido(); l.IE = "12AB"; n.Retirada = l }, "inscrição estadual deve ter"},
		{"ie_zerada", func(n *Nota) { l := localValido(); l.IE = "000000"; n.Entrega = l }, "todo zerado"},
		{"ie_isento", func(n *Nota) { l := localValido(); l.IE = "ISENTO"; n.Entrega = l }, ""},
		{"endereco_incompleto", func(n *Nota) { l := localValido(); l.Endereco.Logradouro, l.Endereco.Bairro = "", ""; n.Retirada = l }, "informe o logradouro"},
		{"municipio_sem_ibge", func(n *Nota) { l := localValido(); l.Endereco.CodigoMunicipio = "35"; n.Entrega = l }, "código IBGE"},
		{"uf_invalida", func(n *Nota) { l := localValido(); l.Endereco.UF = "XX"; n.Entrega = l }, "estado (UF)"},
		{"nfce", func(n *Nota) { n.Modelo = 65; n.Retirada = localValido() }, "só valem na NF-e"},
		{"retirada_igual_emitente_nao_barra", func(n *Nota) {
			l := localValido()
			n.Emitente.Endereco = l.Endereco
			n.Emitente.CNPJ = l.Documento
			n.Retirada = l
		}, ""},
	}
	for _, cs := range casos {
		t.Run(cs.nome, func(t *testing.T) {
			n := notaNFeSimples()
			cs.ajus(&n)
			err := ValidarNota(n)
			if cs.erro == "" {
				if err != nil {
					t.Fatalf("nota válida reprovada: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), cs.erro) {
				t.Fatalf("esperava %q, veio %v", cs.erro, err)
			}
		})
	}
}

func TestOrientacaoLocalCCC(t *testing.T) {
	retirada := []int{942, 165, 167, 168, 169, 183, 184}
	entrega := []int{171, 173, 175, 176, 177, 185, 186}
	for _, c := range retirada {
		if m := OrientacaoLocalCCC(c); !strings.Contains(m, "local de retirada") {
			t.Errorf("cStat %d: %q", c, m)
		}
		if m := (Retorno{CStat: c, XMotivo: "Rejeicao X"}).MotivoComOrientacao(); !strings.Contains(m, "Motivo da SEFAZ: Rejeicao X") || !strings.Contains(m, "retirada") {
			t.Errorf("cStat %d sem orientação preservando o motivo: %q", c, m)
		}
	}
	for _, c := range entrega {
		if m := OrientacaoLocalCCC(c); !strings.Contains(m, "local de entrega") {
			t.Errorf("cStat %d: %q", c, m)
		}
	}
	if OrientacaoLocalCCC(539) != "" || (Retorno{CStat: 539, XMotivo: "x"}).MotivoComOrientacao() != "x" {
		t.Error("cStat fora da NT não pode ganhar orientação")
	}
}
