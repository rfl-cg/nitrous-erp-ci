package pacote

import (
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/texto"
)

func TestAgendaDoEnvioAutomatico(t *testing.T) {
	dia := func(y int, m time.Month, d, h, mi int) time.Time { return time.Date(y, m, d, h, mi, 0, 0, brt) }
	col := func(y int, m time.Month) *time.Time { u := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC); return &u } // coluna date lida como UTC

	// antes das 8h do dia 5: ainda não venceu; o próximo é o de novembro, com as notas de outubro
	if _, sim := vencido(5, nil, dia(2026, 11, 5, 7, 59)); sim {
		t.Error("venceu antes da hora")
	}
	if p := proximoEnvio(5, nil, dia(2026, 11, 2, 12, 0)); p.Data != "2026-11-05" || p.Mes != "2026-10" {
		t.Errorf("próximo antes do dia: %+v", p)
	}
	// às 8h do dia 5, vence o mês anterior (dezembro → novembro, janeiro → dezembro)
	if m, sim := vencido(5, nil, dia(2026, 11, 5, 8, 0)); !sim || m.Format("2006-01") != "2026-10" {
		t.Errorf("às 8h: %v %v", m, sim)
	}
	if m, sim := vencido(5, col(2026, 11), dia(2027, 1, 5, 8, 0)); !sim || m.Format("2006-01") != "2026-12" {
		t.Errorf("virada do ano: %v %v", m, sim)
	}
	// já tratado: não vence de novo no mês, e o próximo é o do mês seguinte
	if _, sim := vencido(5, col(2026, 10), dia(2026, 11, 20, 9, 0)); sim {
		t.Error("repetiu o mês tratado")
	}
	if p := proximoEnvio(5, col(2026, 10), dia(2026, 11, 20, 9, 0)); p.Data != "2026-12-05" || p.Mes != "2026-11" || p.MesNome != "novembro de 2026" {
		t.Errorf("próximo depois do envio: %+v", p)
	}
	// recuperação: a API ficou parada no dia 5 e voltou no dia 9
	if m, sim := vencido(5, col(2026, 9), dia(2026, 11, 9, 10, 0)); !sim || m.Format("2006-01") != "2026-10" {
		t.Errorf("recuperação: %v %v", m, sim)
	}
}

func TestEmailValidoDoContador(t *testing.T) {
	for _, ok := range []string{"contador@escritorio.com.br", "a.b+c@x.nitrous.test"} {
		if v := texto.EmailValido(strings.TrimSpace(ok)); !v {
			t.Errorf("%s deveria valer", ok)
		}
	}
	for _, ruim := range []string{"", "contador@escritorio", "contador", "Nome <a@b.com>", "a@b.com, c@d.com", "a@.com"} {
		if v := texto.EmailValido(strings.TrimSpace(ruim)); v {
			t.Errorf("%q não deveria valer", ruim)
		}
	}
}
