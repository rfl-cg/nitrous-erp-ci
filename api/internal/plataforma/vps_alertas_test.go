package plataforma

// TEST-125: alertas da VPS, cache do vencimento do TLS e ações do console sobre uma empresa. Sem banco e sem rede.

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

func TestAlertasDaVPS(t *testing.T) {
	amostra := func(disco, mem int64) AmostraVPS {
		return AmostraVPS{Disponivel: true, DiscoUsado: disco, DiscoTotal: 1000, MemUsada: mem, MemTotal: 1000}
	}
	vence := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	venc := func(dias int) []Vencimento { return []Vencimento{{Titulo: "Domínio", Vence: &vence, Dias: &dias}} }
	um := func(nivel, titulo, detalhe string) []Alerta {
		return []Alerta{{Nivel: nivel, Area: "vps", Titulo: titulo, Detalhe: detalhe}}
	}
	for _, c := range []struct {
		nome string
		v    VPS
		quer []Alerta
	}{
		{"nada a avisar", VPS{Agora: amostra(849, 919)}, nil},
		{"sem medida não avisa", VPS{Agora: AmostraVPS{DiscoUsado: 99, DiscoTotal: 100, MemUsada: 99, MemTotal: 100}}, nil},
		{"totais zerados", VPS{Agora: AmostraVPS{Disponivel: true}}, nil},
		{"disco em 85%", VPS{Agora: amostra(850, 0)}, um("atencao", "Disco acima de 85%", "85% usado.")},
		{"disco em 94%", VPS{Agora: amostra(940, 0)}, um("atencao", "Disco acima de 85%", "94% usado.")},
		{"disco em 95%", VPS{Agora: amostra(950, 0)}, um("critico", "Disco quase cheio", "95% usado: a VPS pode deixar de salvar dados.")},
		{"memória em 92%", VPS{Agora: amostra(0, 920)}, um("atencao", "Memória no limite", "92% usada.")},
		{"contêiner parado", VPS{Conteineres: []Conteiner{{Nome: "api", Saudavel: "critico", Situacao: "Exited (1)"}, {Nome: "web", Saudavel: "ok"}}},
			um("critico", "Contêiner parado: api", "Exited (1)")},
		{"contêiner com problema", VPS{Conteineres: []Conteiner{{Nome: "db", Saudavel: "atencao", Situacao: "Restarting"}}},
			um("atencao", "Contêiner com problema: db", "Restarting")},
		{"sem data informada", VPS{Vencimentos: []Vencimento{{Titulo: "Domínio"}}}, nil},
		{"vencido", VPS{Vencimentos: venc(-1)}, um("critico", "Domínio vencido", "venceu em "+br.DataBRDe(vence))},
		{"vence em 30 dias", VPS{Vencimentos: venc(30)}, []Alerta{{Nivel: "atencao", Area: "vps", Titulo: "Domínio vence em 30 dias", Chave: "Domínio vence em 30 dias", Detalhe: "vence em " + br.DataBRDe(vence)}}},
		{"vence em 31 dias", VPS{Vencimentos: venc(31)}, nil},
	} {
		if got := (&Service{}).alertasVPS(c.v); !reflect.DeepEqual(got, c.quer) {
			t.Errorf("%s: %+v, quer %+v", c.nome, got, c.quer)
		}
	}
}

func TestAlertaVPSConcordaOSingular(t *testing.T) {
	vence := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	for dias, quer := range map[int]string{0: "Domínio vence em 0 dias", 1: "Domínio vence em 1 dia", 2: "Domínio vence em 2 dias"} {
		got := (&Service{}).alertasVPS(VPS{Vencimentos: []Vencimento{{Titulo: "Domínio", Vence: &vence, Dias: &dias}}})
		if len(got) != 1 || got[0].Titulo != quer {
			t.Errorf("%d: %+v, quer %q", dias, got, quer)
		}
	}
}

