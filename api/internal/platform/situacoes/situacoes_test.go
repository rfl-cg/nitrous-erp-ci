package situacoes

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// linha é um pgx.Row que devolve (nome, bloqueado) ou um erro.
type linha struct {
	nome      string
	bloqueado bool
	err       error
}

func (l linha) Scan(dest ...any) error {
	if l.err != nil {
		return l.err
	}
	*(dest[0].(*string)) = l.nome
	*(dest[1].(*bool)) = l.bloqueado
	return nil
}

// falso registra a consulta e os argumentos que recebeu.
type falso struct {
	linha linha
	sql   string
	args  []any
	vezes int
}

func (f *falso) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	f.vezes++
	f.sql, f.args = sql, args
	return f.linha
}

func TestChecarBloqueio(t *testing.T) {
	sit, pessoa, criador := uuid.New(), uuid.New(), uuid.New()
	sessao := authctx.With(context.Background(), authctx.Principal{Tipo: "usuario", UserID: pessoa, LojasDe: pessoa})
	chave := authctx.With(context.Background(), authctx.Principal{Tipo: "chave_api", LojasDe: criador}) // UserID vazio, como na chave de API
	contador := authctx.With(context.Background(), authctx.Principal{Tipo: "contador", ContadorID: uuid.New()})

	casos := []struct {
		nome      string
		ctx       context.Context
		tabela    Tabela
		linha     linha
		consulta  bool // chegou ao banco
		donoAlvo  uuid.UUID
		sqlTem    string
		proibido  string // mensagem esperada do 403
		devolveEr bool
	}{
		{nome: "sessão liberada", ctx: sessao, tabela: Pedido, linha: linha{nome: "Fechado"}, consulta: true, donoAlvo: pessoa, sqlTem: "situacoes_pedido"},
		{nome: "sessão bloqueada no pedido", ctx: sessao, tabela: Pedido, linha: linha{nome: "Fechado", bloqueado: true}, consulta: true, donoAlvo: pessoa,
			sqlTem: "situacoes_pedido", proibido: "Seu grupo não pode alterar a situação de documentos em Fechado."},
		{nome: "sessão bloqueada no lançamento", ctx: sessao, tabela: Lancamento, linha: linha{nome: "Pago", bloqueado: true}, consulta: true, donoAlvo: pessoa,
			sqlTem: "situacoes_financeiro", proibido: "Seu grupo não pode alterar lançamentos em Pago."},
		{nome: "chave de grupo bloqueado na compra vale o criador", ctx: chave, tabela: Compra, linha: linha{nome: "Recebida", bloqueado: true}, consulta: true, donoAlvo: criador,
			sqlTem: "situacoes_compra", proibido: "Seu grupo não pode alterar a situação de compras em Recebida."},
		{nome: "chave de grupo liberado passa", ctx: chave, tabela: Lancamento, linha: linha{nome: "Pago"}, consulta: true, donoAlvo: criador, sqlTem: "situacoes_financeiro"},
		{nome: "contador (sem dono) não consulta", ctx: contador, tabela: Pedido},
		{nome: "sem principal não consulta", ctx: context.Background(), tabela: Compra},
		{nome: "erro do banco sobe", ctx: sessao, tabela: Compra, linha: linha{err: errors.New("falhou")}, consulta: true, donoAlvo: pessoa, sqlTem: "situacoes_compra", devolveEr: true},
		{nome: "tabela desconhecida", ctx: sessao, tabela: Tabela(0), devolveEr: true},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := &falso{linha: c.linha}
			acao := "alterar a situação de documentos"
			if c.tabela == Lancamento {
				acao = "alterar lançamentos"
			} else if c.tabela == Compra {
				acao = "alterar a situação de compras"
			}
			err := ChecarBloqueio(c.ctx, f, c.tabela, sit, acao)
			if (f.vezes > 0) != c.consulta {
				t.Fatalf("consultou o banco = %v, esperado %v", f.vezes > 0, c.consulta)
			}
			if c.consulta {
				if !strings.Contains(f.sql, c.sqlTem) {
					t.Fatalf("SQL sem %s: %s", c.sqlTem, f.sql)
				}
				if f.args[0] != sit || f.args[1] != c.donoAlvo {
					t.Fatalf("argumentos %v, esperado (%v, %v)", f.args, sit, c.donoAlvo)
				}
			}
			switch {
			case c.proibido != "":
				e, ok := apperr.As(err)
				if !ok || e.Kind != apperr.KindForbidden || e.Msg != c.proibido {
					t.Fatalf("erro %v, esperado 403 %q", err, c.proibido)
				}
			case c.devolveEr:
				if err == nil {
					t.Fatal("esperava erro")
				}
				if _, ok := apperr.As(err); ok {
					t.Fatalf("erro de infraestrutura virou apperr: %v", err)
				}
			default:
				if err != nil {
					t.Fatalf("erro inesperado: %v", err)
				}
			}
		})
	}
}

// Os 3 SQL só diferem na tabela: a regra do grupo é a mesma.
func TestSQLsSoDiferemNaTabela(t *testing.T) {
	norm := func(s string) string {
		for _, t := range []string{"situacoes_pedido", "situacoes_financeiro", "situacoes_compra"} {
			s = strings.ReplaceAll(s, t, "TABELA")
		}
		return s
	}
	if norm(sqlPedido) != norm(sqlLancamento) || norm(sqlPedido) != norm(sqlCompra) {
		t.Fatal("os SQL de bloqueio divergem além do nome da tabela")
	}
}
