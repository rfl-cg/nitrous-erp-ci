package rotas

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/ciclo"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Sugestão de pedido (CRM de campo, fase 2): o que o cliente costuma levar, o que faltou no último pedido e o que clientes parecidos
// levam, com a quantidade ajustada ao saldo da loja. Só lê; o pedido em si segue o fluxo do Modo vendedor (a tela preenche o carrinho).

// Como no catálogo de campo, o preço de produto vem da tabela padrão (na loja com tabela própria, o dela: itens.PrecoNaLojaSQL).
// Serviços usam valor_venda.
const precoSugestao = `coalesce((SELECT ip.valor FROM item_precos ip JOIN tabelas_preco tp ON tp.id = ip.tabela_id WHERE ip.item_id = i.id AND tp.ativo ORDER BY tp.padrao DESC, tp.nome LIMIT 1), i.valor_venda)`

const (
	maxSugestoes    = 20
	parecidosDias   = 90
	parecidosMinCli = 5   // clientes parecidos necessários para a comparação valer
	parecidosMinQtd = 3   // clientes parecidos que levam o item, no mínimo
	parecidosMinPct = 40  // e no mínimo este % deles
	cicloFolga      = 0.8 // o item entra em «costuma levar» a partir de 80% do ciclo dele
)

type histItem struct {
	itemID, paiID         uuid.UUID
	nome, unidade, codigo string
	grupo                 *uuid.UUID
	vezes, vezes90        int
	datas                 []time.Time // datas diferentes em que o item foi levado
	ultima                time.Time
	ultimaQtd, mediaQtd   decimal.Decimal
	naUltima              bool
	saldo                 *decimal.Decimal
	movimenta             bool
	preco                 *decimal.Decimal
}

func qtdTxt(d decimal.Decimal) string { return d.Round(3).String() }

func arredondaQtd(d decimal.Decimal) decimal.Decimal {
	if d.LessThan(decimal.NewFromInt(1)) {
		return d.Round(3)
	}
	return d.Round(0)
}

// ajustaEstoque limita a quantidade ao saldo da loja: sem saldo o item fica na lista, mas sem marca.
func ajustaEstoque(q decimal.Decimal, saldo *decimal.Decimal, movimenta bool) (out decimal.Decimal, sem, limitado bool) {
	if saldo == nil || !movimenta {
		return q, false, false
	}
	if saldo.Sign() <= 0 {
		return decimal.Zero, true, false
	}
	if q.GreaterThan(*saldo) {
		l := saldo.Floor()
		if l.Sign() <= 0 {
			l = *saldo
		}
		return l.Round(3), false, true
	}
	return q, false, false
}

func (s *Service) SugestaoPedido(ctx context.Context, fl FiltroSugestao) (SugestaoPedido, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return SugestaoPedido{}, err
	}
	if fl.Origem != "" && fl.Origem != "costuma_levar" && fl.Origem != "faltou" && fl.Origem != "parecidos" {
		return SugestaoPedido{}, apperr.Invalid(map[string]string{"origem": "Origem inválida."})
	}
	var out SugestaoPedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := clienteDoVendedor(ctx, tx, fl.ClienteID, false); err != nil {
			return err
		}
		var err error
		out, err = s.sugestaoPedido(ctx, tx, fl.ClienteID, fl.Origem)
		return err
	})
	return out, err
}

