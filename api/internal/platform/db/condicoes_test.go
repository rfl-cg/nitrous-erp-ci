package db

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCondicoesTrocaOInterrogacaoPeloNumeroDoArgumento(t *testing.T) {
	c := NovasCondicoes("f.deleted_at IS NULL")
	c.Add("a = ?", 10)
	c.Add("b BETWEEN ? AND ?", "x") // vários `?` na mesma condição: todos viram o mesmo $n (um argumento)
	c.Add("c = ANY(?)", []int{1, 2})
	c.Raw("d IS NOT NULL")
	c.Add("e = ?", true)
	want := []string{"f.deleted_at IS NULL", "a = $1", "b BETWEEN $2 AND $2", "c = ANY($3)", "d IS NOT NULL", "e = $4"}
	if !reflect.DeepEqual(c.Onde, want) {
		t.Errorf("Onde = %q, queria %q", c.Onde, want)
	}
	if !reflect.DeepEqual(c.Args, []any{10, "x", []int{1, 2}, true}) {
		t.Errorf("Args = %v", c.Args)
	}
	if c.Proximo() != 5 {
		t.Errorf("Proximo = %d, queria 5", c.Proximo())
	}
}

func TestCondicoesSemInterrogacaoEComArgs(t *testing.T) {
	c := NovasCondicoes("l.deleted_at IS NULL", "l.tipo = $1").ComArgs("receber") // o `args := []any{tipo}` de vendas/lista.go
	if c.Proximo() != 2 {
		t.Fatalf("Proximo = %d, queria 2", c.Proximo())
	}
	c.Add("l.loja_id = ?", 7)
	c.Add("l.ativo", true) // sem `?`: o argumento entra, a condição fica como está (comportamento do argBuilder)
	if got := strings.Join(c.Onde, " AND "); got != "l.deleted_at IS NULL AND l.tipo = $1 AND l.loja_id = $2 AND l.ativo" {
		t.Errorf("Onde = %q", got)
	}
	if !reflect.DeepEqual(c.Args, []any{"receber", 7, true}) {
		t.Errorf("Args = %v", c.Args)
	}
}

func TestCondicoesClausula(t *testing.T) {
	var vazio Condicoes
	if got := vazio.Clausula(); got != "" {
		t.Errorf("sem condição: %q", got)
	}
	if vazio.Proximo() != 1 {
		t.Errorf("Proximo do zero = %d", vazio.Proximo())
	}
	if got := NovasCondicoes().Clausula(); got != "" {
		t.Errorf("NovasCondicoes() sem base: %q", got)
	}
	c := NovasCondicoes("a")
	if got := c.Clausula(); got != "WHERE a" {
		t.Errorf("uma condição: %q", got)
	}
	c.Add("b = ?", 1)
	if got := c.Clausula(); got != "WHERE a AND b = $1" {
		t.Errorf("duas condições: %q", got)
	}
}

func TestCondicoesBaseNaoCompartilhaMemoria(t *testing.T) {
	base := []string{"a", "b"}
	c := NovasCondicoes(base...)
	base[0] = "mudou"
	if c.Onde[0] != "a" {
		t.Errorf("NovasCondicoes guardou a fatia de quem chamou: %q", c.Onde)
	}
}

// referenciaAntiga é o laço que existia em 36 lugares (e o argBuilder de relatorios), copiado do integracao/lote-35 só para provar
// que db.Condicoes devolve o mesmo texto e os mesmos argumentos (regra 11).
type referenciaAntiga struct {
	where []string
	args  []any
}

func (b *referenciaAntiga) add(cond string, v any) {
	b.args = append(b.args, v)
	b.where = append(b.where, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(b.args))))
}

func (b *referenciaAntiga) raw(cond string) { b.where = append(b.where, cond) }

