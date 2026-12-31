package financeiro

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

// TEST-116: a montagem da DRE sem banco. Valores à mão; receita positiva, despesa negativa.

func dreDec(vs ...string) []decimal.Decimal {
	out := make([]decimal.Decimal, len(vs))
	for i, v := range vs {
		out[i] = decimal.RequireFromString(v)
	}
	return out
}

func dreID() uuid.UUID { return uuid.New() }

func dreValores(t *testing.T, l DRELinha, quer ...string) {
	t.Helper()
	if len(l.Valores) != len(quer)-1 {
		t.Fatalf("%q: %d valores, queria %d", l.Nome, len(l.Valores), len(quer)-1)
	}
	for i, v := range quer[:len(quer)-1] {
		if l.Valores[i] != v {
			t.Errorf("%q mês %d: %s, queria %s", l.Nome, i, l.Valores[i], v)
		}
	}
	if l.Total != quer[len(quer)-1] {
		t.Errorf("%q total: %s, queria %s", l.Nome, l.Total, quer[len(quer)-1])
	}
}

func dreNomes(l []DRELinha) []string {
	out := make([]string, len(l))
	for i, x := range l {
		out[i] = x.Nome
	}
	return out
}

func dreIgualNomes(t *testing.T, got []DRELinha, quer ...string) {
	t.Helper()
	n := dreNomes(got)
	if len(n) != len(quer) {
		t.Fatalf("linhas %q, queria %q", n, quer)
	}
	for i := range quer {
		if n[i] != quer[i] {
			t.Fatalf("linhas %q, queria %q", n, quer)
		}
	}
}

// Receita com duas filhas, despesa com uma filha com lançamento e outra sem, e um totalizador no fim.
func TestMontarLinhasDREGruposETotais(t *testing.T) {
	rec, vendas, serv := dreID(), dreID(), dreID()
	desp, aluguel, vazia := dreID(), dreID(), dreID()
	tot := dreID()
	cats := map[uuid.UUID]catDRE{
		rec:     {id: rec, nome: "Receitas", tipo: "receita", ativo: true, ordem: 1},
		vendas:  {id: vendas, parent: rec, temPai: true, nome: "Vendas", tipo: "receita", ativo: true, ordem: 1},
		serv:    {id: serv, parent: rec, temPai: true, nome: "Serviços", tipo: "receita", ativo: true, ordem: 2},
		desp:    {id: desp, nome: "Despesas", tipo: "despesa", ativo: true, ordem: 2},
		aluguel: {id: aluguel, parent: desp, temPai: true, nome: "Aluguel", tipo: "despesa", ativo: true, ordem: 1},
		vazia:   {id: vazia, parent: desp, temPai: true, nome: "Sem lançamento", tipo: "despesa", ativo: true, ordem: 2},
		tot:     {id: tot, nome: "Resultado", tipo: "totalizador", ativo: true, ordem: 3},
	}
	porCat := map[uuid.UUID][]decimal.Decimal{
		vendas:  dreDec("1000.00", "500.00"),
		serv:    dreDec("200.00", "0"),
		aluguel: dreDec("-300.00", "-300.00"),
		// categoria fora da DRE (o id nem está em cats): não entra em nenhuma linha nem no resultado
		dreID(): dreDec("999.00", "999.00"),
	}
	linhas, res := montarLinhasDRE(cats, porCat, 2)
	dreIgualNomes(t, linhas, "Receitas", "Vendas", "Serviços", "Despesas", "Aluguel", "Sem lançamento", "Resultado")
	dreValores(t, linhas[0], "1200.00", "500.00", "1700.00") // grupo = soma das filhas
	dreValores(t, linhas[1], "1000.00", "500.00", "1500.00")
	dreValores(t, linhas[2], "200.00", "0.00", "200.00")
	dreValores(t, linhas[3], "-300.00", "-300.00", "-600.00")
	dreValores(t, linhas[4], "-300.00", "-300.00", "-600.00")
	dreValores(t, linhas[5], "0.00", "0.00", "0.00") // categoria sem lançamento: zeros, mas a linha aparece
	dreValores(t, linhas[6], "900.00", "200.00", "1100.00")
	if res != "1100.00" {
		t.Errorf("resultado %s, queria 1100.00", res)
	}
	for i, quer := range []struct {
		nivel int
		tipo  string
	}{{1, "receita"}, {2, "receita"}, {2, "receita"}, {1, "despesa"}, {2, "despesa"}, {2, "despesa"}, {1, "totalizador"}} {
		if linhas[i].Nivel != quer.nivel || linhas[i].Tipo != quer.tipo {
			t.Errorf("linha %q: nível %d tipo %s", linhas[i].Nome, linhas[i].Nivel, linhas[i].Tipo)
		}
	}
	if linhas[0].GrupoID != nil || linhas[1].GrupoID == nil || *linhas[1].GrupoID != rec {
		t.Errorf("a filha aponta para o grupo, o grupo não: %v %v", linhas[0].GrupoID, linhas[1].GrupoID)
	}
	// o resultado é a soma dos grupos (totalizador não soma de novo)
	soma := decimal.Zero
	for _, l := range linhas {
		if l.Nivel == 1 && l.Tipo != "totalizador" {
			soma = soma.Add(decimal.RequireFromString(l.Total))
		}
	}
	if soma.StringFixed(2) != res {
		t.Errorf("soma dos grupos %s != resultado %s", soma, res)
	}
}

