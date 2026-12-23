package dbtest

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrGravado é o erro que o Gravador sem Responder devolve depois de anotar a consulta: o código sob teste monta o SQL, manda ao
// banco e para no primeiro erro.
var ErrGravado = errors.New("gravado")

// Chamada é uma consulta feita ao Gravador: Tipo é "Exec", "Query" ou "QueryRow".
type Chamada struct {
	Tipo string
	SQL  string
	Args []any
}

// Resposta é o que o Gravador devolve a uma Chamada. Só vale o campo do método chamado.
type Resposta struct {
	// Valores é o que o Scan de uma QueryRow recebe, na ordem dos destinos (os tipos têm de ser atribuíveis a eles).
	Valores []any
	// Linhas são as linhas de uma Query, cada uma com os Valores do seu Scan. Vazio = nenhuma linha.
	Linhas [][]any
	// SemLinha faz o Scan de uma QueryRow devolver pgx.ErrNoRows.
	SemLinha bool
	// Erro é o que o Exec e o Query devolvem e o que o Scan de uma QueryRow devolve. Nulo = sucesso.
	Erro error
}

// Gravador é uma pgx.Tx falsa que anota cada consulta (tipo, texto e argumentos) em Chamadas antes de responder: serve para provar
// sem banco o SQL e os argumentos que um trecho manda e a ordem (DUP-210). Exec, Query e QueryRow existem; qualquer outro método de
// pgx.Tx não (a interface embutida é nula): quem o chamar entra em pânico e o teste avisa. Sem Responder, toda consulta é anotada e
// responde ErrGravado.
type Gravador struct {
	pgx.Tx
	Chamadas  []Chamada
	Responder func(c Chamada) Resposta
}

// Anota guarda a consulta em Chamadas e a devolve. Quem embute o Gravador e troca a resposta de um método usa isto para continuar
// anotando.
func (g *Gravador) Anota(tipo, sql string, args []any) Chamada {
	c := Chamada{tipo, sql, args}
	g.Chamadas = append(g.Chamadas, c)
	return c
}

func (g *Gravador) responde(tipo, sql string, args []any) Resposta {
	c := g.Anota(tipo, sql, args)
	if g.Responder == nil {
		return Resposta{Erro: ErrGravado}
	}
	return g.Responder(c)
}

// Vistas é cada consulta anotada no formato «"sql"|[args]» dos arquivos dourados (regra 11).
func (g *Gravador) Vistas() []string {
	v := make([]string, len(g.Chamadas))
	for i, c := range g.Chamadas {
		v[i] = fmt.Sprintf("%q|%v", c.SQL, c.Args)
	}
	return v
}

// Gravacoes conta os Exec anotados.
func (g *Gravador) Gravacoes() int {
	n := 0
	for _, c := range g.Chamadas {
		if c.Tipo == "Exec" {
			n++
		}
	}
	return n
}

func (g *Gravador) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, g.responde("Exec", sql, args).Erro
}

func (g *Gravador) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	r := g.responde("Query", sql, args)
	if r.Erro != nil {
		return nil, r.Erro
	}
	itens := make([]Linha, len(r.Linhas))
	for i, v := range r.Linhas {
		itens[i] = Linha{Valores: v}
	}
	return &Linhas{Itens: itens}, nil
}

func (g *Gravador) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	r := g.responde("QueryRow", sql, args)
	if r.Erro == nil && r.SemLinha {
		r.Erro = pgx.ErrNoRows
	}
	return Linha{Valores: r.Valores, Erro: r.Erro}
}