func TestCondicoesIgualAoLacoAntigo(t *testing.T) {
	passos := []struct {
		raw  bool
		cond string
		v    any
	}{
		{false, "l.loja_id = ANY(?)", []string{"a", "b"}},
		{true, "p.situacao IN ('a','b')", nil},
		{false, "(l.plano_conta_id = ? OR EXISTS (SELECT 1 FROM r WHERE r.plano_conta_id = ?))", "plano"},
		{false, "l.vencimento >= ?", "2026-01-01"},
		{false, "lower(c.nome) LIKE ?", "%ação%"},
		{true, "l.origem <> 'adiantamento'", nil},
		{false, "l.vencimento <= ?", "2026-12-31"},
		{false, "x = ? AND y = ? AND z = ?", 3.5},
		{false, "sem argumento no texto", 1},
		{false, "dez = ?", 10}, {false, "onze = ?", 11}, {false, "doze = ?", 12}, // $10 a $12 (mais de um dígito)
	}
	for n := 0; n <= len(passos); n++ {
		antigo := &referenciaAntiga{where: []string{"true"}}
		novo := NovasCondicoes("true")
		for _, p := range passos[:n] {
			if p.raw {
				antigo.raw(p.cond)
				novo.Raw(p.cond)
			} else {
				antigo.add(p.cond, p.v)
				novo.Add(p.cond, p.v)
			}
		}
		if !reflect.DeepEqual(antigo.where, novo.Onde) {
			t.Errorf("%d passos: where\n  antes: %q\n  agora: %q", n, antigo.where, novo.Onde)
		}
		if len(antigo.args) != len(novo.Args) || (len(antigo.args) > 0 && !reflect.DeepEqual(antigo.args, novo.Args)) {
			t.Errorf("%d passos: args\n  antes: %v\n  agora: %v", n, antigo.args, novo.Args)
		}
	}
}

func TestCondicoesAddArgsNumeraCadaArgumentoDaChamada(t *testing.T) {
	c := NovasCondicoes("true").ComArgs("tipo")
	c.AddArgs("(m.texto ILIKE ?1 OR m.comprador ILIKE ?1 OR m.ext_pack_id = ?2)", "%x%", "x")
	c.Add("q = ?", 9)
	c.AddArgs("(a = ?2 OR b = ?1)", 1, 2)
	want := []string{"true", "(m.texto ILIKE $2 OR m.comprador ILIKE $2 OR m.ext_pack_id = $3)", "q = $4", "(a = $6 OR b = $5)"}
	if !reflect.DeepEqual(c.Onde, want) {
		t.Errorf("Onde = %q, queria %q", c.Onde, want)
	}
	if !reflect.DeepEqual(c.Args, []any{"tipo", "%x%", "x", 9, 1, 2}) {
		t.Errorf("Args = %v", c.Args)
	}
	// mais de nove argumentos: ?10 não vira ?1 seguido de 0
	d := &Condicoes{}
	v := make([]any, 10)
	for i := range v {
		v[i] = i
	}
	d.AddArgs("a = ?1 AND j = ?10", v...)
	if d.Onde[0] != "a = $1 AND j = $10" {
		t.Errorf("Onde = %q", d.Onde)
	}
}

func TestCondicoesParamDevolveONumeroDeCadaArgumento(t *testing.T) {
	c := &Condicoes{}
	if p := c.Param("a"); p != "$1" {
		t.Errorf("1.º Param = %q", p)
	}
	c.Add("q = ?", 9) // $2
	if p := c.Param("b"); p != "$3" {
		t.Errorf("Param depois de Add = %q", p)
	}
	d := NovasCondicoes("true").ComArgs("tipo")
	if p := d.Param(1); p != "$2" || d.Proximo() != 3 {
		t.Errorf("Param depois de ComArgs = %q, Proximo = %d", p, d.Proximo())
	}
	// o mesmo valor guardado uma vez serve a vários usos do mesmo `$n`
	x := &Condicoes{}
	n := x.Param("%x%")
	got := "a ILIKE " + n + " OR b ILIKE " + n
	if got != "a ILIKE $1 OR b ILIKE $1" || !reflect.DeepEqual(x.Args, []any{"%x%"}) {
		t.Errorf("reuso: %q %v", got, x.Args)
	}
}