// As contas ligadas direto ao grupo (que têm filhas) viram a linha sintética; sem valor próprio, ela não aparece.
func TestMontarLinhasDRELinhaSinteticaDoGrupo(t *testing.T) {
	g, f := dreID(), dreID()
	cats := map[uuid.UUID]catDRE{
		g: {id: g, nome: "Despesas", tipo: "despesa", ativo: true, ordem: 1, padrao: "juros"},
		f: {id: f, parent: g, temPai: true, nome: "Aluguel", tipo: "despesa", ativo: true, ordem: 1},
	}
	porCat := map[uuid.UUID][]decimal.Decimal{g: dreDec("-50.00", "0"), f: dreDec("-300.00", "-10.00")}
	linhas, res := montarLinhasDRE(cats, porCat, 2)
	dreIgualNomes(t, linhas, "Despesas", "Outras contas vinculadas ao grupo", "Aluguel")
	dreValores(t, linhas[0], "-350.00", "-10.00", "-360.00")
	s := linhas[1]
	if !s.Sintetica || s.ID != nil || s.Padrao != "" || s.Nivel != 2 || s.GrupoID == nil || *s.GrupoID != g {
		t.Errorf("sintética: %+v", s)
	}
	dreValores(t, s, "-50.00", "0.00", "-50.00")
	if linhas[0].Padrao != "juros" {
		t.Errorf("o grupo guarda o padrão: %q", linhas[0].Padrao)
	}
	if res != "-360.00" {
		t.Errorf("resultado %s", res)
	}
	// valor próprio zerado: sem a linha sintética
	porCat[g] = dreDec("0", "0")
	linhas, _ = montarLinhasDRE(cats, porCat, 2)
	dreIgualNomes(t, linhas, "Despesas", "Aluguel")
	// grupo sem filhas: só a linha do grupo, com o valor próprio
	delete(cats, f)
	porCat[g] = dreDec("-50.00", "-25.00")
	linhas, res = montarLinhasDRE(cats, porCat, 2)
	dreIgualNomes(t, linhas, "Despesas")
	dreValores(t, linhas[0], "-50.00", "-25.00", "-75.00")
	if res != "-75.00" {
		t.Errorf("resultado %s", res)
	}
}

// O totalizador mostra o acumulado dos grupos acima dele, na ordem; o que vem depois só entra no próximo.
func TestMontarLinhasDRETotalizadorAcumulaOsGruposAcima(t *testing.T) {
	r, c, bruto, d, liq := dreID(), dreID(), dreID(), dreID(), dreID()
	cats := map[uuid.UUID]catDRE{
		r:     {id: r, nome: "Receita", tipo: "receita", ativo: true, ordem: 1},
		c:     {id: c, nome: "Custo", tipo: "despesa", ativo: true, ordem: 2},
		bruto: {id: bruto, nome: "Lucro bruto", tipo: "totalizador", ativo: true, ordem: 3},
		d:     {id: d, nome: "Despesa fixa", tipo: "despesa", ativo: true, ordem: 4},
		liq:   {id: liq, nome: "Lucro líquido", tipo: "totalizador", ativo: true, ordem: 5},
	}
	porCat := map[uuid.UUID][]decimal.Decimal{
		r: dreDec("1000.00", "800.00"),
		c: dreDec("-400.00", "-500.00"),
		d: dreDec("-100.00", "-100.00"),
	}
	linhas, res := montarLinhasDRE(cats, porCat, 2)
	dreIgualNomes(t, linhas, "Receita", "Custo", "Lucro bruto", "Despesa fixa", "Lucro líquido")
	dreValores(t, linhas[2], "600.00", "300.00", "900.00")
	dreValores(t, linhas[4], "500.00", "200.00", "700.00")
	if res != "700.00" {
		t.Errorf("resultado %s", res)
	}
	// mesmo valor de «ordem»: desempata pelo nome
	cats[c] = catDRE{id: c, nome: "Custo", tipo: "despesa", ativo: true, ordem: 1}
	cats[r] = catDRE{id: r, nome: "Receita", tipo: "receita", ativo: true, ordem: 1}
	linhas, _ = montarLinhasDRE(cats, porCat, 2)
	if got := dreNomes(linhas)[:2]; got[0] != "Custo" || got[1] != "Receita" {
		t.Errorf("empate de ordem deveria ir por nome: %q", got)
	}
}

