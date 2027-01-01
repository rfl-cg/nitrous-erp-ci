package livro

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
)

// txFalsa grava o que o pacote manda ao banco, sem banco: só Exec e QueryRow são usados pelo livro.
type txFalsa struct {
	pgx.Tx
	sqls  []string
	args  [][]any
	saldo decimal.Decimal
}

func (t *txFalsa) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	t.sqls, t.args = append(t.sqls, sql), append(t.args, args)
	return pgconn.CommandTag{}, nil
}

type linhaFalsa struct{ v decimal.Decimal }

func (l linhaFalsa) Scan(dest ...any) error {
	*(dest[0].(*decimal.Decimal)) = l.v
	return nil
}

func (t *txFalsa) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	t.sqls, t.args = append(t.sqls, sql), append(t.args, args)
	return linhaFalsa{t.saldo}
}

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestTravarUsaTenantDominioEDono(t *testing.T) {
	tx := &txFalsa{}
	dono := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	if err := Travar(context.Background(), tx, "fidelidade", dono); err != nil {
		t.Fatal(err)
	}
	if len(tx.sqls) != 1 || !strings.Contains(tx.sqls[0], "pg_advisory_xact_lock(hashtextextended(app_tenant()::text || ':' || $1::text || ':' || $2::text, 0))") {
		t.Fatalf("SQL da trava: %v", tx.sqls)
	}
	if tx.args[0][0] != "fidelidade" || tx.args[0][1] != dono.String() {
		t.Fatalf("args da trava: %v", tx.args[0])
	}
}

func TestTravarVariosEmOrdemSemRepetir(t *testing.T) {
	a := uuid.MustParse("00000000-0000-0000-0000-00000000000a")
	b := uuid.MustParse("00000000-0000-0000-0000-00000000000b")
	c := uuid.MustParse("ffffffff-0000-0000-0000-000000000000")
	entrada := []uuid.UUID{c, a, b, a, c}
	tx := &txFalsa{}
	if err := TravarVarios(context.Background(), tx, "flex", entrada); err != nil {
		t.Fatal(err)
	}
	var vistos []string
	for _, a := range tx.args {
		vistos = append(vistos, a[1].(string))
	}
	esperado := []string{a.String(), b.String(), c.String()}
	if strings.Join(vistos, ",") != strings.Join(esperado, ",") {
		t.Fatalf("ordem das travas: %v, esperado %v", vistos, esperado)
	}
	if entrada[0] != c || entrada[1] != a {
		t.Fatalf("a entrada foi alterada: %v", entrada)
	}
}

func TestSaldoSemPeriodo(t *testing.T) {
	l := Novo(Livro{Dominio: "fidelidade", Tabela: "fidelidade_movimentos", ColDono: "cliente_id", ColValor: "pontos"})
	tx := &txFalsa{saldo: dec("-30")}
	dono := uuid.New()
	s, err := l.Saldo(context.Background(), tx, dono)
	if err != nil || !s.Equal(dec("-30")) {
		t.Fatalf("saldo = %v, %v", s, err)
	}
	const esperado = `SELECT coalesce(sum(pontos), 0)::numeric FROM fidelidade_movimentos WHERE cliente_id = $1`
	if tx.sqls[0] != esperado || tx.args[0][0] != dono {
		t.Fatalf("SQL do saldo: %q args %v", tx.sqls[0], tx.args[0])
	}
}

func TestSaldoComPeriodo(t *testing.T) {
	l := Novo(Livro{Dominio: "flex", Tabela: "flex_movimentos", ColDono: "funcionario_id", ColValor: "valor", ColPeriodo: "periodo", PeriodoAtual: "flex_periodo()"})
	const esperado = `SELECT coalesce(sum(valor), 0)::numeric FROM flex_movimentos WHERE funcionario_id = $1 AND periodo = flex_periodo()`
	if got := l.sqlSaldo(); got != esperado {
		t.Fatalf("SQL do saldo com período: %q", got)
	}
}

func TestLivroTravarUsaODominio(t *testing.T) {
	l := Novo(Livro{Dominio: "flex", Tabela: "flex_movimentos", ColDono: "funcionario_id", ColValor: "valor"})
	tx := &txFalsa{}
	if err := l.Travar(context.Background(), tx, uuid.New()); err != nil || tx.args[0][0] != "flex" {
		t.Fatalf("trava do livro: %v %v", tx.args, err)
	}
	if err := l.TravarVarios(context.Background(), tx, []uuid.UUID{uuid.New(), uuid.New()}); err != nil || len(tx.sqls) != 3 || tx.args[2][0] != "flex" {
		t.Fatalf("trava de vários: %v %v", tx.args, err)
	}
}

func TestNovoRejeitaDescritorInvalido(t *testing.T) {
	bom := Livro{Dominio: "d", Tabela: "t", ColDono: "dono_id", ColValor: "valor"}
	casos := map[string]func(l *Livro){
		"domínio vazio":                    func(l *Livro) { l.Dominio = "" },
		"tabela com injeção":               func(l *Livro) { l.Tabela = "t; DROP TABLE x" },
		"coluna com maiúscula":             func(l *Livro) { l.ColDono = "Dono" },
		"valor com parênteses":             func(l *Livro) { l.ColValor = "valor()" },
		"período sem coluna":               func(l *Livro) { l.PeriodoAtual = "flex_periodo()" },
		"coluna sem período":               func(l *Livro) { l.ColPeriodo = "periodo" },
		"período com injeção":              func(l *Livro) { l.ColPeriodo, l.PeriodoAtual = "periodo", "now(); --" },
		"coluna de período com parênteses": func(l *Livro) { l.ColPeriodo, l.PeriodoAtual = "p()", "f()" },
	}
	for nome, muda := range casos {
		t.Run(nome, func(t *testing.T) {
			l := bom
			muda(&l)
			defer func() {
				if recover() == nil {
					t.Fatalf("Novo aceitou %+v", l)
				}
			}()
			Novo(l)
		})
	}
	Novo(bom) // o descritor bom passa
}

func TestDiferenca(t *testing.T) {
	if got := Diferenca(dec("12.50"), dec("10")); !got.Equal(dec("2.5")) {
		t.Fatalf("aumenta: %v", got)
	}
	if got := Diferenca(dec("0"), dec("10")); !got.Equal(dec("-10")) {
		t.Fatalf("zera: %v", got)
	}
	if got := Diferenca(dec("7"), dec("7")); !got.IsZero() {
		t.Fatalf("igual: %v", got)
	}
	if DiferencaInt(120, 100) != 20 || DiferencaInt(40, 100) != -60 || DiferencaInt(5, 5) != 0 {
		t.Fatal("DiferencaInt")
	}
}

func TestCobreENegativo(t *testing.T) {
	if !Cobre(dec("10"), dec("10")) || !Cobre(dec("10.01"), dec("10")) || Cobre(dec("9.99"), dec("10")) {
		t.Fatal("Cobre")
	}
	if !CobreInt(100, 100) || CobreInt(99, 100) || !CobreInt(101, 100) {
		t.Fatal("CobreInt")
	}
	if !Negativo(dec("-0.01")) || Negativo(dec("0")) || Negativo(dec("3")) {
		t.Fatal("Negativo")
	}
	if !NegativoInt(-1) || NegativoInt(0) || NegativoInt(1) {
		t.Fatal("NegativoInt")
	}
}
