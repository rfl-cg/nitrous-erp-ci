package plataforma

import (
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// TestExigirMotivo cobre a regra do motivo (DUP-204) sem banco: apara, conta caracteres (não bytes) e devolve o aparado.
func TestExigirMotivo(t *testing.T) {
	casos := []struct {
		nome, motivo string
		ok           bool
		aparado      string
	}{
		{"vazio", "", false, ""},
		{"9 caracteres", "123456789", false, "123456789"},
		{"10 caracteres", "1234567890", true, "1234567890"},
		{"10 espaços", strings.Repeat(" ", 10), false, ""},
		{"10 caracteres com espaço nas pontas", "  1234567890  ", true, "1234567890"},
		{"9 caracteres com espaço nas pontas", "  123456789  ", false, "123456789"},
		{"acento conta como 1", "ação ação ", false, "ação ação"}, // 9 caracteres, 11 bytes: contar bytes aprovaria
		{"acentos somando 10", "ações aqui", true, "ações aqui"},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		if got := exigirMotivo(f, c.motivo); got != c.aparado {
			t.Errorf("%s: motivo aparado = %q, queria %q", c.nome, got, c.aparado)
		}
		if ok := len(f) == 0; ok != c.ok {
			t.Errorf("%s: válido = %v, queria %v (%v)", c.nome, ok, c.ok, f)
		}
		if !c.ok && f["motivo"] != msgMotivo {
			t.Errorf("%s: mensagem = %q", c.nome, f["motivo"])
		}
		m, err := motivoObrigatorio(c.motivo)
		if m != c.aparado || (err == nil) != c.ok {
			t.Errorf("%s: motivoObrigatorio = %q, %v", c.nome, m, err)
		}
		if err != nil {
			e, ok := apperr.As(err)
			if !ok || e.Kind != apperr.KindInvalid || e.Fields["motivo"] != "Informe o motivo, com pelo menos 10 caracteres." {
				t.Errorf("%s: erro = %v, queria 422 com o campo motivo", c.nome, err)
			}
		}
	}
}

// TestExigirMotivoSomaAosOutrosCampos: o motivo entra no mesmo mapa dos demais erros, sem apagá-los.
func TestExigirMotivoSomaAosOutrosCampos(t *testing.T) {
	f := apperr.Fields{}
	f["texto"] = "De 3 a 2000 caracteres."
	exigirMotivo(f, "curto")
	if len(f) != 2 || f["texto"] == "" || f["motivo"] != msgMotivo {
		t.Errorf("campos = %v", f)
	}
}
