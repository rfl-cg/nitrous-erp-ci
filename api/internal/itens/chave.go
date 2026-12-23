package itens

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// ItemDaPlanilha acha o produto ou serviço que uma linha de planilha (importação de pedidos, V-02b) identifica, na transação de quem chama
// e sem conferir permissão: quem chama TEM de conferir a sua (a importação de pedidos confere `vendas.*.importar`).
// Inclui item inativo de propósito: o documento importado é histórico e pode citar produto que já saiu de linha. Ordem: código ou código de barras como o leitor entende (`resolverCodigoTx`:
// código de barras do produto, de uma embalagem ou código interno), depois o código interno de qualquer item (serviço também) e,
// por último, o nome igual (sem diferenciar maiúsculas). Mais de um resultado em qualquer passo é erro: ligar a linha ao item errado
// é pior que recusar. Achou = false e sem erro quando nada bate. Quando o código é de uma embalagem, `EmbalagemID` vem preenchido e
// quantidade e valor da linha são da embalagem.
func ItemDaPlanilha(ctx context.Context, tx pgx.Tx, codigo, barras, nome string) (CodigoResolvido, bool, error) {
	codigo, barras, nome = strings.TrimSpace(codigo), strings.TrimSpace(barras), strings.TrimSpace(nome)
	for _, c := range []string{barras, codigo} {
		if c == "" {
			continue
		}
		rs, err := resolverCodigoTx(ctx, tx, c, "venda")
		if err != nil {
			return CodigoResolvido{}, false, err
		}
		switch len(rs) {
		case 0:
		case 1:
			return rs[0], true, nil
		default:
			return CodigoResolvido{}, false, apperr.InvalidMsg("Há mais de um produto com o código \"" + c + "\". Use o código interno.")
		}
	}
	filtro, arg, rotulo := "", "", ""
	switch {
	case codigo != "":
		filtro, arg, rotulo = "codigo = $1", codigo, "o código"
	case nome != "":
		filtro, arg, rotulo = "lower(nome) = lower($1)", nome, "o nome"
	default:
		return CodigoResolvido{}, false, nil
	}
	achar := func(filtro, arg, rotulo string) (CodigoResolvido, bool, error) {
		rows, err := tx.Query(ctx, `SELECT id, nome, codigo FROM itens WHERE deleted_at IS NULL AND NOT possui_variacoes AND `+filtro+` LIMIT 2`, arg)
		if err != nil {
			return CodigoResolvido{}, false, err
		}
		type linha struct {
			id           uuid.UUID
			nome, codigo string
		}
		ls, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (linha, error) {
			var l linha
			return l, r.Scan(&l.id, &l.nome, &l.codigo)
		})
		if err != nil {
			return CodigoResolvido{}, false, err
		}
		switch len(ls) {
		case 0:
			return CodigoResolvido{}, false, nil
		case 1:
			return CodigoResolvido{ItemID: ls[0].id, Nome: ls[0].nome, Codigo: ls[0].codigo, Via: "codigo_interno", Fator: "1"}, true, nil
		}
		return CodigoResolvido{}, false, apperr.InvalidMsg("Há mais de um produto ou serviço com " + rotulo + " \"" + arg + "\". Use o código.")
	}
	if r, ok, err := achar(filtro, arg, rotulo); ok || err != nil {
		return r, ok, err
	}
	if nome != "" && codigo != "" { // o código não bateu: tenta o nome
		return achar("lower(nome) = lower($1)", nome, "o nome")
	}
	return CodigoResolvido{}, false, nil
}
