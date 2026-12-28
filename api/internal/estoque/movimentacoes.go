package estoque

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// FiltroMovimentacoes filtra o livro geral de movimentações de estoque (CEL-12).
type FiltroMovimentacoes struct {
	Periodo
	LojaID       string `query:"loja_id" doc:"Filtra uma loja ou 'todas'"`
	Tipo         string `query:"tipo" enum:"entrada,saida," doc:"entrada ou saida"`
	Origem       string `query:"origem" enum:"ajuste,compra,venda,transferencia,contagem,perda,zerar,devolucao,devolucao_compra,estorno_venda,estorno_compra,estorno_contagem,saldo_inicial,cadastro," doc:"Origem do movimento; 'ajuste' inclui ajuste, perda e estoque zerado"`
	ItemID       string `query:"item_id" doc:"Filtra um produto (e suas variações)"`
	GrupoID      string `query:"grupo_id" doc:"Filtra uma categoria (grupo de produtos)"`
	FornecedorID string `query:"fornecedor_id" doc:"Filtra produtos vinculados a um fornecedor"`
	Q            string `query:"q" maxLength:"120" doc:"Busca por nome, código, código de barras, número do documento ou responsável"`
	Page         int    `query:"page" default:"1" minimum:"1"`
	PerPage      int    `query:"per_page" minimum:"1" maximum:"500"`
}

// MovimentoEstoqueItem é uma linha do livro geral de movimentações de estoque.
type MovimentoEstoqueItem struct {
	ID           uuid.UUID   `json:"id"`
	LojaID       uuid.UUID   `json:"loja_id"`
	LojaNome     string      `json:"loja_nome"`
	ItemID       uuid.UUID   `json:"item_id"`
	ItemNome     string      `json:"item_nome"`
	ItemCodigo   string      `json:"item_codigo"`
	UnidadeSigla string      `json:"unidade_sigla"`
	FotoID       *uuid.UUID  `json:"foto_id,omitempty" required:"false" doc:"Foto principal do produto"`
	Tipo         string      `json:"tipo" enum:"entrada,saida"`
	Quantidade   string      `json:"quantidade"`
	SaldoApos    string      `json:"saldo_apos"`
	CustoUnit    string      `json:"custo_unit,omitempty" doc:"Só com relatorios.custos.ver" sensivel:"custo"`
	CustoTotal   string      `json:"custo_total,omitempty" doc:"Só com relatorios.custos.ver" sensivel:"custo"`
	Origem       string      `json:"origem"`
	OrigemID     **uuid.UUID `json:"origem_id,omitempty" nullable:"true" format:"uuid" doc:"Para venda, estorno de venda e devolução, só com relatorios.custos.ver"`
	OrigemNum    *int64      `json:"origem_numero"`
	Entidade     string      `json:"entidade" doc:"Quem fez ou a contraparte"`
	Descricao    string      `json:"descricao"`
	CriadoEm     time.Time   `json:"criado_em"`
}