// Grupo e filha inativos somem, e o valor deles não entra no total do grupo nem no resultado.
func TestMontarLinhasDREIgnoraInativos(t *testing.T) {
	g, f1, f2, off := dreID(), dreID(), dreID(), dreID()
	cats := map[uuid.UUID]catDRE{
		g:   {id: g, nome: "Receitas", tipo: "receita", ativo: true, ordem: 1},
		f1:  {id: f1, parent: g, temPai: true, nome: "Vendas", tipo: "receita", ativo: true, ordem: 1},
		f2:  {id: f2, parent: g, temPai: true, nome: "Antiga", tipo: "receita", ativo: false, ordem: 2},
		off: {id: off, nome: "Grupo velho", tipo: "despesa", ativo: false, ordem: 2},
	}
	porCat := map[uuid.UUID][]decimal.Decimal{f1: dreDec("10.00"), f2: dreDec("77.00"), off: dreDec("-55.00")}
	linhas, res := montarLinhasDRE(cats, porCat, 1)
	dreIgualNomes(t, linhas, "Receitas", "Vendas")
	dreValores(t, linhas[0], "10.00", "10.00")
	if res != "10.00" {
		t.Errorf("resultado %s, queria 10.00", res)
	}
}

// Sem categorias, sem meses ou sem dados: lista vazia (nunca nil, vai para o JSON como []) e resultado zero.
func TestMontarLinhasDREVazia(t *testing.T) {
	linhas, res := montarLinhasDRE(map[uuid.UUID]catDRE{}, nil, 3)
	if linhas == nil || len(linhas) != 0 || res != "0.00" {
		t.Errorf("sem categorias: %v %q", linhas, res)
	}
	g := dreID()
	cats := map[uuid.UUID]catDRE{g: {id: g, nome: "Receitas", tipo: "receita", ativo: true}}
	linhas, res = montarLinhasDRE(cats, nil, 3) // nenhum mês com dado
	if len(linhas) != 1 || res != "0.00" {
		t.Fatalf("mês sem dado: %v %q", linhas, res)
	}
	dreValores(t, linhas[0], "0.00", "0.00", "0.00", "0.00")
	linhas, res = montarLinhasDRE(cats, nil, 0) // período sem mês
	if len(linhas) != 1 || len(linhas[0].Valores) != 0 || linhas[0].Total != "0.00" || res != "0.00" {
		t.Errorf("zero meses: %+v %q", linhas, res)
	}
}

func TestLerMesRotuloDoMes(t *testing.T) {
	casos := []struct {
		t    time.Time
		quer string
	}{
		{time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC), "Jan/2026"},
		{time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC), "Fev/2026"},
		{time.Date(2027, 9, 1, 0, 0, 0, 0, time.UTC), "Set/2027"},
		{time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC), "Dez/2026"},
	}
	for _, c := range casos {
		if got := rotuloMes(c.t); got != c.quer {
			t.Errorf("%s: %q, queria %q", c.t.Format("2006-01-02"), got, c.quer)
		}
	}
}

func TestLerMesAceitaAnoMesEData(t *testing.T) {
	casos := []struct{ entrada, quer string }{
		{"2026-03", "2026-03-01"},
		{"2026-03-17", "2026-03-01"},
		{"  2026-12-31 ", "2026-12-01"},
		{"2028-02-29", "2028-02-01"}, // bissexto
	}
	for _, c := range casos {
		f := apperr.Fields{}
		got := lerMes(f, "de", c.entrada)
		if len(f) != 0 || got == nil {
			t.Errorf("%q: %v %v", c.entrada, got, f)
			continue
		}
		if got.Format("2006-01-02") != c.quer || got.Location() != time.UTC || got.Hour() != 0 {
			t.Errorf("%q: %v, queria %s em UTC", c.entrada, got, c.quer)
		}
	}
}

func TestLerMesVazioNaoReclama(t *testing.T) {
	for _, s := range []string{"", "   ", "\t\n"} {
		f := apperr.Fields{}
		if got := lerMes(f, "de", s); got != nil || len(f) != 0 {
			t.Errorf("%q: %v %v", s, got, f)
		}
	}
}

func TestLerMesInvalidoDaOErroNoCampo(t *testing.T) {
	for _, s := range []string{"2026-13", "2026-00", "2026-02-30", "março", "03/2026", "2026-3", "2026", "2026-03-17T10:00:00Z"} {
		f := apperr.Fields{}
		if got := lerMes(f, "ate", s); got != nil {
			t.Errorf("%q: devolveu %v", s, got)
		}
		if f["ate"] != "Use o formato AAAA-MM." || len(f) != 1 {
			t.Errorf("%q: erro %v", s, f)
		}
	}
}
