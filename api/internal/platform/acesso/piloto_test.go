package acesso

import (
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

func TestCalcularJanelaPiloto(t *testing.T) {
	hoje := time.Date(2026, 12, 21, 10, 0, 0, 0, br.Fuso)
	dia := func(n int) time.Time { return br.DiaEmBrasilia(hoje).AddDate(0, 0, -n) }
	desde := func(n int) *time.Time { d := dia(n).Add(9 * time.Hour); return &d }
	casos := []struct {
		nome      string
		dias      []DiaPiloto
		correcoes []time.Time
		desde     *time.Time
		limpos    int
		atingida  bool
		motivo    string
	}{
		{"sem sombra", nil, nil, nil, 0, false, "sombra_recente"},
		{"sombra de hoje não conta o dia parcial", nil, nil, desde(0), 0, false, "sombra_recente"},
		{"sombra desde ontem: nenhum dia inteiro ainda", nil, nil, desde(1), 0, false, "sombra_recente"},
		{"três dias inteiros", nil, nil, desde(4), 3, false, "sombra_recente"},
		{"sete dias fecham", nil, nil, desde(8), 7, true, ""},
		{"divergência inexplicada reinicia", []DiaPiloto{{Dia: dia(3), Divergencias: 2, Inexplicadas: 2}}, nil, desde(30), 2, false, "divergencia_inexplicada"},
		{"explicada não reinicia", []DiaPiloto{{Dia: dia(3), Divergencias: 2, Inexplicadas: 0}}, nil, desde(30), 7, true, ""},
		{"divergência de hoje não pesa (dia aberto)", []DiaPiloto{{Dia: dia(0), Divergencias: 1, Inexplicadas: 1}}, nil, desde(30), 7, true, ""},
		{"correção reinicia a partir do dia seguinte", nil, []time.Time{dia(2).Add(15 * time.Hour)}, desde(30), 1, false, "correcao_registrada"},
		{"correção antiga fora da janela", nil, []time.Time{dia(20)}, desde(30), 7, true, ""},
	}
	for _, c := range casos {
		r := CalcularJanela(c.dias, c.correcoes, c.desde, hoje)
		if r.DiasLimpos != c.limpos || r.Atingida != c.atingida || r.MotivoReinicio != c.motivo {
			t.Errorf("%s: %+v", c.nome, r)
		}
	}
}
