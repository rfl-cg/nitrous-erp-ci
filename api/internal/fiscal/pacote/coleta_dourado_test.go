package pacote

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db/dbtest"
)

// DUP-262: a contagem do pacote somada a partir de respostas fixas. Os eventos das NF-e/NFC-e e as inutilizações passam pelo mesmo
// laço «modelo, quantidade, bytes»; os valores abaixo são potências distintas para cada parcela aparecer no total (regra 11).
func respostasDaContagem(c dbtest.Chamada) dbtest.Resposta {
	switch {
	case c.Tipo == "Query" && strings.Contains(c.SQL, "FROM notas_fiscais n WHERE"):
		return dbtest.Resposta{Linhas: [][]any{{int16(55), 2, int64(100), 0, 0}, {int16(65), 3, int64(200), 0, 0}}}
	case strings.Contains(c.SQL, "FROM nota_eventos e"):
		return dbtest.Resposta{Linhas: [][]any{{int16(55), 1, int64(1000)}, {int16(65), 2, int64(2000)}}}
	case strings.Contains(c.SQL, "FROM fiscal_inutilizacoes i"):
		return dbtest.Resposta{Linhas: [][]any{{int16(55), 4, int64(10000)}, {int16(65), 8, int64(20000)}}}
	case strings.Contains(c.SQL, "n.xml_evento"):
		return dbtest.Resposta{Valores: []any{16, int64(400000)}}
	case strings.Contains(c.SQL, "FROM notas_servico n"):
		return dbtest.Resposta{Valores: []any{5, int64(300), 0, 0}}
	case strings.Contains(c.SQL, "FROM notas_compras c"):
		return dbtest.Resposta{Valores: []any{6, int64(400), 0}}
	}
	return dbtest.Resposta{Erro: errors.New("consulta inesperada: " + c.SQL)}
}

func TestContarSomaEventosEInutilizacoes(t *testing.T) {
	mes := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	casos := []struct {
		nome    string
		c       Conteudo
		bytes   int64
		eventos int
	}{
		{"só NF-e", Conteudo{NFe: true}, 100 + 1000 + 10000, 5},
		{"só NFC-e", Conteudo{NFCe: true}, 200 + 2000 + 20000, 10},
		{"tudo", Conteudo{NFe: true, NFCe: true, NFSe: true, Recebidas: true}, 100 + 200 + 300 + 400 + 1000 + 2000 + 10000 + 20000 + 400000, 31},
		{"nada", Conteudo{}, 0, 0},
	}
	for _, caso := range casos {
		g := &dbtest.Gravador{Responder: respostasDaContagem}
		out, err := contar(context.Background(), g, mes, nil, false, caso.c)
		if err != nil {
			t.Fatalf("%s: %v", caso.nome, err)
		}
		// as quantidades por modelo somam sempre; os bytes, só do que está marcado
		if out.EventosNFe != 5 || out.EventosNFCe != 10 || out.EventosNFSe != 16 {
			t.Errorf("%s: eventos %d/%d/%d", caso.nome, out.EventosNFe, out.EventosNFCe, out.EventosNFSe)
		}
		if out.Bytes != caso.bytes/5 || out.TotalEventos != caso.eventos { // o ZIP estimado é um quinto do XML
			t.Errorf("%s: bytes %d (quer %d), total de eventos %d (quer %d)", caso.nome, out.Bytes, caso.bytes/5, out.TotalEventos, caso.eventos)
		}
		var ordem []string
		for _, ch := range g.Chamadas {
			for _, tabela := range []string{"FROM nota_eventos e", "FROM fiscal_inutilizacoes i", "FROM notas_fiscais n WHERE", "FROM notas_servico n", "FROM notas_compras c"} {
				if strings.Contains(ch.SQL, tabela) {
					ordem = append(ordem, ch.Tipo+" "+tabela)
					break
				}
			}
		}
		quer := []string{"Query FROM notas_fiscais n WHERE", "QueryRow FROM notas_servico n", "QueryRow FROM notas_compras c",
			"Query FROM nota_eventos e", "Query FROM fiscal_inutilizacoes i", "QueryRow FROM notas_servico n"}
		if !reflect.DeepEqual(ordem, quer) {
			t.Errorf("%s: consultas %v", caso.nome, ordem)
		}
	}
}

// txLinhasRuins entrega, na consulta escolhida, linhas que falham no Scan ou no fim; o resto é o Gravador.
type txLinhasRuins struct {
	*dbtest.Gravador
	tabela string
	linhas *linhasRuins
}

func (t txLinhasRuins) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if strings.Contains(sql, t.tabela) {
		return t.linhas, nil
	}
	return t.Gravador.Query(ctx, sql, args...)
}

type linhasRuins struct {
	pgx.Rows
	noScan, noFim error
	lidas         int
	fechada       bool
}

func (r *linhasRuins) Next() bool        { r.lidas++; return r.noScan != nil && r.lidas == 1 }
func (r *linhasRuins) Scan(...any) error { return r.noScan }
func (r *linhasRuins) Close()            { r.fechada = true }
func (r *linhasRuins) Err() error        { return r.noFim }

func TestContarDevolveOErroDosEventosEDasInutilizacoes(t *testing.T) {
	falha := errors.New("falha do banco")
	for _, tabela := range []string{"FROM nota_eventos e", "FROM fiscal_inutilizacoes i"} {
		// na própria consulta
		g := &dbtest.Gravador{Responder: func(c dbtest.Chamada) dbtest.Resposta {
			if strings.Contains(c.SQL, tabela) {
				return dbtest.Resposta{Erro: falha}
			}
			return respostasDaContagem(c)
		}}
		if _, err := contar(context.Background(), g, time.Now(), nil, false, Conteudo{}); err != falha {
			t.Errorf("%s, consulta: %v", tabela, err)
		}
		for nome, linhas := range map[string]*linhasRuins{"scan": {noScan: falha}, "fim": {noFim: falha}} {
			tx := txLinhasRuins{&dbtest.Gravador{Responder: respostasDaContagem}, tabela, linhas}
			if _, err := contar(context.Background(), tx, time.Now(), nil, false, Conteudo{}); err != falha {
				t.Errorf("%s, %s: %v", tabela, nome, err)
			}
			if !linhas.fechada {
				t.Errorf("%s, %s: linhas abertas", tabela, nome)
			}
		}
	}
}
