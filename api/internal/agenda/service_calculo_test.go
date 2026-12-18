package agenda

import (
	"nitrous/api/internal/platform/num"

	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/br"
)

// uuidFixo devolve um id determinístico (sem sorteio) para comparar ponteiros nos testes.
func uuidFixo(n byte) uuid.UUID { return uuid.UUID{15: n} }

func TestCalculaAtraso(t *testing.T) {
	// 23:30 de Brasília de 10/12 já é 02:30 de 11/12 em UTC; 00:30 de 11/12 em Brasília é 03:30 UTC.
	noite := time.Date(2026, 12, 10, 23, 30, 0, 0, br.Fuso)
	madrugada := time.Date(2026, 12, 11, 0, 30, 0, 0, br.Fuso)
	fim := hora("2026-12-11T00:30:00-03:00")
	meiaNoite := time.Date(2026, 12, 10, 0, 0, 0, 0, br.Fuso)

	casos := []struct {
		nome  string
		it    AgendaItem
		hoje  string
		agora time.Time
		quer  bool
	}{
		{"tarefa por hora, depois do início sem fim", AgendaItem{Tipo: TipoTarefa, Inicio: noite, Dia: "2026-12-10"}, "2026-12-10", noite.Add(time.Minute), true},
		{"tarefa por hora, exatamente no início não atrasa", AgendaItem{Tipo: TipoTarefa, Inicio: noite, Dia: "2026-12-10"}, "2026-12-10", noite, false},
		{"tarefa por hora, antes do início", AgendaItem{Tipo: TipoTarefa, Inicio: noite, Dia: "2026-12-10"}, "2026-12-10", noite.Add(-time.Minute), false},
		{"o fim vale mais que o início: início passou, fim não", AgendaItem{Tipo: TipoTarefa, Inicio: noite, Fim: &fim, Dia: "2026-12-10"}, "2026-12-10", madrugada.Add(-time.Minute), false},
		{"o fim passou (virou o dia)", AgendaItem{Tipo: TipoTarefa, Inicio: noite, Fim: &fim, Dia: "2026-12-10"}, "2026-12-11", madrugada.Add(time.Minute), true},
		{"retorno por hora também atrasa", AgendaItem{Tipo: TipoRetorno, Inicio: noite, Dia: "2026-12-10"}, "2026-12-11", madrugada, true},
		{"retorno em aberto e no prazo", AgendaItem{Tipo: TipoRetorno, Inicio: madrugada, Dia: "2026-12-11"}, "2026-12-10", noite, false},
		{"dia todo: hoje não atrasa", AgendaItem{Tipo: TipoTarefa, DiaTodo: true, Inicio: meiaNoite, Dia: "2026-12-10"}, "2026-12-10", noite, false},
		{"dia todo: ontem atrasa só quando vira o dia de Brasília", AgendaItem{Tipo: TipoTarefa, DiaTodo: true, Inicio: meiaNoite, Dia: "2026-12-10"}, "2026-12-11", madrugada, true},
		{"dia todo: amanhã não atrasa", AgendaItem{Tipo: TipoRetorno, DiaTodo: true, Inicio: madrugada, Dia: "2026-12-11"}, "2026-12-10", noite, false},
		{"dia todo: virada de mês", AgendaItem{Tipo: TipoTarefa, DiaTodo: true, Dia: "2026-11-30"}, "2026-12-01", noite, true},
		{"dia todo: virada de ano", AgendaItem{Tipo: TipoTarefa, DiaTodo: true, Dia: "2026-12-31"}, "2027-01-01", noite, true},
		{"dia todo ignora a hora do relógio", AgendaItem{Tipo: TipoTarefa, DiaTodo: true, Dia: "2026-12-10"}, "2026-12-10", noite.AddDate(0, 0, 5), false},
		{"concluída nunca atrasa", AgendaItem{Tipo: TipoTarefa, Concluido: true, Inicio: noite, Dia: "2026-12-10"}, "2026-12-11", madrugada, false},
		{"concluída de dia todo nunca atrasa", AgendaItem{Tipo: TipoRetorno, Concluido: true, DiaTodo: true, Dia: "2026-12-01"}, "2026-12-11", madrugada, false},
		{"compromisso nunca atrasa", AgendaItem{Tipo: TipoCompromisso, Inicio: noite, Dia: "2026-12-10"}, "2026-12-11", madrugada, false},
		{"lembrete nunca atrasa", AgendaItem{Tipo: TipoLembrete, Inicio: noite, Dia: "2026-12-10"}, "2026-12-11", madrugada, false},
		{"item do sistema (tipo livre) nunca atrasa", AgendaItem{Tipo: "vencimento_receber", Inicio: noite, Dia: "2026-12-10"}, "2026-12-11", madrugada, false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			it := c.it
			it.Atrasado = !c.quer // sempre recalcula, mesmo que o valor antigo estivesse certo ou errado
			calculaAtraso(&it, c.hoje, c.agora)
			if it.Atrasado != c.quer {
				t.Fatalf("Atrasado = %v, quer %v", it.Atrasado, c.quer)
			}
		})
	}
}

