package marketing

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

func ptrID() uuid.UUID { return uuid.MustParse("00000000-0000-0000-0000-0000000000aa") }

func brasilia(a, m, d, h, min int) time.Time {
	return time.Date(a, time.Month(m), d, h, min, 0, 0, br.Local())
}

// O gatilho vale no dia de Brasília: às 22h30 do dia 18 em Brasília já é dia 19 em UTC, e o aniversário do dia 18 não pode pular.
func TestJanelaDeUsaODiaDeBrasilia(t *testing.T) {
	w := janelaDe(brasilia(2026, 12, 18, 22, 30), nil)
	if w.Hoje != "2026-12-18" || w.Mes != 12 || w.Dia != 18 || w.Ini != "2026-12-15" || w.Bissexto {
		t.Fatalf("janela às 22h30 de Brasília: %+v", w)
	}
	if w = janelaDe(brasilia(2026, 12, 18, 0, 5), nil); w.Hoje != "2026-12-18" {
		t.Fatalf("janela às 00h05 de Brasília (ainda dia 17 em UTC): %+v", w)
	}
}

// Quem nasceu em 29/02 faz aniversário em 28/02 nos anos que não são bissextos (e em 29/02 nos que são).
func TestJanelaDeAniversarioDe29DeFevereiro(t *testing.T) {
	for _, c := range []struct {
		dia      time.Time
		bissexto bool
	}{
		{brasilia(2027, 2, 28, 12, 0), true},
		{brasilia(2028, 2, 28, 12, 0), false}, // 2028 é bissexto: o aniversário é no dia 29
		{brasilia(2028, 2, 29, 12, 0), false},
		{brasilia(2100, 2, 28, 12, 0), true}, // século que não é múltiplo de 400
		{brasilia(2000, 2, 28, 12, 0), false},
		{brasilia(2027, 3, 1, 12, 0), false},
		{brasilia(2027, 1, 28, 12, 0), false},
	} {
		if w := janelaDe(c.dia, nil); w.Bissexto != c.bissexto {
			t.Errorf("%s: Bissexto=%v, esperava %v", c.dia.Format("2006-01-02"), w.Bissexto, c.bissexto)
		}
	}
}

// Ligar a jornada não manda nada sobre o passado, e a rotina só recupera o que perdeu nos últimos dias.
func TestJanelaDeIniNaoVaiAntesDaAtivacao(t *testing.T) {
	agora := brasilia(2026, 12, 18, 10, 0)
	for _, c := range []struct {
		ativada *time.Time
		ini     string
	}{
		{nil, "2026-12-15"},
		{num.Ptr(brasilia(2026, 12, 1, 9, 0)), "2026-12-15"},    // ativada faz tempo: vale a tolerância
		{num.Ptr(brasilia(2026, 12, 17, 10, 0)), "2026-12-17"},  // ativada ontem: nada de antes
		{num.Ptr(brasilia(2026, 12, 17, 23, 30)), "2026-12-17"}, // 23h30 em Brasília já é dia 18 em UTC: vale o dia de Brasília
		{num.Ptr(brasilia(2026, 12, 18, 9, 0)), "2026-12-18"},
	} {
		if w := janelaDe(agora, c.ativada); w.Ini != c.ini {
			t.Errorf("ativada em %v: Ini=%s, esperava %s", c.ativada, w.Ini, c.ini)
		}
	}
}

// Cada $n da consulta é usado e há um argumento para cada $n (o Postgres recusa o parâmetro reservado e não usado: 42P18).
func TestConsultaGatilhoParametrosBatem(t *testing.T) {
	w := janelaDe(brasilia(2026, 12, 18, 6, 0), nil)
	usado := regexp.MustCompile(`\$(\d+)`)
	for _, c := range []struct {
		gatilho string
		dias    int
		contem  []string
	}{
		{gatilhoAniversario, 0, []string{"extract(month FROM c.data_nascimento)", "mk_jornada_disparos"}},
		{gatilhoPosVenda, 7, []string{"'pedido:'||p.id::text", "p.data_venda + ", "s.lanca_financeiro"}},
		{gatilhoReativacao, 30, []string{"max(p.data_venda)", "'ultima:'||u.ultima::text", "make_interval(days=>"}},
	} {
		t.Run(c.gatilho, func(t *testing.T) {
			q, args := consultaGatilho(regraJornada{ID: "00000000-0000-0000-0000-000000000001", Gatilho: c.gatilho, Dias: c.dias, SilencioDias: 7}, w, brasilia(2026, 12, 18, 6, 0))
			vistos := map[int]bool{}
			maior := 0
			for _, m := range usado.FindAllStringSubmatch(q, -1) {
				n, _ := strconv.Atoi(m[1])
				vistos[n] = true
				maior = max(maior, n)
			}
			if maior != len(args) {
				t.Fatalf("%d argumentos para o maior $%d", len(args), maior)
			}
			for n := 1; n <= maior; n++ {
				if !vistos[n] {
					t.Errorf("$%d reservado e não usado", n)
				}
			}
			for _, trecho := range c.contem {
				if !strings.Contains(q, trecho) {
					t.Errorf("a consulta de %s deveria conter %q", c.gatilho, trecho)
				}
			}
			if !strings.Contains(q, "base.consentiu") || !strings.Contains(q, "base.bloqueado") {
				t.Error("a consulta precisa devolver o consentimento e o bloqueio para o MK julgar (Service.elegiveis)")
			}
		})
	}
}

func TestValidarJornada(t *testing.T) {
	ok := SalvarJornadaMarketing{Nome: "  Parabéns ", Gatilho: gatilhoAniversario, CampanhaModeloID: ptrID(), SilencioDias: 7}
	if err := validarJornada(&ok); err != nil || ok.Nome != "Parabéns" {
		t.Fatalf("aniversário válido: %v %q", err, ok.Nome)
	}
	for nome, in := range map[string]SalvarJornadaMarketing{
		"aniversário com dias":     {Nome: "x", Gatilho: gatilhoAniversario, Dias: 3, CampanhaModeloID: ptrID()},
		"pós-venda sem dias":       {Nome: "x", Gatilho: gatilhoPosVenda, CampanhaModeloID: ptrID()},
		"reativação com 4000 dias": {Nome: "x", Gatilho: gatilhoReativacao, Dias: 4000, CampanhaModeloID: ptrID()},
		"gatilho inexistente":      {Nome: "x", Gatilho: "carrinho", Dias: 1, CampanhaModeloID: ptrID()},
		"sem nome":                 {Nome: "  ", Gatilho: gatilhoPosVenda, Dias: 1, CampanhaModeloID: ptrID()},
		"sem modelo":               {Nome: "x", Gatilho: gatilhoPosVenda, Dias: 1},
		"silêncio demais":          {Nome: "x", Gatilho: gatilhoPosVenda, Dias: 1, CampanhaModeloID: ptrID(), SilencioDias: 366},
	} {
		if err := validarJornada(&in); err == nil {
			t.Errorf("%s deveria ser recusada", nome)
		}
	}
}
