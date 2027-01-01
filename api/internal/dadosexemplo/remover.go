package dadosexemplo

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/vendas"
)

// marcaLida é uma marca com o estado atual do registro dela.
type marcaLida struct {
	chave, entidade string
	id              uuid.UUID
	mudou           bool // a linha de hoje não é a da carga (a pessoa mexeu)
	sumiu           bool // a pessoa já apagou o registro
}

func (s *Service) lerMarcas(ctx context.Context) ([]marcaLida, error) {
	var out []marcaLida
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// a impressão atual usa as mesmas expressões de fixarImpressoes; x:ok sql: constantes do pacote, sem dado de fora
		rows, err := tx.Query(ctx, `
			SELECT d.chave, d.entidade, x.id, d.impressao, x.deleted_at IS NOT NULL, `+impressaoPessoa+`, d.criado_em FROM dados_exemplo d JOIN pessoas x ON x.id = d.pessoa_id
			UNION ALL
			SELECT d.chave, d.entidade, x.id, d.impressao, x.deleted_at IS NOT NULL, `+impressaoItem+`, d.criado_em FROM dados_exemplo d JOIN itens x ON x.id = d.item_id
			UNION ALL
			SELECT d.chave, d.entidade, x.id, d.impressao, x.deleted_at IS NOT NULL, `+impressaoPedido+`, d.criado_em FROM dados_exemplo d JOIN pedidos x ON x.id = d.pedido_id
			UNION ALL
			SELECT d.chave, d.entidade, x.id, d.impressao, x.deleted_at IS NOT NULL, `+impressaoLancamento+`, d.criado_em FROM dados_exemplo d JOIN lancamentos x ON x.id = d.lancamento_id
			ORDER BY 7 DESC, 1`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m marcaLida
			var guardada, atual string
			var criado time.Time
			if err := rows.Scan(&m.chave, &m.entidade, &m.id, &guardada, &m.sumiu, &atual, &criado); err != nil {
				return err
			}
			// impressão vazia = a carga parou antes de tirá-la (queda do servidor): vale como «não mexido»
			m.mudou = guardada != "" && guardada != atual
			out = append(out, m)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) soltar(ctx context.Context, chave string) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM dados_exemplo WHERE chave = $1`, chave)
		return err
	})
}

// itemUsado diz se o produto já foi usado em algo que não é de exemplo: venda ou compra viva, ou movimento de estoque que não é
// o saldo inicial nem de uma venda de exemplo.
func (s *Service) itemUsado(ctx context.Context, id uuid.UUID, vendasExemplo []uuid.UUID) (bool, error) {
	var usado bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT
			EXISTS (SELECT 1 FROM pedido_itens pi JOIN pedidos p ON p.id = pi.pedido_id WHERE pi.item_id = $1 AND p.deleted_at IS NULL)
			OR EXISTS (SELECT 1 FROM compra_itens ci JOIN compras c ON c.id = ci.compra_id WHERE ci.item_id = $1 AND c.deleted_at IS NULL)
			OR EXISTS (SELECT 1 FROM estoque_movimentos m WHERE m.item_id = $1 AND m.origem <> 'saldo_inicial' AND (m.origem_id IS NULL OR m.origem_id <> ALL($2)))`,
			id, vendasExemplo).Scan(&usado)
	})
	return usado, err
}

// pessoaUsada: o cadastro já aparece em venda, conta ou compra viva que não é de exemplo (as de exemplo já foram removidas antes).
func (s *Service) pessoaUsada(ctx context.Context, id uuid.UUID) (bool, error) {
	var usado bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT
			EXISTS (SELECT 1 FROM pedidos WHERE cliente_id = $1 AND deleted_at IS NULL)
			OR EXISTS (SELECT 1 FROM lancamentos WHERE pessoa_id = $1 AND deleted_at IS NULL)
			OR EXISTS (SELECT 1 FROM compras WHERE fornecedor_id = $1 AND deleted_at IS NULL)`, id).Scan(&usado)
	})
	return usado, err
}

func (s *Service) tipoDoLancamento(ctx context.Context, id uuid.UUID) (string, error) {
	var tipo string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT tipo FROM lancamentos WHERE id = $1`, id).Scan(&tipo)
	})
	return tipo, err
}