// ListarMovimentacoes lista as entradas e saídas de estoque no período, do movimento mais recente ao mais antigo.
func (s *Service) ListarMovimentacoes(ctx context.Context, f FiltroMovimentacoes) (Pagina[MovimentoEstoqueItem], error) {
	if err := perms.Require(ctx, "estoque.movimentacoes.ver"); err != nil {
		return Pagina[MovimentoEstoqueItem]{}, err
	}
	podeVerCustos := perms.PodeVerCustos(ctx)
	de, ate, err := f.limites()
	if err != nil {
		return Pagina[MovimentoEstoqueItem]{}, err
	}
	campos := apperr.Fields{}
	lojaPedida, temLoja := db.IDFiltro(campos, "loja_id", f.LojaID, db.TodasAsLojas)
	itemID, temItem := db.IDFiltro(campos, "item_id", f.ItemID)
	grupoID, temGrupo := db.IDFiltro(campos, "grupo_id", f.GrupoID)
	fornecedorID, temFornecedor := db.IDFiltro(campos, "fornecedor_id", f.FornecedorID)
	if err := campos.Err(); err != nil {
		return Pagina[MovimentoEstoqueItem]{}, err
	}
	page, per := s.paginar(ctx, f.Page, f.PerPage)
	out := Pagina[MovimentoEstoqueItem]{Items: []MovimentoEstoqueItem{}, Page: page, PerPage: per}
	qTexto := strings.TrimSpace(f.Q)

	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if temLoja {
			if err := perms.RequireLoja(ctx, tx, lojaPedida); err != nil {
				return err
			}
		}
		restrito, _, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}

		// Condições sem período (reaproveitadas para ultimo_em quando a página vem vazia).
		conds := []string{"1=1"}
		args := []any{}
		add := func(cond string, val any) {
			args = append(args, val)
			conds = append(conds, fmt.Sprintf(cond, len(args)))
		}
		if temLoja {
			add("m.loja_id = $%d", lojaPedida)
		}
		if restrito != nil {
			add("m.loja_id = ANY($%d::uuid[])", restrito)
		}
		if f.Tipo != "" {
			add("m.tipo = $%d", f.Tipo)
		}
		if f.Origem == "ajuste" {
			conds = append(conds, "m.origem IN ('ajuste', 'perda', 'zerar')")
		} else if f.Origem != "" {
			add("m.origem = $%d", f.Origem)
		}
		if temItem {
			args = append(args, itemID)
			n := len(args)
			conds = append(conds, fmt.Sprintf("(m.item_id = $%d OR i.pai_id = $%d)", n, n))
		}
		if temGrupo {
			add("coalesce(i.grupo_id, pai.grupo_id) = $%d", grupoID)
		}
		if temFornecedor {
			add("EXISTS (SELECT 1 FROM item_fornecedores fo WHERE fo.item_id = coalesce(i.pai_id, i.id) AND fo.fornecedor_id = $%d)", fornecedorID)
		}
		if qTexto != "" {
			like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(qTexto) + "%"
			args = append(args, like)
			n := len(args)
			conds = append(conds, fmt.Sprintf(`(i.nome ILIKE $%d ESCAPE '\' OR i.codigo ILIKE $%d ESCAPE '\' OR coalesce(i.codigo_barras,'') ILIKE $%d ESCAPE '\' OR coalesce(m.entidade, m.ator_nome, '') ILIKE $%d ESCAPE '\' OR coalesce(m.descricao,'') ILIKE $%d ESCAPE '\' OR coalesce(m.origem_numero::text,'') ILIKE $%d ESCAPE '\')`, n, n, n, n, n, n))
		}

		const from = `FROM estoque_movimentos m
			JOIN itens i ON i.id = m.item_id
			LEFT JOIN itens pai ON pai.id = i.pai_id
			JOIN lojas l ON l.id = m.loja_id
			LEFT JOIN unidades u ON u.id = i.unidade_id`

		whereBase := strings.Join(conds, " AND ")
		argsBase := append([]any(nil), args...)

		if de != nil {
			add("m.created_at >= $%d::date", de)
		}
		if ate != nil {
			add("m.created_at < $%d::date", ate)
		}
		where := strings.Join(conds, " AND ")

		if err := tx.QueryRow(ctx, `SELECT count(*) `+from+` WHERE `+where, args...).Scan(&out.Total); err != nil {
			return err
		}
		if out.Total == 0 {
			var ult *time.Time
			if err := tx.QueryRow(ctx, `SELECT max(m.created_at) `+from+` WHERE `+whereBase, argsBase...).Scan(&ult); err != nil {
				return err
			}
			out.UltimoEm = ult
			return nil
		}

		args = append(args, per, (page-1)*per)
		limArg, offArg := len(args)-1, len(args)
		rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT m.id, m.loja_id, l.nome, m.item_id, i.nome, coalesce(i.codigo,''), coalesce(u.sigla,''),
				m.tipo, m.quantidade, m.saldo_apos, m.custo_unit, m.origem, m.origem_id, m.origem_numero,
				coalesce(m.entidade, m.ator_nome, ''), coalesce(m.descricao,''), m.created_at
			`+from+` WHERE `+where+`
			ORDER BY m.created_at DESC, m.id DESC
			LIMIT $%d OFFSET $%d`, limArg, offArg), args...)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var m MovimentoEstoqueItem
			var q, saldo, custo decimal.Decimal
			var origemID *uuid.UUID
			if err := rows.Scan(&m.ID, &m.LojaID, &m.LojaNome, &m.ItemID, &m.ItemNome, &m.ItemCodigo, &m.UnidadeSigla,
				&m.Tipo, &q, &saldo, &custo, &m.Origem, &origemID, &m.OrigemNum, &m.Entidade, &m.Descricao, &m.CriadoEm); err != nil {
				return err
			}
			m.OrigemID = &origemID
			m.Quantidade, m.SaldoApos = q.String(), saldo.String()
			if podeVerCustos {
				m.CustoUnit, m.CustoTotal = s2(custo), s2(q.Mul(custo))
			} else {
				switch m.Origem {
				case "venda", "estorno_venda", "devolucao":
					if origemID != nil {
						m.OrigemID = nil
					}
				}
			}
			out.Items = append(out.Items, m)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return anexo.PreencherFotos(ctx, tx, out.Items, func(m *MovimentoEstoqueItem) (uuid.UUID, **uuid.UUID) { return m.ItemID, &m.FotoID })
	})
	return out, err
}
