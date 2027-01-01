package dbtest

import (
	"context"
	"fmt"
	"reflect"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// TxQueryRow é uma transação falsa só para testar o ramo de erro de uma leitura `tx.QueryRow(...).Scan(...)` sem banco (ROB-51):
// todo QueryRow devolve uma linha que falha com Erro. Erro nulo vira pgx.ErrNoRows («não achei»). Qualquer outro método da
// transação não existe (pânico), então o teste só serve para função que lê com QueryRow antes de qualquer outra coisa.
type TxQueryRow struct {
	pgx.Tx
	Erro error
}

// SemLinha é a transação em que toda leitura de uma linha não acha nada (pgx.ErrNoRows).
func SemLinha() TxQueryRow { return TxQueryRow{} }

// Falhando é a transação em que toda leitura de uma linha falha com err (contexto cancelado, 25P02…).
func Falhando(err error) TxQueryRow { return TxQueryRow{Erro: err} }

func (t TxQueryRow) QueryRow(context.Context, string, ...any) pgx.Row {
	if t.Erro == nil {
		return Linha{Erro: pgx.ErrNoRows}
	}
	return Linha{Erro: t.Erro}
}

// Linha é um pgx.Row que preenche, na ordem, os destinos *[]byte do Scan com os Brutos dados (as colunas jsonb) e os destinos
// *string com os Texto; os outros destinos ficam como estão. Erro, se houver, é o que o Scan devolve e os destinos não são
// tocados (ROB-72: provar sem banco o que a leitura de uma coluna jsonb quebrada faz). Linha{Erro: err} é a «linha que falha»;
// Linha{Erro: pgx.ErrNoRows}, a «sem linha»; Linha{} não falha e deixa os destinos como estão.
//
// Valores, se houver, é o outro modo: o Scan atribui cada valor ao destino da mesma posição (os tipos têm de ser atribuíveis a ele) e
// reprova destinos e valores em número diferente.
type Linha struct {
	Brutos  [][]byte
	Texto   []string
	Valores []any
	Erro    error
}

// ComJSON monta a Linha com os valores jsonb que o Scan entrega, na ordem dos destinos *[]byte.
func ComJSON(brutos ...string) Linha {
	l := Linha{}
	for _, b := range brutos {
		l.Brutos = append(l.Brutos, []byte(b))
	}
	return l
}

func (l Linha) Scan(dest ...any) error {
	if l.Erro != nil {
		return l.Erro
	}
	if l.Valores != nil {
		if len(dest) != len(l.Valores) {
			return fmt.Errorf("scan: %d destinos, %d valores", len(dest), len(l.Valores))
		}
		for i, d := range dest {
			alvo := reflect.ValueOf(d).Elem()
			if l.Valores[i] == nil {
				alvo.SetZero()
				continue
			}
			alvo.Set(reflect.ValueOf(l.Valores[i]))
		}
		return nil
	}
	b, t := 0, 0
	for _, d := range dest {
		switch p := d.(type) {
		case *[]byte:
			if b < len(l.Brutos) {
				*p = l.Brutos[b]
				b++
			}
		case *string:
			if t < len(l.Texto) {
				*p = l.Texto[t]
				t++
			}
		}
	}
	return nil
}

// TxLinha é o Gravador cuja QueryRow devolve sempre Resposta e cujo Exec dá certo (qualquer outro método de pgx.Tx entra em pânico).
// Chamadas guarda as duas e Gravacoes() conta os Exec, para provar que nada foi regravado.
type TxLinha struct {
	Gravador
	Resposta Linha
}

func (t *TxLinha) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	t.Anota("QueryRow", sql, args)
	return t.Resposta
}

func (t *TxLinha) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	t.Anota("Exec", sql, args)
	return pgconn.CommandTag{}, nil
}

// Linhas é um pgx.Rows de várias Linha, uma por Next. Nada do que o código sob teste pode pedir a um pgx.Rows entra em pânico.
type Linhas struct {
	Itens []Linha
	i     int
}

var _ pgx.Rows = (*Linhas)(nil)

func (r *Linhas) Next() bool                                   { r.i++; return r.i <= len(r.Itens) }
func (r *Linhas) Scan(d ...any) error                          { return r.Itens[r.i-1].Scan(d...) }
func (r *Linhas) Close()                                       {}
func (r *Linhas) Err() error                                   { return nil }
func (r *Linhas) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (r *Linhas) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (r *Linhas) Values() ([]any, error)                       { return nil, ErrGravado }
func (r *Linhas) RawValues() [][]byte                          { return nil }
func (r *Linhas) Conn() *pgx.Conn                              { return nil }
func (r *Linhas) TypeMap() *pgtype.Map                         { return nil }
