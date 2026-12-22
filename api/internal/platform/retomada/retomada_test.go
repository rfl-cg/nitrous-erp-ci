package retomada

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
)

func TestDono(t *testing.T) {
	u, criador := uuid.New(), uuid.New()
	casos := []struct {
		nome string
		p    authctx.Principal
		want uuid.UUID
	}{
		{"usuário", authctx.Principal{UserID: u, LojasDe: u}, u},
		{"chave de API usa o criador", authctx.Principal{APIKeyID: uuid.New(), LojasDe: criador}, criador},
		{"sem LojasDe cai no usuário", authctx.Principal{UserID: u}, u},
		{"ninguém", authctx.Principal{}, uuid.Nil},
	}
	for _, c := range casos {
		if got := Dono(c.p); got != c.want {
			t.Errorf("%s: %v, esperava %v", c.nome, got, c.want)
		}
	}
}

func TestDonos(t *testing.T) {
	dono, a, b := uuid.New(), uuid.New(), uuid.New()
	casos := []struct {
		nome  string
		equip bool
		esc   []uuid.UUID
		want  []uuid.UUID
	}{
		{"só a própria pessoa", false, nil, []uuid.UUID{dono}},
		{"sem equipe ignora as escolhidas", false, []uuid.UUID{a, b}, []uuid.UUID{dono}},
		{"equipe escolhida", true, []uuid.UUID{a, b}, []uuid.UUID{a, b}},
		{"equipe sem escolhidas (todos)", true, nil, nil},
	}
	for _, c := range casos {
		got := Donos(dono, c.equip, c.esc)
		if len(got) != len(c.want) {
			t.Errorf("%s: %v, esperava %v", c.nome, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: %v, esperava %v", c.nome, got, c.want)
			}
		}
	}
}

func TestPedacosDeSQL(t *testing.T) {
	j := Juncoes("$3::date")
	for _, quer := range []string{
		"JOIN LATERAL", "vendas_config", "retomar_ativo", "$3::date >= rg0.parado", "$3::date >= rg0.vence", "$3::date <= p.validade_ate",
		"'" + SemResposta + "'", "'" + Vencendo + "'", "coalesce(nullif(v.config->>'retomar_dias_sem_resposta', '')::int, 7)",
		"coalesce(nullif(v.config->>'retomar_antecedencia_dias', '')::int, 2)",
	} {
		if !strings.Contains(j, quer) {
			t.Errorf("Juncoes sem %q", quer)
		}
	}
	if strings.Contains(Juncoes("@dia::date"), "$3") || !strings.Contains(Juncoes("@dia::date"), "@dia::date >= rg0.parado") {
		t.Error("Juncoes não usa o «hoje» dado")
	}
	if got := DoVendedor("$4"); got != Vendedor+" = ANY($4)" {
		t.Errorf("DoVendedor = %q", got)
	}
	u := UltimoDiaAviso()
	if !strings.Contains(u, "WHEN '"+Vencendo+"' THEN p.validade_ate") || !strings.Contains(u, "rg.parado + 30") {
		t.Errorf("UltimoDiaAviso = %q", u)
	}
	for _, quer := range []string{"p.etapa = 'orcamento'", "deleted_at IS NULL", "motivo_perda_id IS NULL", "rs.permite_edicao", "rg.motivo IS NOT NULL"} {
		if !strings.Contains(Onde, quer) {
			t.Errorf("Onde sem %q", quer)
		}
	}
}
