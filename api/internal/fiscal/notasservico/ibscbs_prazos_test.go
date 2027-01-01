package notasservico

import (
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/fiscal"
)

// Antes de qualquer consulta à referência: produção sem a liberação para (como antes do rtc-55) e, liberada, o MEI e o Simples
// seguem sem o grupo em qualquer data.
func TestIBSCBSDPSEmProducaoPrecisaDaLiberacao(t *testing.T) {
	s := &Service{}
	nota := NotaServico{Ambiente: int(fiscal.Producao)}
	em2026 := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	g, err := s.ibscbsDPS(t.Context(), ConfigNFSe{Regime: "normal"}, nota, em2026, nil)
	if g != nil || err == nil || !strings.Contains(err.Error(), "desativado nesta loja") {
		t.Errorf("sem liberação: %v %v", g, err)
	}
	for _, regime := range []string{"sn", "sn_excesso", "mei"} {
		for _, data := range []time.Time{em2026, time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)} {
			g, err = s.ibscbsDPS(t.Context(), ConfigNFSe{Regime: regime, IBSCBSProducao: true}, nota, data, nil)
			if g != nil || err != nil {
				t.Errorf("%s em %d segue sem o grupo: %v %v", regime, data.Year(), g, err)
			}
		}
	}
}

func TestIBSCBSNaProducaoPorRegimeECompetencia(t *testing.T) {
	for _, c := range []struct {
		regime, competencia string
		quer                bool
	}{
		{"normal", "2025-12-31", false},
		{"normal", "2026-01-01", true},
		{"sn", "2026-12-31", false},
		{"sn", "2027-01-01", false},
		{"sn", "2027-03-01", false},
		{"sn_excesso", "2027-01-01", false},
		{"mei", "2027-06-01", false},
	} {
		if tem := ibscbsNaProducao(c.regime, c.competencia); tem != c.quer {
			t.Errorf("%s %s: %v, queria %v", c.regime, c.competencia, tem, c.quer)
		}
	}
}

func TestRecusaIBSCBSProducao(t *testing.T) {
	completo := &fiscal.PessoaNFSe{Endereco: &fiscal.Endereco{}}
	for _, indOp := range []string{"020101", "020201", "020301"} {
		if msg := recusaIBSCBSProducao("070901", indOp, completo); !strings.Contains(msg, "E0932") {
			t.Errorf("%s devia pedir o grupo do imóvel: %q", indOp, msg)
		}
		// na construção civil o grupo imóvel nem é permitido (E0931): a nota segue
		if msg := recusaIBSCBSProducao("070201", indOp, completo); msg != "" {
			t.Errorf("construção com %s: %s", indOp, msg)
		}
	}
	if len(codigosComObra) != len(codigosConstrucao)+2 {
		t.Errorf("códigos de obra: %v", codigosComObra)
	}
	for _, cod := range []string{"250501", "150901", "171201", "100501"} {
		if !strings.Contains(recusaIBSCBSProducao(cod, "010101", completo), "E0903") {
			t.Errorf("%s devia recusar pelo tpOper", cod)
		}
	}
	if msg := recusaIBSCBSProducao("010701", "010101", nil); msg != "" {
		t.Errorf("sem impedimento: %s", msg)
	}
	for _, tom := range []*fiscal.PessoaNFSe{nil, {}} {
		if !strings.Contains(recusaIBSCBSProducao("010701", "100301", tom), "E0187") {
			t.Errorf("devia exigir o tomador com endereço: %+v", tom)
		}
	}
	if msg := recusaIBSCBSProducao("010701", "100301", completo); msg != "" {
		t.Errorf("tomador completo: %s", msg)
	}
}

func TestPrazosIBSCBS(t *testing.T) {
	ver := func(p []PrazoIBSCBS) string {
		s := []string{}
		for _, i := range p {
			s = append(s, i.Data+" "+i.Servicos)
		}
		return strings.Join(s, "; ")
	}
	codigos := []string{"140101", "010301", "010901", "160101", "160201", "990101", "010701", "010702", ""}
	quer := "2026-10-01 Serviços 1.07, 14.01, 16.02; 2027-01-01 Serviços 99.01; 2027-03-01 Serviços 1.03, 1.09, 16.01"
	if tem := ver(prazosIBSCBS("normal", codigos)); tem != quer {
		t.Errorf("normal: %s", tem)
	}
	quer = "2027-01-01 Serviços 1.07, 14.01, 16.02, 99.01; 2027-03-01 Serviços 1.03, 1.09, 16.01"
	if tem := ver(prazosIBSCBS("sn", codigos)); tem != quer {
		t.Errorf("simples: %s", tem)
	}
	if geral := prazosIBSCBS("normal", nil); len(geral) != 3 || geral[0].Data != "2026-10-01" {
		t.Errorf("quadro geral: %v", geral)
	}
	if geral := prazosIBSCBS("mei", nil); len(geral) != 2 || geral[0].Data != "2027-01-01" {
		t.Errorf("quadro geral do Simples: %v", geral)
	}
}
