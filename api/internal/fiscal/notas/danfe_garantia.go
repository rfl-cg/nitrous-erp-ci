package notas

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// ---------- Garantia junto do DANFE (GAR-01) ----------
//
// A garantia é informação da loja, não da NF-e: não vai ao XML. O DANFE só pode trazer o que está no XML (Ajuste SINIEF 7/2005 e
// MOC), por isso ela é impressa num bloco separado, depois do documento, com o aviso de que não faz parte dele.

// TituloGarantiaDanfe abre o bloco, na tela e no PDF.
const TituloGarantiaDanfe = "Garantia da loja (não faz parte do DANFE)"

type DanfeGarantia struct {
	Descricao string `json:"descricao"`
	Ate       string `json:"ate" doc:"Fim da garantia (AAAA-MM-DD)"`
}

// garantiasDaNota lê o fim da garantia gravado nas linhas da venda (GAR-01) para os produtos que estão na nota. Só a nota normal de
// saída de uma venda; devolução, transferência, entrada e nota cancelada, denegada ou inutilizada não têm garantia a imprimir.
func garantiasDaNota(ctx context.Context, tx pgx.Tx, n NotaFiscal) ([]DanfeGarantia, error) {
	if n.PedidoID == nil || n.TipoOperacao != 1 || n.Finalidade != 1 || n.Status == "cancelada" || n.Status == "denegada" || n.Status == "inutilizada" {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT item_id::text, to_char(max(garantia_ate), 'YYYY-MM-DD') FROM pedido_itens
		WHERE pedido_id = $1 AND tipo = 'produto' AND garantia_ate IS NOT NULL GROUP BY item_id`, *n.PedidoID)
	if err != nil {
		return nil, err
	}
	ate := map[string]string{}
	var item, fim string
	if _, err := pgx.ForEachRow(rows, []any{&item, &fim}, func() error { ate[item] = fim; return nil }); err != nil {
		return nil, err
	}
	var out []DanfeGarantia
	for _, it := range n.Itens {
		if it.ItemID == nil {
			continue
		}
		id := it.ItemID.String()
		if fim := ate[id]; fim != "" {
			out = append(out, DanfeGarantia{Descricao: it.Descricao, Ate: fim})
			delete(ate, id) // o mesmo produto em duas linhas aparece uma vez
		}
	}
	return out, nil
}
