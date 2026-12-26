package notas

import (
	"context"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
)

// lerOrigensDFe permite conferir BA02-35 e VC02-50 e identificar o emitente real de NF avulsa
// quando o XML de origem está disponível na empresa e no ambiente da devolução.
func lerOrigensDFe(ctx context.Context, tx pgx.Tx, n *NotaFiscal) error {
	var chaves []string
	if n.TipoOperacao == 1 && n.Finalidade != 2 && n.Finalidade != 4 {
		for _, chave := range n.NFeReferenciadas {
			if len(chave) == 44 && chave[20:22] == "55" {
				chaves = append(chaves, chave)
			}
		}
	}
	for _, it := range n.Itens {
		if ref := it.DFeReferenciado; ref != nil {
			chaves = append(chaves, ref.ChaveAcesso)
		}
	}
	if len(chaves) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `
		SELECT chave, xml FROM notas_fiscais
		WHERE chave = ANY($1) AND ambiente = $2 AND deleted_at IS NULL AND xml IS NOT NULL
		UNION
		SELECT chave, xml FROM notas_compras
		WHERE tipo = 'nfe' AND chave = ANY($1) AND deleted_at IS NULL`, chaves, n.Ambiente)
	if err != nil {
		return err
	}
	defer rows.Close()
	n.origensDFe = make(map[string]fiscal.OrigemDFe)
	for rows.Next() {
		var chave, xml string
		if err := rows.Scan(&chave, &xml); err != nil {
			return err
		}
		lida, err := lerNFeXML([]byte(xml))
		if err != nil || lida.chave != chave || lida.ide.TpAmb != n.Ambiente {
			continue
		}
		inf := lida.nfe.InfNFe
		doc := br.Doc(inf.Emit.CNPJ + inf.Emit.CPF)
		if len(doc) == 11 || len(doc) == 14 {
			n.origensDFe[chave] = fiscal.OrigemDFe{DocumentoEmitente: doc, TipoOperacao: lida.ide.TpNF, TipoImpressao: lida.ide.TpImp}
		}
	}
	return rows.Err()
}
