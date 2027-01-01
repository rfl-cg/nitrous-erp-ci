package agenda

import (
	"errors"
	"testing"
	"time"

	"nitrous/api/internal/platform/apperr"
)

func TestOcorrenciaValida(t *testing.T) {
	regra, err := ParseRegra("FREQ=DAILY")
	if err != nil {
		t.Fatal(err)
	}
	// Série diária que começa às 23:30 de Brasília (já é 02:30 do dia seguinte em UTC).
	atual := AgendaItem{Inicio: hora("2026-12-01T23:30:00-03:00")}
	remarcado := hora("2026-12-04T00:30:00-03:00")
	casos := []struct {
		nome    string
		exc     map[string]excecao
		dia     string
		quer    time.Time
		querErr apperr.Kind
	}{
		{nome: "dia inválido", dia: "2026-13-40", querErr: apperr.KindInvalid},
		{nome: "dia vazio", dia: "", querErr: apperr.KindInvalid},
		{nome: "dia em outro formato", dia: "03/12/2026", querErr: apperr.KindInvalid},
		{nome: "antes do início da série", dia: "2026-11-30", querErr: apperr.KindInvalid},
		{nome: "dia certo devolve o início no horário da série", dia: "2026-12-03", quer: hora("2026-12-03T23:30:00-03:00")},
		{nome: "primeiro dia da série", dia: "2026-12-01", quer: atual.Inicio},
		{nome: "virada de mês", dia: "2026-12-31", quer: hora("2026-12-31T23:30:00-03:00")},
		{nome: "virada de ano", dia: "2027-01-01", quer: hora("2027-01-01T23:30:00-03:00")},
		{nome: "dia cancelado", exc: map[string]excecao{"2026-12-02": {Acao: acaoCancelada}}, dia: "2026-12-02", querErr: apperr.KindNotFound},
		{nome: "outro dia cancelado não atrapalha", exc: map[string]excecao{"2026-12-02": {Acao: acaoCancelada}}, dia: "2026-12-03", quer: hora("2026-12-03T23:30:00-03:00")},
		{nome: "alterada sem novo início mantém o da série", exc: map[string]excecao{"2026-12-03": {Acao: acaoAlterada}}, dia: "2026-12-03", quer: hora("2026-12-03T23:30:00-03:00")},
		{nome: "alterada com novo início passando da meia-noite", exc: map[string]excecao{"2026-12-03": {Acao: acaoAlterada, Inicio: &remarcado}}, dia: "2026-12-03", quer: remarcado},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			got, err := ocorrenciaValida(atual, regra, c.exc, c.dia)
			if c.querErr != 0 {
				var ae *apperr.Error
				if !errors.As(err, &ae) || ae.Kind != c.querErr {
					t.Fatalf("erro = %v, quer tipo %v", err, c.querErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("erro inesperado: %v", err)
			}
			if !got.Equal(c.quer) {
				t.Fatalf("início = %s, quer %s", got, c.quer)
			}
		})
	}
}

func TestOcorrenciaValidaForaDaSerie(t *testing.T) {
	semanal, err := ParseRegra("FREQ=WEEKLY;BYDAY=MO")
	if err != nil {
		t.Fatal(err)
	}
	atual := AgendaItem{Inicio: hora("2026-12-07T09:00:00-03:00")}                 // segunda
	if _, err := ocorrenciaValida(atual, semanal, nil, "2026-12-08"); err == nil { // terça
		t.Fatal("terça não é ocorrência de uma série semanal de segunda")
	}
	if got, err := ocorrenciaValida(atual, semanal, nil, "2026-12-14"); err != nil || !got.Equal(hora("2026-12-14T09:00:00-03:00")) {
		t.Fatalf("segunda seguinte: %v, %v", got, err)
	}
	// «Até» encerra a série: depois dele o dia deixa de valer.
	limitada := semanal
	limitada.Ate = "2026-12-14"
	if _, err := ocorrenciaValida(atual, limitada, nil, "2026-12-21"); err == nil {
		t.Fatal("dia depois do «até» não vale")
	}
}

func TestNaOcorrencia(t *testing.T) {
	titulo := "Conferir caixa (remarcada)"
	conc := hora("2026-12-03T10:00:00-03:00")
	serie := AgendaItem{
		ID: "abc", Tipo: TipoTarefa, Titulo: "Conferir caixa", Inicio: hora("2026-12-01T23:30:00-03:00"),
		Ocorrencia: "", Dia: "2026-12-01", Atrasado: true, Resultado: "da série",
	}
	fim := hora("2026-12-04T00:30:00-03:00")
	o := ocorr{Dia: "2026-12-03", Inicio: hora("2026-12-03T23:30:00-03:00"), Fim: &fim, Titulo: &titulo, Resultado: "ok"}

	t.Run("troca ocorrência, início, fim e dia (virada para o dia seguinte em UTC)", func(t *testing.T) {
		agora := hora("2026-12-03T22:00:00-03:00") // antes do início: não atrasa
		got := serie.naOcorrencia(o, "2026-12-03", agora)
		if got.Ocorrencia != "2026-12-03" || !got.Inicio.Equal(o.Inicio) || got.Fim == nil || !got.Fim.Equal(fim) {
			t.Fatalf("ocorrência/início/fim: %+v", got)
		}
		if got.Dia != "2026-12-03" {
			t.Errorf("Dia = %s, quer 2026-12-03 (Brasília, não UTC)", got.Dia)
		}
		if got.Titulo != titulo || got.Resultado != "ok" || got.Link != "/agenda?item=abc&ocorrencia=2026-12-03" {
			t.Errorf("título/resultado/link: %q %q %q", got.Titulo, got.Resultado, got.Link)
		}
		if got.Concluido || got.Atrasado {
			t.Errorf("em aberto e no prazo: concluído=%v atrasado=%v", got.Concluido, got.Atrasado)
		}
	})
	t.Run("recalcula o atraso com o relógio recebido", func(t *testing.T) {
		agora := hora("2026-12-04T00:31:00-03:00") // 1 minuto depois do fim, já no dia seguinte
		if got := serie.naOcorrencia(o, "2026-12-04", agora); !got.Atrasado {
			t.Error("passou do fim: deveria estar atrasada")
		}
	})
	t.Run("ocorrência concluída não atrasa", func(t *testing.T) {
		oc := o
		oc.ConcluidoEm = &conc
		got := serie.naOcorrencia(oc, "2026-12-10", hora("2026-12-10T12:00:00-03:00"))
		if !got.Concluido || got.ConcluidoEm == nil || got.Atrasado {
			t.Errorf("concluído=%v atrasado=%v", got.Concluido, got.Atrasado)
		}
	})
	t.Run("item ocupado (privado de outra pessoa) não revela título, resultado nem link", func(t *testing.T) {
		oc := serie
		oc.Ocupado, oc.Titulo, oc.Link = true, "Ocupado", ""
		got := oc.naOcorrencia(o, "2026-12-03", hora("2026-12-03T22:00:00-03:00"))
		if got.Titulo != "Ocupado" || got.Resultado != "da série" || got.Link != "" {
			t.Errorf("vazou: %q %q %q", got.Titulo, got.Resultado, got.Link)
		}
		if got.Ocorrencia != "2026-12-03" || !got.Inicio.Equal(o.Inicio) {
			t.Errorf("a troca de ocorrência continua: %+v", got)
		}
	})
}
