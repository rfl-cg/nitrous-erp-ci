package notas

import (
	"context"
	"strings"

	"github.com/beevik/etree"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// X-33: a nota «autorizada com alerta» (cStat 120, NT 2026.002) continua autorizada em tudo (filtros, relatórios, painel);
// só ganha o selo e os avisos da SEFAZ. Não há coluna própria: o cStat 120 já fica gravado na nota e os avisos (cMsg/xMsg, até 5)
// vêm no protNFe que guardamos dentro do nfeProc (coluna xml), tanto na autorização quanto na consulta pela chave.

// maxAlertasSefaz é o limite de avisos que a SEFAZ anexa à autorização com alerta.
const maxAlertasSefaz = 5

// comAlertaSefaz diz se a nota está autorizada com alerta da SEFAZ.
func comAlertaSefaz(status string, cstat *int) bool {
	return status == "autorizada" && cstat != nil && *cstat == 120
}

// ComAlertaSQL é a mesma regra de comAlertaSefaz, para as listas (a tabela das notas com o apelido `n`); a coluna NF-e da lista
// de vendas usa a mesma.
const ComAlertaSQL = `(n.status = 'autorizada' AND n.cstat IS NOT DISTINCT FROM 120)`

// alertasDoProc lê os avisos (xMsg, até 5) do protocolo guardado no nfeProc. Um XML ilegível ou sem avisos devolve lista vazia.
func alertasDoProc(xml string) []string {
	out := []string{}
	if strings.TrimSpace(xml) == "" {
		return out
	}
	d := etree.NewDocument()
	if d.ReadFromString(xml) != nil || d.Root() == nil {
		return out
	}
	p := d.FindElement("/nfeProc/protNFe/infProt")
	if p == nil {
		return out
	}
	for _, m := range p.SelectElements("xMsg") {
		if t := strings.TrimSpace(m.Text()); t != "" && len(out) < maxAlertasSefaz {
			out = append(out, t)
		}
	}
	return out
}

// preencherAlertasSefaz completa a nota lida com o selo e os avisos da autorização com alerta.
func preencherAlertasSefaz(ctx context.Context, tx pgx.Tx, id uuid.UUID, n *NotaFiscal) error {
	n.AlertasSefaz = []string{}
	n.ComAlerta = comAlertaSefaz(n.Status, n.CStat)
	if !n.ComAlerta {
		return nil
	}
	var xml string
	if err := tx.QueryRow(ctx, `SELECT coalesce(xml,'') FROM notas_fiscais WHERE id = $1`, id).Scan(&xml); err != nil {
		return err
	}
	n.AlertasSefaz = alertasDoProc(xml)
	return nil
}
