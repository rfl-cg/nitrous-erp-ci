package acesso

import (
	"strings"
	"testing"
	"time"
)

// PERM-21: a matriz do contexto por grupo (canal, rede desconhecida, limite do horário) e o dono nunca cortado.
func TestAcessoPERM21DecidirContexto(t *testing.T) {
	br := time.FixedZone("BRT", -3*3600)
	// segunda-feira 2026-12-14: grade aberta só das 08:00 às 17:59 (faixas 16 a 35) de segunda
	g := []byte(strings.Repeat("0", totalGrade))
	for f := 16; f < 36; f++ {
		g[1*faixasGrade+f] = '1'
	}
	grade := string(g)
	redes, inv := ParseRedes([]string{"200.10.10.0/24", "192.168.1.7"})
	if len(inv) != 0 || len(redes) != 2 {
		t.Fatalf("redes: %v %v", redes, inv)
	}
	seg := func(h, m int) time.Time { return time.Date(2026, 12, 14, h, m, 0, 0, br) }
	casos := []struct {
		nome  string
		g     []ContextoGrupo
		r     Requisicao
		dono  bool
		negar string
	}{
		{"sem contexto", nil, Requisicao{Quando: seg(3, 0), IP: "1.2.3.4", Canal: CanalMCP}, false, ""},
		{"grupo vazio", []ContextoGrupo{{}}, Requisicao{Quando: seg(3, 0), Canal: CanalWeb}, false, ""},
		{"dentro do horário", []ContextoGrupo{{Grade: grade}}, Requisicao{Quando: seg(8, 0), Canal: CanalWeb}, false, ""},
		{"último minuto dentro", []ContextoGrupo{{Grade: grade}}, Requisicao{Quando: seg(17, 59), Canal: CanalWeb}, false, ""},
		{"primeiro minuto fora", []ContextoGrupo{{Grade: grade}}, Requisicao{Quando: seg(18, 0), Canal: CanalWeb}, false, ContextoHorario},
		{"um minuto antes", []ContextoGrupo{{Grade: grade}}, Requisicao{Quando: seg(7, 59), Canal: CanalWeb}, false, ContextoHorario},
		{"domingo fora", []ContextoGrupo{{Grade: grade}}, Requisicao{Quando: seg(10, 0).AddDate(0, 0, -1), Canal: CanalWeb}, false, ContextoHorario},
		{"grade inválida nega", []ContextoGrupo{{Grade: "101"}}, Requisicao{Quando: seg(10, 0), Canal: CanalWeb}, false, ContextoHorario},
		{"rede conhecida", []ContextoGrupo{{SoRedesConhecidas: true}}, Requisicao{Quando: seg(10, 0), IP: "200.10.10.55", Canal: CanalWeb}, false, ""},
		{"IP solto conhecido", []ContextoGrupo{{SoRedesConhecidas: true}}, Requisicao{Quando: seg(10, 0), IP: "192.168.1.7:5555", Canal: CanalWeb}, false, ""},
		{"rede desconhecida", []ContextoGrupo{{SoRedesConhecidas: true}}, Requisicao{Quando: seg(10, 0), IP: "8.8.8.8", Canal: CanalWeb}, false, ContextoRede},
		{"IP ausente com rede exigida", []ContextoGrupo{{SoRedesConhecidas: true}}, Requisicao{Quando: seg(10, 0), Canal: CanalWeb}, false, ContextoRede},
		{"mcp negado", []ContextoGrupo{{NegaCanais: []string{CanalMCP}}}, Requisicao{Quando: seg(10, 0), Canal: CanalMCP}, false, ContextoCanal},
		{"web livre quando só mcp é negado", []ContextoGrupo{{NegaCanais: []string{CanalMCP}}}, Requisicao{Quando: seg(10, 0), Canal: CanalWeb}, false, ""},
		{"o mais restritivo vence", []ContextoGrupo{{}, {NegaCanais: []string{CanalMCP}}}, Requisicao{Quando: seg(10, 0), Canal: CanalMCP}, false, ContextoCanal},
		{"dono nunca é cortado", []ContextoGrupo{{Grade: grade, SoRedesConhecidas: true, NegaCanais: []string{CanalMCP}}}, Requisicao{Quando: seg(3, 0), IP: "8.8.8.8", Canal: CanalMCP}, true, ""},
	}
	for _, c := range casos {
		d := DecidirContexto(c.g, redes, c.r, c.dono)
		if c.negar == "" && d.Negado || c.negar != "" && (!d.Negado || d.Codigo != c.negar) {
			t.Errorf("%s: esperava %q, veio %+v", c.nome, c.negar, d)
		}
		if d.Negado && d.Texto == "" {
			t.Errorf("%s: a recusa precisa de texto", c.nome)
		}
	}
	if _, inv := ParseRedes([]string{"não-é-ip", "10.0.0.0/8"}); len(inv) != 1 {
		t.Errorf("deveria apontar o texto inválido: %v", inv)
	}
}