// Remover apaga só o que a carga criou e a pessoa não mexeu. O que foi alterado fica (e deixa de ser de exemplo); o que já foi usado
// em algo real é só inativado; o que não der para tirar agora (período fechado, situação travada) fica marcado, com o motivo.
func (s *Service) Remover(ctx context.Context) (ResultadoRemocaoExemplo, error) {
	tenant, err := s.tenantDo(ctx)
	if err != nil {
		return ResultadoRemocaoExemplo{}, err
	}
	if err := exigirTodas(ctx, PermissoesRemocao()); err != nil { // permissão antes de qualquer leitura
		return ResultadoRemocaoExemplo{}, err
	}
	liberar, err := s.travar(tenant)
	if err != nil {
		return ResultadoRemocaoExemplo{}, err
	}
	defer liberar()
	ctx = eventos.SemEventos(ctx) // a remoção também não avisa ninguém (a carga não avisou)

	marcas, err := s.lerMarcas(ctx)
	if err != nil {
		return ResultadoRemocaoExemplo{}, err
	}
	out := ResultadoRemocaoExemplo{Impedidos: []string{}}
	var vivas []marcaLida
	vendasExemplo := []uuid.UUID{} // não nulo: «<> ALL(NULL)» nunca é verdadeiro
	for _, m := range marcas {
		if m.entidade == EntVenda {
			vendasExemplo = append(vendasExemplo, m.id)
		}
		switch {
		case m.sumiu: // a pessoa já apagou: só a marca sobra
			if err := s.soltar(ctx, m.chave); err != nil {
				return out, err
			}
		case m.mudou: // a pessoa mexeu: o registro passa a ser dela
			out.Mantidos.soma(m.entidade)
			if err := s.soltar(ctx, m.chave); err != nil {
				return out, err
			}
		default:
			vivas = append(vivas, m)
		}
	}
	// a ordem importa: quem depende primeiro (vendas, contas), depois os produtos e cadastros que elas usavam
	for _, ent := range []string{EntVenda, EntLancamento, EntProduto, EntCliente, EntFornecedor} {
		for _, m := range vivas {
			if m.entidade != ent {
				continue
			}
			if err := s.removerUma(ctx, m, vendasExemplo, &out); err != nil {
				return out, err
			}
		}
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out.Status, err = lerStatus(ctx, tx)
		return err
	})
	return out, err
}

// removerUma tira um registro. Erro de regra do módulo (período fechado, situação que não deixa excluir…) vira «impedido» e a
// remoção segue; só erro inesperado (banco) interrompe.
func (s *Service) removerUma(ctx context.Context, m marcaLida, vendasExemplo []uuid.UUID, out *ResultadoRemocaoExemplo) error {
	impedir := func(err error) error {
		if apperr.EhInfra(err) {
			return err
		}
		out.Impedidos = append(out.Impedidos, fmt.Sprintf("%s (%s): %s", m.chave, m.entidade, err.Error()))
		return nil
	}
	switch m.entidade {
	case EntVenda:
		if _, err := s.vendas.Excluir(ctx, vendas.Venda, []uuid.UUID{m.id}); err != nil {
			return impedir(err)
		}
		out.Removidos.soma(m.entidade)
	case EntLancamento:
		tipo, err := s.tipoDoLancamento(ctx, m.id)
		if err != nil {
			return err
		}
		if _, err := s.financeiro.Excluir(ctx, tipo, []uuid.UUID{m.id}); err != nil {
			return impedir(err)
		}
		out.Removidos.soma(m.entidade)
	case EntProduto:
		usado, err := s.itemUsado(ctx, m.id, vendasExemplo)
		if err != nil {
			return err
		}
		inativar := func() error {
			_, err := s.itens.EmMassa(ctx, itens.Produto, itens.AcaoEmMassaItens{IDs: []uuid.UUID{m.id}, Acao: "inativar"})
			return err
		}
		switch {
		case usado:
			if err := inativar(); err != nil {
				return impedir(err)
			}
			out.Inativados.soma(m.entidade)
		default:
			if err := s.itens.Excluir(ctx, itens.Produto, m.id); err != nil {
				// não dá para excluir (ex.: entrou num kit): inativa, que tira das telas sem perder nada
				if err2 := inativar(); err2 != nil {
					return impedir(err)
				}
				out.Inativados.soma(m.entidade)
				break
			}
			out.Removidos.soma(m.entidade)
		}
	case EntCliente, EntFornecedor:
		papel := cadastros.Cliente
		if m.entidade == EntFornecedor {
			papel = cadastros.Fornecedor
		}
		usado, err := s.pessoaUsada(ctx, m.id)
		if err != nil {
			return err
		}
		inativar := func() error {
			_, err := s.cadastros.EmMassa(ctx, papel, cadastros.AcaoEmMassa{IDs: []uuid.UUID{m.id}, Acao: "inativar"})
			return err
		}
		switch {
		case usado:
			if err := inativar(); err != nil {
				return impedir(err)
			}
			out.Inativados.soma(m.entidade)
		default:
			if err := s.cadastros.Excluir(ctx, papel, m.id); err != nil {
				if err2 := inativar(); err2 != nil {
					return impedir(err)
				}
				out.Inativados.soma(m.entidade)
				break
			}
			out.Removidos.soma(m.entidade)
		}
	}
	return s.soltar(ctx, m.chave)
}
