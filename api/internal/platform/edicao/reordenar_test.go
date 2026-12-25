package edicao

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db/dbtest"
)

type linhaFalsa struct {
	id    uuid.UUID
	ver   time.Time
	ordem int
}

// txFalso é o dbtest.Gravador que aceita todo Exec e responde a todo Query com as linhas dadas (id, versão, ordem).
func txFalso(linhas ...linhaFalsa) *dbtest.Gravador {
	return &dbtest.Gravador{Responder: func(dbtest.Chamada) dbtest.Resposta {
		r := dbtest.Resposta{}
		for _, l := range linhas {
			r.Linhas = append(r.Linhas, []any{l.id, l.ver, l.ordem})
		}
		return r
	}}
}

// sqls são os textos das consultas anotadas, na ordem.
func sqls(tx *dbtest.Gravador) []string {
	var v []string
	for _, c := range tx.Chamadas {
		v = append(v, c.SQL)
	}
	return v
}

func precondicaoDe(linhas []linhaFalsa) PrecondicaoColecao {
	p := PrecondicaoColecao{Ordens: map[string]int{}, Versoes: map[string]time.Time{}}
	for _, l := range linhas {
		p.Ordens[l.id.String()] = l.ordem
		p.Versoes[l.id.String()] = l.ver
	}
	return p
}

func TestReordenarGrava(t *testing.T) {
	agora := time.Now()
	a, b := linhaFalsa{uuid.New(), agora, 1}, linhaFalsa{uuid.New(), agora, 2}
	casos := []struct {
		nome       string
		o          Ordenacao
		consulta   string
		atualizar  string
		ordemFinal []int
	}{
		{"sem filtro, passo 1", Ordenacao{Tabela: "situacoes_compra", Passo: 1},
			`SELECT id, updated_at, ordem FROM situacoes_compra ORDER BY id FOR UPDATE`,
			`UPDATE situacoes_compra SET ordem = $1 WHERE id = $2`, []int{1, 2}},
		{"passo omitido vale 1", Ordenacao{Tabela: "situacoes_financeiro"},
			`SELECT id, updated_at, ordem FROM situacoes_financeiro ORDER BY id FOR UPDATE`,
			`UPDATE situacoes_financeiro SET ordem = $1 WHERE id = $2`, []int{1, 2}},
		{"passo 10 (DRE)", Ordenacao{Tabela: "categorias_dre", Passo: 10},
			`SELECT id, updated_at, ordem FROM categorias_dre ORDER BY id FOR UPDATE`,
			`UPDATE categorias_dre SET ordem = $1 WHERE id = $2`, []int{10, 20}},
		{"com filtro por etapa", Ordenacao{Tabela: "situacoes_pedido", Filtro: "etapa = $1", Args: []any{"venda"}, Passo: 1},
			`SELECT id, updated_at, ordem FROM situacoes_pedido WHERE etapa = $1 ORDER BY id FOR UPDATE`,
			`UPDATE situacoes_pedido SET ordem = $2 WHERE id = $3 AND etapa = $1`, []int{1, 2}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			// A nova ordem inverte os dois registros.
			tx := txFalso(a, b)
			ids := []uuid.UUID{b.id, a.id}
			if err := Reordenar(context.Background(), tx, c.o, ids, precondicaoDe([]linhaFalsa{a, b})); err != nil {
				t.Fatalf("esperava nil, veio %v", err)
			}
			// 0: trava (Exec), 1: consulta (Query), 2..3: UPDATEs (Exec).
			if len(tx.Chamadas) != 4 {
				t.Fatalf("esperava 4 comandos, vieram %d: %v", len(tx.Chamadas), sqls(tx))
			}
			if !strings.Contains(tx.Chamadas[0].SQL, "pg_advisory_xact_lock") || tx.Chamadas[0].Args[0] != c.o.Tabela {
				t.Fatalf("a trava deve usar a tabela como escopo, veio %q %v", tx.Chamadas[0].SQL, tx.Chamadas[0].Args)
			}
			if tx.Chamadas[1].SQL != c.consulta {
				t.Fatalf("consulta = %q, queria %q", tx.Chamadas[1].SQL, c.consulta)
			}
			for i, ids := range [][]any{{ids[0]}, {ids[1]}} {
				if tx.Chamadas[2+i].SQL != c.atualizar {
					t.Fatalf("update = %q, queria %q", tx.Chamadas[2+i].SQL, c.atualizar)
				}
				args := tx.Chamadas[2+i].Args
				want := append(append([]any{}, c.o.Args...), c.ordemFinal[i], ids[0])
				if !reflect.DeepEqual(args, want) {
					t.Fatalf("args do update %d = %v, queria %v", i, args, want)
				}
			}
		})
	}
}