func TestMesclaAlteracao(t *testing.T) {
	inicio := hora("2026-12-10T23:30:00-03:00")
	fim := hora("2026-12-11T00:30:00-03:00") // 1 h de duração, cruzando a meia-noite
	loja := num.Ptr(uuidFixo(1))
	pessoa := num.Ptr(uuidFixo(2))
	atual := AgendaItem{
		Tipo: TipoCompromisso, Titulo: "Reunião", Descricao: "pauta", Local: "Sala 1", Inicio: inicio, Fim: &fim,
		LojaID: loja, Visibilidade: "equipe", PessoaID: pessoa, OrigemTipo: "pedido", OrigemID: num.Ptr(uuidFixo(3)),
	}

	t.Run("alteração vazia mantém tudo e não reagenda", func(t *testing.T) {
		e, reag := mesclaAlteracao(atual, AgendaItemAlteracao{})
		if reag {
			t.Error("reagendou sem mudar horário")
		}
		if e.Tipo != atual.Tipo || e.Titulo != "Reunião" || e.Descricao != "pauta" || e.Local != "Sala 1" || !e.Inicio.Equal(inicio) ||
			e.Fim == nil || !e.Fim.Equal(fim) || e.DiaTodo || e.LojaID != loja || e.Visibilidade != "equipe" || e.PessoaID != pessoa ||
			e.OrigemTipo != "pedido" || e.OrigemID != atual.OrigemID {
			t.Errorf("mudou algo: %+v", e)
		}
	})
	t.Run("só os textos: não reagenda", func(t *testing.T) {
		e, reag := mesclaAlteracao(atual, AgendaItemAlteracao{Titulo: num.Ptr("Nova"), Descricao: num.Ptr(""), Local: num.Ptr("Sala 2"), Visibilidade: num.Ptr("privado")})
		if reag {
			t.Error("trocar texto não reagenda")
		}
		if e.Titulo != "Nova" || e.Descricao != "" || e.Local != "Sala 2" || e.Visibilidade != "privado" || !e.Inicio.Equal(inicio) {
			t.Errorf("%+v", e)
		}
	})
	t.Run("loja e pessoa só mudam quando vieram", func(t *testing.T) {
		nova := num.Ptr(uuidFixo(9))
		e, reag := mesclaAlteracao(atual, AgendaItemAlteracao{LojaID: nova, PessoaID: nova})
		if reag || e.LojaID != nova || e.PessoaID != nova {
			t.Errorf("reag=%v loja=%v pessoa=%v", reag, e.LojaID, e.PessoaID)
		}
	})
	t.Run("novo início sozinho mantém a duração (atravessando a meia-noite)", func(t *testing.T) {
		novo := hora("2026-12-31T23:30:00-03:00")
		e, reag := mesclaAlteracao(atual, AgendaItemAlteracao{Inicio: &novo})
		if !reag || !e.Inicio.Equal(novo) {
			t.Fatalf("reag=%v início=%s", reag, e.Inicio)
		}
		if e.Fim == nil || !e.Fim.Equal(hora("2027-01-01T00:30:00-03:00")) {
			t.Errorf("fim = %v, quer 2027-01-01 00:30 (1 h depois)", e.Fim)
		}
		if atual.Fim == nil || !atual.Fim.Equal(fim) {
			t.Error("o item atual foi mexido")
		}
	})
	t.Run("novo início com fim: o fim informado vale", func(t *testing.T) {
		novo := hora("2026-12-12T09:00:00-03:00")
		f := hora("2026-12-12T09:15:00-03:00")
		e, reag := mesclaAlteracao(atual, AgendaItemAlteracao{Inicio: &novo, Fim: &f})
		if !reag || !e.Fim.Equal(f) {
			t.Errorf("reag=%v fim=%v", reag, e.Fim)
		}
	})
	t.Run("novo início com sem_fim remove o fim", func(t *testing.T) {
		novo := hora("2026-12-12T09:00:00-03:00")
		e, reag := mesclaAlteracao(atual, AgendaItemAlteracao{Inicio: &novo, SemFim: true})
		if !reag || e.Fim != nil {
			t.Errorf("reag=%v fim=%v", reag, e.Fim)
		}
	})
	t.Run("novo início num item sem fim continua sem fim", func(t *testing.T) {
		sem := atual
		sem.Fim = nil
		novo := hora("2026-12-12T09:00:00-03:00")
		e, _ := mesclaAlteracao(sem, AgendaItemAlteracao{Inicio: &novo})
		if e.Fim != nil {
			t.Errorf("fim = %v", e.Fim)
		}
	})
	t.Run("só o fim reagenda", func(t *testing.T) {
		f := hora("2026-12-11T01:00:00-03:00")
		e, reag := mesclaAlteracao(atual, AgendaItemAlteracao{Fim: &f})
		if !reag || !e.Fim.Equal(f) || !e.Inicio.Equal(inicio) {
			t.Errorf("reag=%v %+v", reag, e)
		}
	})
	t.Run("sem_fim sozinho reagenda", func(t *testing.T) {
		e, reag := mesclaAlteracao(atual, AgendaItemAlteracao{SemFim: true})
		if !reag || e.Fim != nil {
			t.Errorf("reag=%v fim=%v", reag, e.Fim)
		}
	})
	t.Run("dia_todo reagenda, inclusive ao desligar", func(t *testing.T) {
		e, reag := mesclaAlteracao(atual, AgendaItemAlteracao{DiaTodo: num.Ptr(true)})
		if !reag || !e.DiaTodo {
			t.Errorf("ligar: reag=%v dia_todo=%v", reag, e.DiaTodo)
		}
		todo := atual
		todo.DiaTodo = true
		e, reag = mesclaAlteracao(todo, AgendaItemAlteracao{DiaTodo: num.Ptr(false)})
		if !reag || e.DiaTodo {
			t.Errorf("desligar: reag=%v dia_todo=%v", reag, e.DiaTodo)
		}
	})
}
