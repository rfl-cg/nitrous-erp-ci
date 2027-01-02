package rejeicoes

import (
	"strings"
	"testing"
)

func TestCatalogoCompleto(t *testing.T) {
	todas := Todas()
	if len(todas) < 60 {
		t.Fatalf("catálogo com %d rejeições; o mínimo combinado é 60", len(todas))
	}
	vistos := map[int]bool{}
	for _, r := range todas {
		if vistos[r.CStat] {
			t.Errorf("cStat %d duplicado", r.CStat)
		}
		vistos[r.CStat] = true
		if r.CStat < 200 || r.CStat > 999 {
			t.Errorf("cStat %d fora da faixa de rejeição do MOC", r.CStat)
		}
		if strings.TrimSpace(r.Causa) == "" || strings.TrimSpace(r.Correcao) == "" || strings.TrimSpace(r.Fonte) == "" {
			t.Errorf("cStat %d sem causa, correção ou fonte: %+v", r.CStat, r)
		}
		if !strings.HasPrefix(r.Fonte, "MOC") {
			t.Errorf("cStat %d: fonte não oficial: %q", r.CStat, r.Fonte)
		}
		switch r.Repetir {
		case NaoRepetir, Consultar, Repetir:
		default:
			t.Errorf("cStat %d: Repetir %q inválido", r.CStat, r.Repetir)
		}
	}
}

func TestBuscar(t *testing.T) {
	casos := []struct {
		cstat   int
		repetir string
		causa   string
	}{
		{204, Consultar, "mesmo modelo, série e número"},
		{228, NaoRepetir, "30 dias"},
		{778, NaoRepetir, "NCM"},
		{539, NaoRepetir, "outra chave"},
		{464, NaoRepetir, "hash do QR Code"},
	}
	for _, c := range casos {
		r, ok := Buscar(c.cstat)
		if !ok {
			t.Fatalf("cStat %d ausente", c.cstat)
		}
		if r.Repetir != c.repetir || !strings.Contains(r.Causa, c.causa) {
			t.Errorf("cStat %d: %+v", c.cstat, r)
		}
	}
}

func TestCodigoDesconhecidoDevolveVazio(t *testing.T) {
	for _, c := range []int{0, -1, 100, 12345} {
		if r, ok := Buscar(c); ok || r != (Rejeicao{}) {
			t.Errorf("cStat %d deveria ser desconhecido: %+v", c, r)
		}
	}
}

func TestCamposApontamCodigoDoCatalogo(t *testing.T) {
	for cstat, campo := range campos {
		if _, ok := Buscar(cstat); !ok {
			t.Errorf("cStat %d (%s) sem explicação no catálogo", cstat, campo)
		}
	}
	if Campo(778) != "itens[].ncm" || Campo(232) != "destinatario.ie" || Campo(213) != "" || Campo(732) != "" || Campo(0) != "" {
		t.Errorf("campos: 778=%q 232=%q 213=%q 732=%q", Campo(778), Campo(232), Campo(213), Campo(732))
	}
}