// ROB-78: AddIDs percorre os pares na ordem dada (o `range` sobre `map` de antes sorteava o texto do SQL e os `$n` a cada chamada), pula o
// texto vazio ou inválido e devolve o UUID, não o texto.
func TestCondicoesAddIDsOrdemFixa(t *testing.T) {
	a, b, d := "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222", "33333333-3333-3333-3333-333333333333"
	var primeiro string
	for i := 0; i < 100; i++ {
		c := NovasCondicoes("true")
		c.AddIDs(ColID{"l.a", a}, ColID{"l.vazio", ""}, ColID{"l.b", b}, ColID{"l.ruim", "não é id"}, ColID{"l.d", d})
		got := strings.Join(c.Onde, " AND ") + fmt.Sprint(c.Args)
		if i == 0 {
			primeiro = got
			want := "true AND l.a = $1 AND l.b = $2 AND l.d = $3[" + a + " " + b + " " + d + "]"
			if got != want {
				t.Fatalf("got %q, queria %q", got, want)
			}
		} else if got != primeiro {
			t.Fatalf("chamada %d mudou a ordem: %q != %q", i, got, primeiro)
		}
	}
}

func TestCondicoesAddPeriodoDia(t *testing.T) {
	const (
		maiorIgual = "(n.emissao AT TIME ZONE 'America/Sao_Paulo')::date >= $%d::date"
		menorIgual = "(n.emissao AT TIME ZONE 'America/Sao_Paulo')::date <= $%d::date"
	)
	casos := []struct {
		nome, de, ate string
		onde          []string
		args          []any
	}{
		{"nenhum", "", "", nil, nil},
		{"so de", "2026-12-01", "", []string{fmt.Sprintf(maiorIgual, 1)}, []any{"2026-12-01"}},
		{"so ate", "", "2026-12-31", []string{fmt.Sprintf(menorIgual, 1)}, []any{"2026-12-31"}},
		{"os dois", "2026-12-01", "2026-12-31", []string{fmt.Sprintf(maiorIgual, 1), fmt.Sprintf(menorIgual, 2)}, []any{"2026-12-01", "2026-12-31"}},
	}
	for _, tc := range casos {
		c := &Condicoes{}
		c.AddPeriodoDia("n.emissao", tc.de, tc.ate)
		if !reflect.DeepEqual(c.Onde, tc.onde) || !reflect.DeepEqual(c.Args, tc.args) {
			t.Errorf("%s: Onde = %q, Args = %v; queria %q e %v", tc.nome, c.Onde, c.Args, tc.onde, tc.args)
		}
	}
}

// A numeração `$n` continua de onde o filtro anterior parou, e o texto é o das listas migradas (sem espaço a menos que o das antigas: só os
// `::date>=?::date` de relatorios/cadastros e relatorios/fiscal tinham o operador colado, o que não muda o SQL para o Postgres).
func TestCondicoesAddPeriodoDiaContinuaNumeracao(t *testing.T) {
	c := NovasCondicoes("n.deleted_at IS NULL", "n.modelo = $1").ComArgs(55)
	c.Add("n.loja_id = ?", "L")
	c.AddPeriodoDia("n.emissao", "2026-12-01", "2026-12-31")
	c.Add("n.numero = ?", 7)
	want := []string{
		"n.deleted_at IS NULL", "n.modelo = $1", "n.loja_id = $2",
		"(n.emissao AT TIME ZONE 'America/Sao_Paulo')::date >= $3::date",
		"(n.emissao AT TIME ZONE 'America/Sao_Paulo')::date <= $4::date",
		"n.numero = $5",
	}
	if !reflect.DeepEqual(c.Onde, want) {
		t.Errorf("Onde = %q, queria %q", c.Onde, want)
	}
	if !reflect.DeepEqual(c.Args, []any{55, "L", "2026-12-01", "2026-12-31", 7}) {
		t.Errorf("Args = %v", c.Args)
	}
}

func TestCondicoesDiasMandaDiasCivisComOFimExclusivo(t *testing.T) {
	de, ate := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
	c := NovasCondicoes()
	c.Dias("x.created_at", &de, &ate)
	if want := []string{"x.created_at >= $1::date", "x.created_at < $2::date"}; !reflect.DeepEqual(c.Onde, want) {
		t.Errorf("Onde = %q, queria %q", c.Onde, want)
	}
	if want := []any{de, ate.AddDate(0, 0, 1)}; !reflect.DeepEqual(c.Args, want) {
		t.Errorf("Args = %v, queria %v", c.Args, want)
	}
	vazio := NovasCondicoes()
	vazio.Dias("x.created_at", nil, nil)
	if len(vazio.Onde) != 0 || len(vazio.Args) != 0 {
		t.Errorf("sem período, nada entra: %q %v", vazio.Onde, vazio.Args)
	}
}
