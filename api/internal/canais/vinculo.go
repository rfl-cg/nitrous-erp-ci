package canais

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/texto"
)

// Vínculo entre o anúncio do canal e o produto do Nitrous (CV-04).
//
// Automático: o SKU do anúncio (ou da variação) é comparado ao código do produto e, se não achar, ao código de barras (EAN).
// Um produto só: vinculado. Dois ou mais: conflito (nada é ligado; a pessoa escolhe). Nenhum, ou anúncio sem SKU: «precisa de
// vínculo». Produto com variações não recebe vínculo direto: cada variação do anúncio liga a uma variação (item filho) dele.
// O vínculo manual vale mais que o automático e sobrevive à sincronização, inclusive o «desvinculado» de propósito.

const (
	VinculoOK         = "ok"
	VinculoSem        = "sem"
	VinculoDivergente = "divergente" // conflito: mais de um produto com o mesmo SKU, ou variações só em parte ligadas

	OrigemSKU    = "sku"
	OrigemEAN    = "ean"
	OrigemManual = "manual"
)

type resolucao struct {
	item   *uuid.UUID
	origem string
	vinc   string
	motivo string
}

// resolverSKU procura o produto do SKU: primeiro pelo código, depois pelo código de barras.
func resolverSKU(ctx context.Context, tx pgx.Tx, sku string) (resolucao, error) {
	sku = strings.TrimSpace(sku)
	if sku == "" {
		return resolucao{vinc: VinculoSem, motivo: "Anúncio sem SKU: vincule a um produto."}, nil
	}
	for _, campo := range []struct{ coluna, origem string }{{"lower(i.codigo) = lower($1)", OrigemSKU}, {"i.codigo_barras = $1", OrigemEAN}} {
		rows, err := tx.Query(ctx, `SELECT i.id, i.codigo FROM itens i WHERE i.tipo = 'produto' AND i.ativo AND i.deleted_at IS NULL AND NOT i.possui_variacoes AND `+campo.coluna+` ORDER BY i.codigo LIMIT 6`, sku)
		if err != nil {
			return resolucao{}, err
		}
		var ids []uuid.UUID
		var codigos []string
		for rows.Next() {
			var id uuid.UUID
			var cod string
			if err := rows.Scan(&id, &cod); err != nil {
				rows.Close()
				return resolucao{}, err
			}
			ids, codigos = append(ids, id), append(codigos, cod)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return resolucao{}, err
		}
		switch {
		case len(ids) == 1:
			return resolucao{item: &ids[0], origem: campo.origem, vinc: VinculoOK}, nil
		case len(ids) > 1:
			return resolucao{vinc: VinculoDivergente, motivo: fmt.Sprintf("O SKU %s existe em %d produtos (%s): escolha qual vincular.", sku, len(ids), strings.Join(codigos, ", "))}, nil
		}
	}
	return resolucao{vinc: VinculoSem, motivo: fmt.Sprintf("Nenhum produto com o SKU %s: vincule a um produto.", sku)}, nil
}

// vincularAuto liga o anúncio (ou as variações dele) aos produtos pelo SKU, sem tocar no que foi ligado ou desligado à mão.
// Devolve se algo passou a ficar ligado (o chamador então empurra o estoque).
func (s *Service) vincularAuto(ctx context.Context, tx pgx.Tx, anuncio uuid.UUID) (novoVinculo bool, err error) {
	var sku, origem string
	var item *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT sku, vinculo_origem, item_id FROM mkt_anuncios WHERE id = $1`, anuncio).Scan(&sku, &origem, &item); err != nil {
		return false, err
	}
	rows, err := tx.Query(ctx, `SELECT id, sku, vinculo_origem, item_id FROM mkt_variacoes WHERE anuncio_id = $1 ORDER BY ext_variacao_id`, anuncio)
	if err != nil {
		return false, err
	}
	type var_ struct {
		id        uuid.UUID
		sku, orig string
		item      *uuid.UUID
	}
	var vars []var_
	for rows.Next() {
		var v var_
		if err := rows.Scan(&v.id, &v.sku, &v.orig, &v.item); err != nil {
			rows.Close()
			return false, err
		}
		vars = append(vars, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}

	if len(vars) == 0 {
		if origem == OrigemManual {
			return false, nil
		}
		r, err := resolverSKU(ctx, tx, sku)
		if err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, `UPDATE mkt_anuncios SET item_id = $2, vinculo = $3, vinculo_origem = $4, vinculo_motivo = $5 WHERE id = $1`, anuncio, r.item, r.vinc, r.origem, r.motivo); err != nil {
			return false, err
		}
		return r.item != nil && (item == nil || *item != *r.item), nil
	}
	for _, v := range vars {
		if v.orig == OrigemManual {
			continue
		}
		r, err := resolverSKU(ctx, tx, v.sku)
		if err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, `UPDATE mkt_variacoes SET item_id = $2, vinculo = $3, vinculo_origem = $4, vinculo_motivo = $5 WHERE id = $1`, v.id, r.item, r.vinc, r.origem, r.motivo); err != nil {
			return false, err
		}
		if r.item != nil && (v.item == nil || *v.item != *r.item) {
			novoVinculo = true
		}
	}
	return novoVinculo, s.resumirVinculo(ctx, tx, anuncio)
}

// resumirVinculo calcula o vínculo do anúncio com variações a partir das variações (as marcadas «não enviar» ficam de fora).
func (s *Service) resumirVinculo(ctx context.Context, tx pgx.Tx, anuncio uuid.UUID) error {
	var total, ok, conflito int
	if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE vinculo = 'ok'), count(*) FILTER (WHERE vinculo = 'divergente')
		FROM mkt_variacoes WHERE anuncio_id = $1 AND envia`, anuncio).Scan(&total, &ok, &conflito); err != nil {
		return err
	}
	vinc, motivo := VinculoOK, ""
	switch {
	case total == 0:
		vinc, motivo = VinculoSem, "Todas as variações estão marcadas para não enviar."
	case conflito > 0:
		vinc, motivo = VinculoDivergente, fmt.Sprintf("%s com SKU em mais de um produto: escolha qual vincular.", texto.Plural(conflito, "variação", "variações"))
	case ok == 0:
		vinc, motivo = VinculoSem, "Nenhuma variação vinculada: vincule cada variação a um produto."
	case ok < total:
		vinc, motivo = VinculoDivergente, fmt.Sprintf("%d de %d variações sem vínculo.", total-ok, total)
	}
	_, err := tx.Exec(ctx, `UPDATE mkt_anuncios SET item_id = NULL, vinculo = $2, vinculo_motivo = $3,
		vinculo_origem = CASE WHEN EXISTS (SELECT 1 FROM mkt_variacoes WHERE anuncio_id = $1 AND vinculo_origem = 'manual') THEN 'manual' ELSE vinculo_origem END WHERE id = $1`, anuncio, vinc, motivo)
	return err
}
