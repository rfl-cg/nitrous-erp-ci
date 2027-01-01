package rotas

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// DUP-262: as duas listas (rotas do período e visitas contestadas) recusam as datas e o vendedor do filtro do mesmo jeito, numa
// resposta só e antes de abrir a transação (o Service aqui não tem banco). Os textos são os de antes (regra 11).
func TestFiltroDeRotasEDeVisitasRecusaDatasEVendedor(t *testing.T) {
	const data, vendedor = "Use a data no formato AAAA-MM-DD.", "Vendedor inválido."
	ctx := authctx.With(context.Background(), authctx.Principal{Perms: []string{"*"}})
	casos := []struct {
		nome, de, ate, vend string
		campos              map[string]string
	}{
		{"de inválida, até herdado dela nas rotas", "x", "", "", map[string]string{"de": data}},
		{"até inválida", "2026-11-01", "31/11/2026", "", map[string]string{"ate": data}},
		{"vendedor inválido", "2026-11-01", "2026-11-02", "abc", map[string]string{"vendedor_id": vendedor}},
		{"os três juntos", "x", "y", "z", map[string]string{"de": data, "ate": data, "vendedor_id": vendedor}},
	}
	for _, c := range casos {
		s := &Service{}
		_, errRotas := s.ListarRotas(ctx, FiltroRotas{De: c.de, Ate: c.ate, VendedorID: c.vend})
		_, errVisitas := s.ListarVisitas(ctx, FiltroContestadas{De: c.de, Ate: c.ate, VendedorID: c.vend})
		querRotas, querVisitas := c.campos, c.campos
		if c.ate == "" { // nas rotas o «até» vazio repete o «de»; nas visitas vale hoje
			querRotas = map[string]string{"de": data, "ate": data}
		}
		confereCampos(t, c.nome+" (rotas)", errRotas, querRotas)
		confereCampos(t, c.nome+" (visitas)", errVisitas, querVisitas)
	}
}

func confereCampos(t *testing.T, nome string, err error, quer map[string]string) {
	t.Helper()
	var p *apperr.Error
	if !errors.As(err, &p) {
		t.Errorf("%s: erro %v", nome, err)
		return
	}
	got := map[string]string{}
	for campo, msg := range p.Fields {
		got[campo] = msg
	}
	if !reflect.DeepEqual(got, quer) {
		t.Errorf("%s: campos %v, quer %v", nome, got, quer)
	}
}
