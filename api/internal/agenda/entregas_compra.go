package agenda

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/comprascegas"
	"nitrous/api/internal/platform/perms"
)

// COM-04: a camada «Entregas de compra» mostra a previsão de entrega das compras de produtos que ainda têm mercadoria por chegar
// (a mesma conta da lista a chegar: app_compra_com_saldo). A compra atrasada aparece no dia previsto, marcada como atrasada.
// Só leitura: a data muda na compra (Estoque › Compras). A mesma camada leva os prazos das cotações (AG-09b, cotacoes_prazo.go).

type provedorEntregasCompra struct{}

func (provedorEntregasCompra) Camada() InfoCamada {
	return InfoCamada{CamadaCompras, "Entregas de compra", "estoque.compras.ver|estoque.cotacoes.ver"}
}

func (provedorEntregasCompra) Itens(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	entregas, err := entregasDeCompra(ctx, tx, f)
	if err != nil {
		return nil, err
	}
	prazos, err := prazosDeCotacao(ctx, tx, f)
	if err != nil {
		return nil, err
	}
	return append(entregas, prazos...), nil
}

func entregasDeCompra(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	if !perms.Has(ctx, "estoque.compras.ver") {
		return nil, nil
	}
	c := &consulta{}
	c.Raw("c.deleted_at IS NULL")
	c.Raw("app_compra_com_saldo(c.id)")
	c.intervalo("a.prevista_em", f)
	c.lojas("c.loja_id", f)
	// PERM-06: a compra de outra pessoa (escopo «compras» ligado pela empresa) não aparece na agenda
	pred, err := acesso.Escopo(ctx, tx, acesso.DomCompras, acesso.OpVer)
	if err != nil {
		return nil, err
	}
	if cond := pred.SQL("c", c.Param); cond != "" {
		c.Raw(cond)
	}
	// O link direto ao documento é o formulário de edição: só para quem o botão «Editar» da compra aparece (mesmas condições da tela).
	editavel := "false"
	if perms.Has(ctx, "estoque.compras.editar") {
		editavel = `s.permite_edicao AND NOT EXISTS (SELECT 1 FROM devolucoes_compra d WHERE d.compra_id = c.id)
			AND NOT EXISTS (SELECT 1 FROM compra_recebimentos r WHERE r.compra_id = c.id AND r.estornado_em IS NULL)`
		if cega := comprascegas.ForaSQL(ctx); cega != "" {
			editavel += " AND " + cega
		}
	}
	rows, err := tx.Query(ctx, `SELECT a.prevista_em, c.id, c.numero, coalesce(p.razao_social, p.nome, ''), a.confirmado_em IS NOT NULL, `+editavel+`
		FROM compra_acompanhamento a JOIN compras c ON c.id = a.compra_id JOIN pessoas p ON p.id = c.fornecedor_id
		JOIN situacoes_compra s ON s.id = c.situacao_id
		WHERE `+c.where()+` ORDER BY a.prevista_em, c.numero LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type compra struct {
		id         uuid.UUID
		numero     int64
		fornecedor string
		confirmada bool
		editavel   bool
	}
	porDia := map[string][]compra{}
	for rows.Next() {
		var d time.Time
		var x compra
		if err := rows.Scan(&d, &x.id, &x.numero, &x.fornecedor, &x.confirmada, &x.editavel); err != nil {
			return nil, err
		}
		k := d.Format(time.DateOnly)
		porDia[k] = append(porDia[k], x)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	chaves := make([]string, 0, len(porDia))
	for k := range porDia {
		chaves = append(chaves, k)
	}
	sort.Strings(chaves)
	hoje := br.Hoje()
	var out []AgendaItem
	for _, k := range chaves {
		cs := porDia[k]
		dia := br.DataISOOu(k, time.Time{})
		ini, d := diaTodo(dia)
		it := AgendaItem{Tipo: "compra_entrega", Inicio: ini, DiaTodo: true, Dia: d, Quantidade: len(cs), Atrasado: d < hoje, Link: "/estoque/compras-produtos"}
		if len(cs) == 1 {
			it.ID = "compra:" + cs[0].id.String() + ":entrega"
			it.Titulo = fmt.Sprintf("Entrega da compra nº %d", cs[0].numero)
			it.Subtitulo = cs[0].fornecedor
			if cs[0].confirmada {
				it.Subtitulo += " · confirmada pelo fornecedor"
			}
		} else {
			it.ID = "compras:" + d + ":entrega"
			it.Titulo = fmt.Sprintf("%d entregas de compra", len(cs))
			it.Subtitulo = cs[0].fornecedor + fmt.Sprintf(" e mais %d", len(cs)-1)
		}
		if it.Atrasado {
			it.Link = "/estoque/compras-produtos/atrasadas"
		}
		if len(cs) == 1 && cs[0].editavel {
			it.Link = "/estoque/compras-produtos/" + cs[0].id.String() + "/editar" // o documento (a mesma rota de agenda/origem.go)
		}
		out = append(out, it)
	}
	return out, nil
}
