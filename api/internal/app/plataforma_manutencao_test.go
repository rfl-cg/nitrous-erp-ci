package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/plataforma"
)

// CD-31: a coleta de um minuto vira disponibilidade e a manutenção programada publica (e retira) a faixa no ERP.

func TestManutencaoPublicaFaixaNoERPEDisponibilidade(t *testing.T) {
	h, dono := setupStatus(t)
	outro, _ := h.empresa("Empresa Comum Manutencao")
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `TRUNCATE plataforma_disponibilidade; DELETE FROM plataforma_avisos`); err != nil {
		t.Fatal(err)
	}
	s := h.app.Plataforma

	// o mesmo minuto duas vezes conta uma
	base := s.Now
	t.Cleanup(func() { s.Now = base })
	minuto := relogioFixo(t) // meio-dia: os minutos seguintes nunca viram o mês
	s.Now = func() time.Time { return minuto }
	for range 2 {
		if err := s.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	medidos := func(quer int) {
		t.Helper()
		var ok int
		if err := h.db.Sys.QueryRow(ctx, `SELECT sum(bit_count(medidos))::int FROM plataforma_disponibilidade`).Scan(&ok); err != nil || ok != quer {
			t.Fatalf("minutos: %d, esperado %d %v", ok, quer, err)
		}
	}
	medidos(1)
	// um minuto isolado sem coleta é atraso da rotina; dois ou mais são indisponibilidade
	for _, c := range []struct{ depois, quer int }{{2, 3}, {5, 4}} {
		s.Now = func() time.Time { return minuto.Add(time.Duration(c.depois) * time.Minute) }
		if err := s.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		medidos(c.quer)
	}
	s.Now = base

	var st plataforma.StatusConsole
	r := dono.do("POST", "/v1/plataforma/status/incidentes", map[string]any{"tipo": "manutencao", "titulo": "Atualização do banco", "texto": "O sistema ficará em consulta.",
		"componentes": []string{"sistema"}, "inicio": diaRelogio(2) + "T22:00", "motivo": "janela combinada"})
	expect(t, r, 201)
	r.JSON(&st)
	id := st.Incidentes[0].ID.String()
	rota := "/v1/plataforma/status/incidentes/" + id + "/aviso"
	corpo := map[string]any{"termina_em": diaRelogio(3) + "T02:00", "motivo": "avisar as empresas"}

	expect(t, outro.do("POST", rota, corpo), 404)
	expect(t, dono.do("POST", rota, map[string]any{"termina_em": diaRelogio(2) + "T21:00", "motivo": "avisar as empresas"}), 422)
	expect(t, dono.do("POST", rota, corpo), 200)
	expect(t, dono.do("POST", rota, corpo), 409) // uma faixa por manutenção

	faixa := func() []plataforma.AvisoERP {
		var a []plataforma.AvisoERP
		outro.do("GET", "/v1/avisos-plataforma", nil).JSON(&a)
		return a
	}
	if a := faixa(); len(a) != 1 || a[0].Nivel != "manutencao" || a[0].Titulo != "Atualização do banco" ||
		!strings.HasPrefix(a[0].Texto, "Manutenção programada com início em ") || !strings.HasSuffix(a[0].Texto, "O sistema ficará em consulta.") {
		t.Fatalf("faixa: %+v", a)
	}
	dono.do("GET", "/v1/plataforma/status", nil).JSON(&st)
	if !st.Incidentes[0].AvisoNoERP || len(st.Disponibilidade) != 1 {
		t.Fatalf("console: %+v %+v", st.Incidentes[0], st.Disponibilidade)
	}
	for _, acao := range []string{"status.aviso_publicar", "aviso.criar"} {
		var n int
		if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM plataforma_auditoria WHERE acao = $1 AND motivo = 'avisar as empresas'`, acao).Scan(&n); err != nil || n != 1 {
			t.Fatalf("auditoria %s: %d %v", acao, n, err)
		}
	}

	// a página pública continua desligada por padrão
	if err := s.VerificarStatus(ctx); err != nil {
		t.Fatal(err)
	}
	expect(t, h.anon().do("GET", "/v1/publico/status", nil), 404)

	// encerrar a manutenção retira a faixa
	expect(t, dono.do("POST", "/v1/plataforma/status/incidentes/"+id+"/atualizacoes", map[string]any{"texto": "Manutenção cancelada.", "encerrar": true, "motivo": "não será mais feita"}), 200)
	if a := faixa(); len(a) != 0 {
		t.Fatalf("faixa depois de encerrar: %+v", a)
	}
}