func TestReordenarSemPrecondicaoNaoConfere(t *testing.T) {
	tx := txFalso()
	ids := []uuid.UUID{uuid.New(), uuid.New()}
	if err := Reordenar(context.Background(), tx, Ordenacao{Tabela: "t", Passo: 1}, ids, PrecondicaoColecao{}); err != nil {
		t.Fatal(err)
	}
	// trava + dois UPDATEs, sem a consulta de conferência.
	if len(tx.Chamadas) != 3 {
		t.Fatalf("esperava 3 comandos, vieram %d: %v", len(tx.Chamadas), sqls(tx))
	}
}

func TestReordenarVersaoVelhaDaConflito(t *testing.T) {
	agora := time.Now()
	a, b := linhaFalsa{uuid.New(), agora, 1}, linhaFalsa{uuid.New(), agora, 2}
	pre := precondicaoDe([]linhaFalsa{a, b})
	pre.Versoes[a.id.String()] = agora.Add(-time.Minute) // a tela carregou uma versão velha
	tx := txFalso(a, b)
	err := Reordenar(context.Background(), tx, Ordenacao{Tabela: "t", Passo: 1}, []uuid.UUID{b.id, a.id}, pre)
	e, ok := apperr.As(err)
	if !ok || e.Kind != apperr.KindConflict || e.Code != CodigoVersaoDesatualizada {
		t.Fatalf("esperava o conflito de versão, veio %v", err)
	}
	if len(tx.Chamadas) != 2 {
		t.Fatalf("nada deve ser gravado após o conflito, vieram %v", sqls(tx))
	}
}

func TestReordenarOrdemMudouDaConflito(t *testing.T) {
	agora := time.Now()
	a, b := linhaFalsa{uuid.New(), agora, 1}, linhaFalsa{uuid.New(), agora, 2}
	pre := precondicaoDe([]linhaFalsa{a, b})
	pre.Ordens[a.id.String()] = 7 // outra pessoa já reordenou
	tx := txFalso(a, b)
	err := Reordenar(context.Background(), tx, Ordenacao{Tabela: "t", Passo: 1}, []uuid.UUID{b.id, a.id}, pre)
	if e, ok := apperr.As(err); !ok || e.Code != CodigoVersaoDesatualizada {
		t.Fatalf("esperava o conflito de versão, veio %v", err)
	}
}

func TestReordenarNaoPermutacaoDa422SemTocarNoBanco(t *testing.T) {
	agora := time.Now()
	a, b := linhaFalsa{uuid.New(), agora, 1}, linhaFalsa{uuid.New(), agora, 2}
	// tx nulo: a validação tem de falhar antes de qualquer acesso ao banco.
	err := Reordenar(context.Background(), nil, Ordenacao{Tabela: "t", Passo: 1}, []uuid.UUID{a.id, a.id}, precondicaoDe([]linhaFalsa{a, b}))
	e, ok := apperr.As(err)
	if !ok || e.Kind != apperr.KindInvalid {
		t.Fatalf("esperava erro inválido, veio %v", err)
	}
	if got := e.Fields["ids"]; got != "Informe cada registro da coleção uma única vez." {
		t.Fatalf("mensagem = %q", got)
	}
}

func TestReordenarPropagaErroDoBanco(t *testing.T) {
	// trava ok, primeiro UPDATE falha (sem precondição não há consulta)
	tx := &dbtest.Gravador{}
	tx.Responder = func(dbtest.Chamada) dbtest.Resposta {
		if len(tx.Chamadas) == 2 {
			return dbtest.Resposta{Erro: errors.New("falha do banco")}
		}
		return dbtest.Resposta{}
	}
	err := Reordenar(context.Background(), tx, Ordenacao{Tabela: "t", Passo: 1}, []uuid.UUID{uuid.New()}, PrecondicaoColecao{})
	if err == nil || err.Error() != "falha do banco" {
		t.Fatalf("esperava o erro do banco, veio %v", err)
	}
}