func (s *Service) sugestaoPedido(ctx context.Context, tx pgx.Tx, cliente uuid.UUID, origem string) (SugestaoPedido, error) {
	hoje := br.DataEm(s.agora())
	loja := authctx.Atual(ctx).LojaID
	out := SugestaoPedido{ClienteID: cliente, Itens: []SugestaoItem{}, GeradoEm: s.agora().UTC(), LojaSemSaldo: loja == uuid.Nil, FiltroOrigem: origem, TotalSugerido: "0.00"}
	var cidade string
	err := tx.QueryRow(ctx, `SELECT p.nome, coalesce(e.cidade, '')
		FROM pessoas p `+endereco.Lateral("e", "p.id", endereco.Cidade)+` WHERE p.id = $1 AND p.papel = 'cliente' AND p.deleted_at IS NULL`, cliente).Scan(&out.Nome, &cidade)
	if err == pgx.ErrNoRows {
		return out, apperr.NotFound("Cliente")
	}
	if err != nil {
		return out, err
	}
	if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM pedidos WHERE cliente_id = $1 AND etapa = 'venda' AND deleted_at IS NULL AND data_venda >= $2::date - $3::int`, cliente, hoje, historicoDias).Scan(&out.Compras); err != nil {
		return out, err
	}

	propria, err := itens.TabelaPropriaTx(ctx, tx, loja)
	if err != nil {
		return out, err
	}

	// o histórico do cliente por item (180 dias), com o saldo na loja atual
	preco, args := itens.PrecoNaLojaSQL(propria, "i.id", precoSugestao, []any{cliente, hoje, historicoDias, naoLevouDias, num.UUIDOuNil(loja)})
	// x:ok sql: preco é literal mais o $n de db.Condicoes (itens.PrecoNaLojaSQL)
	rows, err := tx.Query(ctx, `WITH ped AS (SELECT id, data_venda, created_at FROM pedidos WHERE cliente_id = $1 AND etapa = 'venda' AND deleted_at IS NULL AND data_venda >= $2::date - $3::int),
			ult AS (SELECT id FROM ped ORDER BY data_venda DESC, created_at DESC LIMIT 1)
		SELECT pi.item_id, coalesce(i.pai_id, i.id), i.nome || coalesce(' ' || nullif(i.variacao, ''), ''), coalesce(max(pi.unidade), ''), coalesce(pai.codigo, i.codigo), coalesce(pai.grupo_id, i.grupo_id),
			count(DISTINCT pi.pedido_id)::int, count(DISTINCT pi.pedido_id) FILTER (WHERE p.data_venda >= $2::date - $4::int)::int, array_agg(DISTINCT p.data_venda),
			max(p.data_venda), (array_agg(pi.quantidade ORDER BY p.data_venda DESC, p.created_at DESC))[1], avg(pi.quantidade),
			coalesce(bool_or(pi.pedido_id = (SELECT id FROM ult)), false), i.movimenta_estoque, `+preco+`,
			CASE WHEN $5::uuid IS NULL THEN NULL ELSE (SELECT coalesce(sum(l.atual), 0) FROM item_lojas l WHERE l.item_id = pi.item_id AND l.loja_id = $5) END
		FROM pedido_itens pi JOIN ped p ON p.id = pi.pedido_id JOIN itens i ON i.id = pi.item_id LEFT JOIN itens pai ON pai.id = i.pai_id
		WHERE i.ativo AND i.deleted_at IS NULL AND i.tipo = 'produto'
		GROUP BY pi.item_id, i.id, pai.id`, args...)
	if err != nil {
		return out, err
	}
	var hist []histItem
	for rows.Next() {
		var h histItem
		var saldo, preco *decimal.Decimal
		if err := rows.Scan(&h.itemID, &h.paiID, &h.nome, &h.unidade, &h.codigo, &h.grupo, &h.vezes, &h.vezes90, &h.datas, &h.ultima, &h.ultimaQtd, &h.mediaQtd, &h.naUltima, &h.movimenta, &preco, &saldo); err != nil {
			rows.Close()
			return out, err
		}
		h.saldo, h.preco = saldo, preco
		hist = append(hist, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	hojeT := dataDe(hoje)
	var lista []SugestaoItem
	noPedido := map[uuid.UUID]bool{}
	add := func(h histItem, origem, motivo string, q decimal.Decimal) {
		q, sem, lim := ajustaEstoque(arredondaQtd(q), h.saldo, h.movimenta)
		it := SugestaoItem{ItemID: h.itemID, PaiID: h.paiID, GrupoID: h.grupo, Nome: h.nome, PaiCodigo: h.codigo, Unidade: h.unidade, Origem: origem, Motivo: motivo, Quantidade: qtdTxt(q), Preco: "", SemEstoque: sem, Limitado: lim}
		if h.preco != nil {
			it.Preco = h.preco.StringFixed(2)
		}
		if h.saldo != nil && h.movimenta {
			sd := qtdTxt(*h.saldo)
			it.Saldo = &sd
		}
		if !h.ultima.IsZero() {
			u := fmtData(h.ultima)
			it.UltimaVez = &u
		}
		lista = append(lista, it)
		noPedido[h.itemID] = true
	}
	// «faltou»: levou em 2 ou mais pedidos dos últimos 90 dias e ficou fora do último
	sort.SliceStable(hist, func(i, j int) bool {
		if hist[i].vezes != hist[j].vezes {
			return hist[i].vezes > hist[j].vezes
		}
		return hist[i].ultima.After(hist[j].ultima)
	})
	for _, h := range hist {
		if h.vezes90 >= 2 && !h.naUltima {
			add(h, "faltou", fmt.Sprintf("Comprava %s por pedido · não incluído no último pedido", qtdTxt(arredondaQtd(h.mediaQtd))+" "+h.unidade), h.mediaQtd)
		}
	}
	// «costuma levar»: o ciclo do item diz que está na hora
	for _, h := range hist {
		if noPedido[h.itemID] || h.vezes < 2 {
			continue
		}
		c := int(ciclo.Media(ciclo.IntervalosDias(h.datas)))
		desde := int(hojeT.Sub(h.ultima).Hours() / 24)
		if c > 0 && float64(desde) >= cicloFolga*float64(c) {
			add(h, "costuma_levar", fmt.Sprintf("Comprava %s a cada %d dias · última compra %s", qtdTxt(arredondaQtd(h.ultimaQtd))+" "+h.unidade, c, h.ultima.Format("02/01")), h.ultimaQtd)
		}
	}

	// «parecidos»: o que os clientes da mesma cidade levaram nos últimos 90 dias e este não levou em 180
	if cidade != "" {
		var base int
		// parecidos = clientes da mesma cidade (a do endereço principal) com compra nos últimos 90 dias
		outros := `SELECT DISTINCT p.cliente_id FROM pedidos p JOIN pessoas c ON c.id = p.cliente_id ` + endereco.Lateral("e", "c.id", endereco.Cidade) + `
			WHERE p.etapa = 'venda' AND p.deleted_at IS NULL AND p.cliente_id <> $1 AND p.data_venda >= $2::date - $3::int AND lower(e.cidade) = lower($4)`
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM (`+outros+`) o`, cliente, hoje, parecidosDias, cidade).Scan(&base); err != nil {
			return out, err
		}
		out.Parecidos = base
		if base >= parecidosMinCli {
			preco, args := itens.PrecoNaLojaSQL(propria, "i.id", precoSugestao, []any{cliente, hoje, parecidosDias, cidade, historicoDias, num.UUIDOuNil(loja), parecidosMinQtd, parecidosMinPct, base})
			// x:ok sql: preco é literal mais o $n de db.Condicoes (itens.PrecoNaLojaSQL)
			prows, err := tx.Query(ctx, `WITH outros AS (`+outros+`),
				meu AS (SELECT DISTINCT pi.item_id FROM pedido_itens pi JOIN pedidos p ON p.id = pi.pedido_id WHERE p.cliente_id = $1 AND p.etapa = 'venda' AND p.deleted_at IS NULL AND p.data_venda >= $2::date - $5::int)
				SELECT pi.item_id, coalesce(i.pai_id, i.id), i.nome || coalesce(' ' || nullif(i.variacao, ''), ''), coalesce(max(pi.unidade), ''), coalesce(pai.codigo, i.codigo), coalesce(pai.grupo_id, i.grupo_id), count(DISTINCT p.cliente_id)::int, avg(pi.quantidade),
					i.movimenta_estoque, `+preco+`,
					CASE WHEN $6::uuid IS NULL THEN NULL ELSE (SELECT coalesce(sum(l.atual), 0) FROM item_lojas l WHERE l.item_id = pi.item_id AND l.loja_id = $6) END
				FROM pedido_itens pi JOIN pedidos p ON p.id = pi.pedido_id JOIN outros o ON o.cliente_id = p.cliente_id JOIN itens i ON i.id = pi.item_id LEFT JOIN itens pai ON pai.id = i.pai_id
				WHERE p.etapa = 'venda' AND p.deleted_at IS NULL AND p.data_venda >= $2::date - $3::int AND i.ativo AND i.deleted_at IS NULL AND i.tipo = 'produto'
				  AND pi.item_id NOT IN (SELECT item_id FROM meu)
				GROUP BY pi.item_id, i.id, pai.id
				HAVING count(DISTINCT p.cliente_id) >= $7::int AND count(DISTINCT p.cliente_id) * 100 >= $8::int * $9::int
				ORDER BY count(DISTINCT p.cliente_id) DESC, i.nome LIMIT 8`, args...)
			if err != nil {
				return out, err
			}
			for prows.Next() {
				var h histItem
				var n int
				var saldo, preco *decimal.Decimal
				if err := prows.Scan(&h.itemID, &h.paiID, &h.nome, &h.unidade, &h.codigo, &h.grupo, &n, &h.mediaQtd, &h.movimenta, &preco, &saldo); err != nil {
					prows.Close()
					return out, err
				}
				h.saldo, h.preco = saldo, preco
				if !noPedido[h.itemID] {
					add(h, "parecidos", fmt.Sprintf("%d de %d clientes semelhantes da região compram", n, base), h.mediaQtd)
				}
			}
			prows.Close()
			if err := prows.Err(); err != nil {
				return out, err
			}
		}
	}

	for _, it := range lista {
		out.Totais.Todas++
		switch it.Origem {
		case "costuma_levar":
			out.Totais.CostumaLevar++
		case "faltou":
			out.Totais.Faltou++
		case "parecidos":
			out.Totais.Parecidos++
		}
	}
	total := decimal.Zero
	for _, it := range lista {
		if origem != "" && it.Origem != origem {
			continue
		}
		if len(out.Itens) >= maxSugestoes {
			break
		}
		out.Itens = append(out.Itens, it)
		if !it.SemEstoque && it.Preco != "" {
			total = total.Add(num.DecOuZero(it.Preco).Mul(num.DecOuZero(it.Quantidade)))
		}
	}
	out.TotalSugerido = total.StringFixed(2)
	return out, anexo.PreencherFotos(ctx, tx, out.Itens, func(l *SugestaoItem) (uuid.UUID, **uuid.UUID) { return l.ItemID, &l.FotoID })
}
