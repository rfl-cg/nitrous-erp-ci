package agenda

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// registroOrigem descreve de onde uma tarefa pode nascer (AG-14): a tabela, a coluna da loja (vazia: o registro é da empresa toda,
// como o cadastro de itens) e a expressão SQL do caminho da tela do registro, usada no «Ver origem».
type registroOrigem struct {
	tabela string
	loja   string
	link   string
}

var origensRegistro = map[string]registroOrigem{
	"lancamento": {"lancamentos", "loja_id", `'/financeiro/' || CASE o.tipo WHEN 'pagar' THEN 'contas-a-pagar' ELSE 'contas-a-receber' END || '/' || o.id`},
	"compra":     {"compras", "loja_id", `'/estoque/compras-' || CASE o.tipo WHEN 'servico' THEN 'servicos' ELSE 'produtos' END || '/' || o.id || '/editar'`},
	"item":       {"itens", "", `'/itens/' || CASE o.tipo WHEN 'servico' THEN 'servicos' ELSE 'produtos' END || '/' || o.id`},
	"nota":       {"notas_fiscais", "loja_id", `'/fiscal/' || CASE o.modelo WHEN 65 THEN 'nfce' ELSE 'nfe' END || '/' || o.id`},
}

// conferirRegistro garante que o registro existe, é da empresa (RLS) e, quando tem loja, de uma loja a que a pessoa tem acesso.
func conferirRegistro(ctx context.Context, tx pgx.Tx, reg registroOrigem, id uuid.UUID) error {
	var existe bool
	var loja *uuid.UUID
	col := "NULL::uuid"
	if reg.loja != "" {
		col = reg.loja
	}
	err := tx.QueryRow(ctx, `SELECT true, `+col+` FROM `+reg.tabela+` WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&existe, &loja)
	if err == pgx.ErrNoRows {
		return apperr.Invalid(map[string]string{"origem_id": "Registro de origem não encontrado."})
	}
	if err != nil {
		return err
	}
	if loja != nil {
		return perms.RequireLoja(ctx, tx, *loja)
	}
	return nil
}

// ligarOrigens preenche OrigemLink dos itens nascidos de um registro. Registro excluído (ou de loja que a pessoa não vê) fica sem link:
// a tarefa continua, só não leva mais de volta.
func ligarOrigens(ctx context.Context, tx pgx.Tx, itens []AgendaItem) error {
	porTipo := map[string][]uuid.UUID{}
	for _, it := range itens {
		if _, ok := origensRegistro[it.OrigemTipo]; ok && it.OrigemID != nil {
			porTipo[it.OrigemTipo] = append(porTipo[it.OrigemTipo], *it.OrigemID)
		}
	}
	links := map[uuid.UUID]string{}
	for _, tipo := range slices.Sorted(maps.Keys(porTipo)) { // ordem fixa (ROB-79)
		ids := porTipo[tipo]
		reg := origensRegistro[tipo]
		onde := "o.id = ANY($1) AND o.deleted_at IS NULL"
		args := []any{ids}
		if reg.loja != "" {
			lojas, filtrar, err := perms.FiltroLojas(ctx, tx, "todas")
			if err != nil {
				return err
			}
			if filtrar {
				onde += " AND o." + reg.loja + " = ANY($2)"
				args = append(args, lojas)
			}
		}
		rows, err := tx.Query(ctx, `SELECT o.id, `+reg.link+` FROM `+reg.tabela+` o WHERE `+onde, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id uuid.UUID
			var l string
			if err := rows.Scan(&id, &l); err != nil {
				rows.Close()
				return err
			}
			links[id] = l
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	for i := range itens {
		if itens[i].OrigemID != nil && itens[i].Camada == CamadaMeus && !itens[i].Ocupado {
			if _, ehRegistro := origensRegistro[itens[i].OrigemTipo]; ehRegistro {
				itens[i].OrigemLink = links[*itens[i].OrigemID]
			}
		}
	}
	return nil
}

// PorOrigem lista os itens da Agenda ligados a um registro («Tarefas desta conta»): abertos e feitos, de qualquer data.
// Vale para a agenda de quem pede (os próprios e os atribuídos); a loja do registro é conferida como na criação.
func (s *Service) PorOrigem(ctx context.Context, tipo, origem string) ([]AgendaItem, error) {
	if err := perms.Require(ctx, PermVer); err != nil {
		return nil, err
	}
	id, err := uuid.Parse(origem)
	if err != nil {
		return nil, apperr.Invalid(map[string]string{"origem_id": "Identificador inválido."})
	}
	reg, ok := origensRegistro[tipo]
	if !ok {
		return nil, apperr.Invalid(map[string]string{"origem_tipo": "Use lancamento, compra, item ou nota."})
	}
	_, dono, err := perms.Dono(ctx, msgSemDono)
	if err != nil {
		return nil, err
	}
	var out []AgendaItem
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := conferirRegistro(ctx, tx, reg, id); err != nil {
			return err
		}
		lojas, filtrar, err := perms.FiltroLojas(ctx, tx, "todas")
		if err != nil {
			return err
		}
		out, err = s.proprios(ctx, tx, dono, AgendaFiltro{Escopo: EscopoMinhas, OrigemTipo: tipo, OrigemID: id}, time.Time{}, time.Time{}, lojas, filtrar, br.Hoje(), time.Now())
		return err
	})
	if out == nil {
		out = []AgendaItem{}
	}
	return out, err
}
