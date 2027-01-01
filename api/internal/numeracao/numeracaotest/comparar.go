// Package numeracaotest roda a numeração fiscal contra um dbtest.Gravador, para provar sem banco que ela continua mandando o mesmo SQL,
// com os mesmos argumentos e na mesma ordem (DUP-138, DUP-210).
package numeracaotest

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db/dbtest"
)

// Chamada é uma consulta feita à transação falsa (dbtest.Gravador): Tipo é "Exec" ou "QueryRow".
type Chamada = dbtest.Chamada

// Cenario descreve o estado do banco falso para uma rodada de numeração.
type Cenario struct {
	Nome      string
	Informado *int64
	Ultimo    int64                         // contador antes de começar
	Ocupado   func(c Chamada, n int64) bool // o número n está ocupado? c é a consulta de «livre» (nota/inutilização ou consumido)
	Falha     func(c Chamada) error         // erro a devolver numa consulta (nil = segue)
}

// Resultado é o que uma rodada produziu.
type Resultado struct {
	Numero   int64
	Err      error
	Chamadas []Chamada
}

// Rodar executa f contra um dbtest.Gravador configurado pelo cenário. Consultas reconhecidas pelo SQL:
// «RETURNING ultimo» avança o contador; «FROM lojas» (garantirLoja) responde que a loja existe; as demais «SELECT EXISTS» são
// a conferência de número livre e leem o número em args[3].
func Rodar(c Cenario, f func(tx pgx.Tx, informado *int64) (int64, error)) Resultado {
	ultimo := c.Ultimo
	tx := &dbtest.Gravador{}
	// o Responder devolve os valores que o Scan de uma QueryRow recebe (*bool e *int64) ou o erro da consulta; o erro de um Exec é o da Falha.
	tx.Responder = func(ch Chamada) dbtest.Resposta {
		if c.Falha != nil {
			if err := c.Falha(ch); err != nil {
				return dbtest.Resposta{Erro: err}
			}
		}
		if ch.Tipo == "Exec" {
			return dbtest.Resposta{}
		}
		switch {
		case strings.Contains(ch.SQL, "RETURNING ultimo"):
			ultimo++
			return dbtest.Resposta{Valores: []any{ultimo}}
		case strings.Contains(ch.SQL, "FROM lojas WHERE id"):
			return dbtest.Resposta{Valores: []any{true}}
		default:
			n, _ := ch.Args[3].(int64)
			return dbtest.Resposta{Valores: []any{c.Ocupado != nil && c.Ocupado(ch, n)}}
		}
	}
	n, err := f(tx, c.Informado)
	return Resultado{n, err, tx.Chamadas}
}

// Comparar roda o cenário na versão nova e na antiga e exige o mesmo número, o mesmo erro e as mesmas consultas, na mesma ordem.
func Comparar(t *testing.T, cenarios []Cenario, novo, antigo func(tx pgx.Tx, informado *int64) (int64, error)) {
	t.Helper()
	for _, c := range cenarios {
		t.Run(c.Nome, func(t *testing.T) {
			a, b := Rodar(c, antigo), Rodar(c, novo)
			if a.Numero != b.Numero {
				t.Errorf("número: antigo %d, novo %d", a.Numero, b.Numero)
			}
			if !reflect.DeepEqual(a.Err, b.Err) && !(errors.Is(b.Err, a.Err)) {
				t.Errorf("erro: antigo %v, novo %v", a.Err, b.Err)
			}
			if !reflect.DeepEqual(a.Chamadas, b.Chamadas) {
				t.Errorf("consultas diferentes:\nantigo %d: %+v\nnovo   %d: %+v", len(a.Chamadas), a.Chamadas, len(b.Chamadas), b.Chamadas)
			}
			if len(a.Chamadas) == 0 {
				t.Errorf("cenário sem nenhuma consulta: o teste não provaria nada")
			}
		})
	}
}

// Cenarios devolve os cenários comuns às duas numerações. consumido é o trecho de SQL da conferência extra da NF-e ("" se não houver).
func Cenarios(boom error, consumido string) []Cenario {
	p := func(n int64) *int64 { return &n }
	so := func(ocupados ...int64) func(Chamada, int64) bool {
		return func(c Chamada, n int64) bool {
			if consumido != "" && strings.Contains(c.SQL, consumido) {
				return false
			}
			for _, o := range ocupados {
				if o == n {
					return true
				}
			}
			return false
		}
	}
	mil := make([]int64, 0, 1100)
	for i := int64(1); i <= 1100; i++ {
		mil = append(mil, i)
	}
	cs := []Cenario{
		{Nome: "informado livre", Informado: p(50), Ultimo: 10, Ocupado: so()},
		{Nome: "informado repetido", Informado: p(7), Ultimo: 10, Ocupado: so(7)},
		{Nome: "sem informado, primeiro livre", Ultimo: 10, Ocupado: so()},
		{Nome: "informado zero vale como sem número", Informado: p(0), Ultimo: 10, Ocupado: so()},
		{Nome: "informado negativo vale como sem número", Informado: p(-3), Ultimo: 10, Ocupado: so()},
		{Nome: "só o terceiro livre", Ultimo: 10, Ocupado: so(11, 12)},
		{Nome: "mil ocupados", Ultimo: 0, Ocupado: so(mil...)},
		{Nome: "erro ao travar", Ultimo: 10, Falha: func(c Chamada) error {
			if c.Tipo == "Exec" && strings.Contains(c.SQL, "FOR UPDATE") {
				return boom
			}
			return nil
		}},
		{Nome: "erro na conferência (informado)", Informado: p(5), Falha: func(c Chamada) error {
			if c.Tipo == "QueryRow" && strings.Contains(c.SQL, "SELECT EXISTS") && !strings.Contains(c.SQL, "FROM lojas WHERE id") {
				return boom
			}
			return nil
		}},
		{Nome: "erro na conferência (sem informado)", Falha: func(c Chamada) error {
			if c.Tipo == "QueryRow" && strings.Contains(c.SQL, "SELECT EXISTS") && !strings.Contains(c.SQL, "FROM lojas WHERE id") {
				return boom
			}
			return nil
		}},
		{Nome: "erro ao elevar o contador", Informado: p(5), Falha: func(c Chamada) error {
			if c.Tipo == "Exec" && !strings.Contains(c.SQL, "FOR UPDATE") && !strings.Contains(c.SQL, "INSERT INTO fiscal_lojas") && !strings.Contains(c.SQL, "INSERT INTO nfse_lojas") {
				return boom
			}
			return nil
		}},
		{Nome: "erro ao avançar o contador", Falha: func(c Chamada) error {
			if c.Tipo == "QueryRow" && strings.Contains(c.SQL, "RETURNING ultimo") {
				return boom
			}
			return nil
		}},
	}
	return cs
}
