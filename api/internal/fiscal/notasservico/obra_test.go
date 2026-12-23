package notasservico

import (
	"testing"

	"nitrous/api/internal/platform/apperr"
)

func TestNormalizarObra(t *testing.T) {
	casos := []struct {
		nome, codigo string
		obra         *ObraServico
		campo        string // campo com erro; vazio = aceita
	}{
		{"em branco", "010101", &ObraServico{CodigoObra: "  "}, ""},
		{"cno", "070202", &ObraServico{CodigoObra: "900000000000"}, ""},
		{"cib", "070501", &ObraServico{CIB: "ab12cd34"}, ""},
		{"endereço", "070601", &ObraServico{CEP: "01001-000", Logradouro: "Praça da Sé", Numero: "1", Bairro: "Sé"}, ""},
		{"exceção 99.01.01", "990101", &ObraServico{CodigoObra: "1"}, ""},
		{"serviço sem obra (E0372)", "010101", &ObraServico{CodigoObra: "1"}, "obra"},
		{"duas formas", "070202", &ObraServico{CodigoObra: "1", CIB: "AB12CD34"}, "obra"},
		{"só a inscrição", "070202", &ObraServico{InscricaoImobiliaria: "1"}, "obra"},
		{"cib curto", "070202", &ObraServico{CIB: "123"}, "obra.cib"},
		{"endereço incompleto", "070202", &ObraServico{Logradouro: "Praça da Sé"}, "obra.cep"},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		normalizarObra(c.obra, c.codigo, f)
		if c.campo == "" && len(f) > 0 {
			t.Errorf("%s: %v", c.nome, f)
		}
		if c.campo != "" && f[c.campo] == "" {
			t.Errorf("%s: esperava erro em %s, veio %v", c.nome, c.campo, f)
		}
	}
}