func TestDiasAteNegativoAssimQuePassaOInstante(t *testing.T) {
	agora := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		falta time.Duration
		quer  int
	}{
		{48 * time.Hour, 2}, {25 * time.Hour, 1}, {24 * time.Hour, 1}, {23 * time.Hour, 0}, {time.Second, 0}, {0, 0},
		{-time.Second, -1}, {-23 * time.Hour, -1}, {-25 * time.Hour, -2}, {-49 * time.Hour, -3},
	} {
		if got := diasAte(agora.Add(c.falta), agora); got != c.quer {
			t.Errorf("faltando %v: %d, quer %d", c.falta, got, c.quer)
		}
	}
}

// A data informada vence às 23:59 do dia (Brasília): daí em diante é vencida e crítica, também nas primeiras 24 horas.
func TestAlertaVPSVencidoNasPrimeiras24Horas(t *testing.T) {
	for _, c := range []struct {
		agora         time.Time
		nivel, titulo string
	}{
		{time.Date(2026, 12, 14, 23, 58, 0, 0, br.Local()), "atencao", "VPS (hospedagem) vence em 0 dias"},
		{time.Date(2026, 12, 15, 0, 0, 0, 0, br.Local()), "critico", "VPS (hospedagem) vencido"},
		{time.Date(2026, 12, 15, 10, 0, 0, 0, br.Local()), "critico", "VPS (hospedagem) vencido"},
		{time.Date(2026, 12, 16, 10, 0, 0, 0, br.Local()), "critico", "VPS (hospedagem) vencido"},
	} {
		s := &Service{Now: func() time.Time { return c.agora }}
		got := s.alertasVPS(VPS{Vencimentos: s.vencimentos(t.Context(), map[string]string{"vps_vence_em": "2026-12-14"})})
		if len(got) != 1 || got[0].Nivel != c.nivel || got[0].Titulo != c.titulo {
			t.Errorf("%v: %+v, quer %s %q", c.agora, got, c.nivel, c.titulo)
		}
	}
}

// Só o cache é testado: o caminho sem cache abre uma conexão de rede.
func TestVencimentoTLSUsaOCache(t *testing.T) {
	tlsCache.mu.Lock()
	antes, em := tlsCache.v, tlsCache.em
	ate := time.Date(2027, 1, 2, 3, 0, 0, 0, time.UTC)
	tlsCache.v, tlsCache.em = map[string]time.Time{"bom.nitrous.test": ate, "falhou.nitrous.test": {}}, time.Now()
	tlsCache.mu.Unlock()
	t.Cleanup(func() {
		tlsCache.mu.Lock()
		defer tlsCache.mu.Unlock()
		tlsCache.v, tlsCache.em = antes, em
	})
	if got, ok := vencimentoTLS("bom.nitrous.test"); !ok || !got.Equal(ate) {
		t.Errorf("data guardada: %v %v", got, ok)
	}
	if got, ok := vencimentoTLS("falhou.nitrous.test"); ok || !got.IsZero() {
		t.Errorf("a falha guardada continua falha: %v %v", got, ok)
	}
}

// O que a tela oferece tem de ser o que AplicarAcao aceita: estender só em teste, suspender só em teste ou ativa, reativar só suspensa.
func TestAcoesPossiveisPorSituacaoDaEmpresa(t *testing.T) {
	for situacao, quer := range map[string]string{
		"teste":     "estender_teste,ativar,mudar_plano,reenviar_convite,suspender",
		"ativa":     "mudar_plano,reenviar_convite,suspender",
		"suspensa":  "mudar_plano,reenviar_convite,reativar",
		"cancelada": "mudar_plano,reenviar_convite",
		"":          "mudar_plano,reenviar_convite",
	} {
		if got := strings.Join(acoesPossiveis(situacao), ","); got != quer {
			t.Errorf("%q: %s, quer %s", situacao, got, quer)
		}
	}
}

func TestResumoDiarioDizVencidoEmVezDeDiasNegativos(t *testing.T) {
	item := func(titulo string, dias int) Vencimento { return Vencimento{Titulo: titulo, Dias: &dias} }
	got := linhasVencimento([]Vencimento{item("A", -1), item("B", 0), item("C", 1), item("D", 30), item("E", 31), {Titulo: "F"}})
	quer := []string{"A vencido", "B em 0 dias", "C em 1 dia", "D em 30 dias"}
	if !reflect.DeepEqual(got, quer) {
		t.Errorf("%q, quer %q", got, quer)
	}
}
