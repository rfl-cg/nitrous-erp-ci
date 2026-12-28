package conversa

import (
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/agenda"
	"nitrous/api/internal/platform/br"
)

func TestRascunhoDeAgenda(t *testing.T) {
	// agoraTeste cai numa segunda-feira; os dias abaixo seguem dela.
	agora := agoraTeste
	dia := func(d time.Time) string { return d.In(br.Fuso).Format("2006-01-02") }
	hoje := diaDe(agora)
	casos := []struct {
		texto, tipo, titulo string
		inicio              string // prefixo esperado
		diaTodo, semQuando  bool
	}{
		{"reunião sexta 15h com Maria", agenda.TipoCompromisso, "Reunião com Maria", dia(proxima(hoje, time.Friday)) + "T15:00", false, false},
		{"amanhã 9h dentista", agenda.TipoCompromisso, "Dentista", dia(hoje.AddDate(0, 0, 1)) + "T09:00", false, false},
		{"sexta almoço com o contador", agenda.TipoCompromisso, "Almoço com o contador", dia(proxima(hoje, time.Friday)), true, false},
		{"tarefa dia 15 conferir estoque", agenda.TipoTarefa, "Conferir estoque", "", true, false},
		{"retorno para Maria amanhã 10h", agenda.TipoRetorno, "Retorno para Maria", dia(hoje.AddDate(0, 0, 1)) + "T10:00", false, false},
		{"comprar café", agenda.TipoCompromisso, "Comprar café", "", false, true},
	}
	for _, c := range casos {
		tipo, cmd := rascunhoDe(c.texto, agora)
		if cmd == nil {
			t.Fatalf("%q: não entendeu", c.texto)
		}
		if tipo != c.tipo || cmd.Titulo != c.titulo || cmd.DiaTodo != c.diaTodo || cmd.SemQuando != c.semQuando || !strings.HasPrefix(cmd.Inicio, c.inicio) {
			t.Errorf("%q: tipo=%s titulo=%q inicio=%q diaTodo=%v semQuando=%v", c.texto, tipo, cmd.Titulo, cmd.Inicio, cmd.DiaTodo, cmd.SemQuando)
		}
	}
	// «dia 15» vira o dia 15 deste mês (ou do próximo, se já passou).
	_, cmd := rascunhoDe("tarefa dia 15 conferir estoque", agora)
	if !strings.HasSuffix(cmd.Inicio, "-15") {
		t.Errorf("dia 15: %q", cmd.Inicio)
	}
	if _, cmd := rascunhoDe("amanhã 9h", agora); cmd != nil {
		t.Errorf("sem o que anotar não é item: %+v", cmd)
	}
}

func proxima(base time.Time, wd time.Weekday) time.Time {
	d := (int(wd) - int(base.Weekday()) + 7) % 7
	if d == 0 {
		d = 7
	}
	return base.AddDate(0, 0, d)
}

func TestClienteCitado(t *testing.T) {
	for titulo, quer := range map[string]string{
		"Reunião com Maria Souza": "Maria Souza",
		"Retorno cliente Zé":      "Zé",
		"Dentista":                "",
		"Almoço com":              "",
	} {
		if got := clienteCitado(titulo); got != quer {
			t.Errorf("%q: %q, esperava %q", titulo, got, quer)
		}
	}
}
