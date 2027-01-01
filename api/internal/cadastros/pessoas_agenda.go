package cadastros

import (
	"context"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// OrdemAgenda (sort=agenda) é a ordem da lista telefônica: pela inicial sem acento, o que não começa por letra em «#» no fim.
// A mesma regra da tela (apps/web/src/ui/celular/grupos.ts, `inicial`).
const OrdemAgenda = "agenda"

var (
	colunaNome  = "ltrim(" + busca.SemAcento("p.nome") + ")"
	colunaLetra = "(CASE WHEN " + colunaNome + " ~ '^[a-z]' THEN upper(left(" + colunaNome + ", 1)) ELSE '#' END)"
)

// LetraDoCadastro é uma letra do índice da lista, com quantos cadastros começam por ela.
type LetraDoCadastro struct {
	Letra string `json:"letra" doc:"A a Z, ou # para o que não começa por letra"`
	Total int    `json:"total"`
}

// LetrasDoCadastro é o índice da lista em ordem de agenda (sort=agenda), na ordem em que as linhas vêm.
type LetrasDoCadastro struct {
	Letras []LetraDoCadastro `json:"letras"`
	Total  int               `json:"total"`
}

// Letras conta os cadastros por inicial, com as mesmas permissões, alcance e filtros da lista. Só contagens: não é leitura de dado pessoal.
func (s *Service) Letras(ctx context.Context, papel Papel, f Filtro) (LetrasDoCadastro, error) {
	out := LetrasDoCadastro{Letras: []LetraDoCadastro{}}
	if f.Q != "" { // a busca por texto tem lista própria, por relevância
		return out, apperr.Invalid(map[string]string{"q": "O índice por letra não se aplica à busca por texto."})
	}
	q, err := s.prepararLista(ctx, papel, f)
	if err != nil {
		return out, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// x:ok sql: colunaLetra é fixa do pacote; a origem é a da lista, com os filtros em $n
		rows, err := tx.Query(ctx, "SELECT letra, count(*)::int FROM (SELECT "+colunaLetra+" AS letra"+q.origem(q.c.Onde)+") t GROUP BY letra ORDER BY letra = '#', letra", q.c.Args...)
		if err != nil {
			return err
		}
		letras, err := pgx.CollectRows(rows, pgx.RowToStructByPos[LetraDoCadastro])
		for _, l := range letras {
			out.Letras, out.Total = append(out.Letras, l), out.Total+l.Total
		}
		return err
	})
	return out, err
}

// cortesDasCompras devolve o que das vendas (pedidos pd) e das contas a receber (lançamentos l) a pessoa alcança: as lojas
// (paramLojas, o mesmo `$n` da situação financeira) e o escopo de registro (PERM-05), como nas telas de vendas e de contas. Os
// parâmetros entram em c com uma condição sempre verdadeira, para a contagem, que não os usa, também os tipar.
func (s *Service) cortesDasCompras(ctx context.Context, c *db.Condicoes, paramLojas string) (vendas, contas string, err error) {
	if paramLojas != "" {
		vendas, contas = " AND pd.loja_id = ANY("+paramLojas+")", " AND l.loja_id = ANY("+paramLojas+")"
	}
	var escVendas, escContas acesso.Predicado
	if err = s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if escVendas, err = acesso.Escopo(ctx, tx, acesso.DomVendas, acesso.OpVer); err != nil {
			return err
		}
		escContas, err = acesso.Escopo(ctx, tx, acesso.DomReceber, acesso.OpVer)
		return err
	}); err != nil {
		return "", "", err
	}
	param := func(v any) string {
		p := c.Param(v)
		c.Raw(p + "::uuid[] IS NOT NULL")
		return p
	}
	if x := escVendas.SQL("pd", param); x != "" {
		vendas += " AND " + x
	}
	if x := escContas.SQL("l", param); x != "" {
		contas += " AND " + x
	}
	return vendas, contas, nil
}

// comprasSQL são as colunas «última compra» e «saldo vencido» da lista de clientes, com os cortes de cortesDasCompras. Quem não
// pode ver vendas não recebe a data; quem não vê crédito não recebe o saldo.
func comprasSQL(ctx context.Context, corteVendas, corteContas string) (ultima, vencido string) {
	ultima, vencido = "''::text", "''::text"
	if perms.Has(ctx, "vendas.vendas.ver") {
		ultima = "coalesce((SELECT max(pd.data_venda)::text FROM pedidos pd WHERE pd.cliente_id = p.id AND pd.etapa = 'venda' AND pd.deleted_at IS NULL" + corteVendas + "), '')"
	}
	if !acesso.Restrito(ctx, acesso.ClasseCredito) {
		vencido = "coalesce((SELECT nullif(sum(greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0)), 0)::numeric(14,2)::text " + recebiveisSQL +
			" AND NOT sf.quitado AND l.vencimento < (now() AT TIME ZONE 'America/Sao_Paulo')::date" + corteContas + "), '')"
	}
	return ultima, vencido
}
