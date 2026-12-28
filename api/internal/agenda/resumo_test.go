package agenda

import (
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

func TestMontarResumo(t *testing.T) {
	agora := time.Date(2026, 12, 4, 8, 0, 0, 0, br.Fuso)
	if _, _, vazio := montarResumo(agora, nil, ""); !vazio {
		t.Fatal("sem itens é vazio")
	}
	// Concluído e «Ocupado» (item privado de outra pessoa) não contam.
	if _, _, vazio := montarResumo(agora, []AgendaItem{{Titulo: "Feito", Concluido: true}, {Titulo: "Privado", Ocupado: true}}, ""); !vazio {
		t.Fatal("concluído e ocupado não entram")
	}
	assunto, corpo, vazio := montarResumo(agora, []AgendaItem{
		{Camada: CamadaMeus, Tipo: TipoTarefa, Titulo: "Conferir caixa", Inicio: agora.Add(9 * time.Hour)},
		{Camada: CamadaMeus, Tipo: TipoCompromisso, Titulo: "Reunião", Inicio: agora.Add(7 * time.Hour), Local: "Sala 1"},
		{Camada: CamadaVendas, Tipo: "orcamento_validade", Titulo: "Orçamentos vencem hoje", Subtitulo: "3 orçamentos"},
	}, "https://app.nitrous.test")
	if vazio || !strings.Contains(assunto, "Sua agenda de hoje (04/12)") {
		t.Fatalf("assunto: %q", assunto)
	}
	for _, q := range []string{"Compromissos\n- 15:00 · Reunião · Sala 1", "Tarefas\n- 17:00 · Conferir caixa", "Prazos do sistema", "https://app.nitrous.test/agenda"} {
		if !strings.Contains(corpo, q) {
			t.Errorf("corpo sem %q:\n%s", q, corpo)
		}
	}
}
