package vendas

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Repetir um pedido (VU-21 e VU-18): o que de uma compra anterior pode entrar num pedido novo. É a regra única do botão do Modo vendedor
// e do «repete o último pedido» da Conversa. Daqui saem só itens e quantidades: preço, promoção, saldo e teto de desconto são os de HOJE,
// de quem monta o pedido (o carrinho do Modo vendedor, a gravação do servidor). Como no «Refazer pedido» (recompra.go), inativo e excluído
// ficam de fora, ditos pelo nome, e a tabela de preço da compra segue só enquanto valer; senão vale a padrão.

// Por que uma linha da compra não pode entrar num pedido de hoje.
const (
	ForaExcluido = "excluido"
	ForaInativo  = "inativo"
	ForaVariacao = "variacao"
)

// MotivoFora é o motivo de ficar de fora, em palavras.
func MotivoFora(fora string) string {
	switch fora {
	case ForaExcluido:
		return "não é mais vendido"
	case ForaInativo:
		return "está inativo"
	case ForaVariacao:
		return "a variação não existe mais"
	}
	return ""
}

// LinhaRepetir é uma linha de uma compra, pronta para ser posta num pedido de hoje.
type LinhaRepetir struct {
	ItemID        uuid.UUID  `json:"item_id"`
	PaiID         uuid.UUID  `json:"pai_id" doc:"Produto do catálogo (o próprio item quando não é variação)"`
	Nome          string     `json:"nome"`
	Variacao      string     `json:"variacao"`
	Unidade       string     `json:"unidade"`
	Quantidade    string     `json:"quantidade" doc:"Na unidade base"`
	ValorAnterior string     `json:"valor_anterior" doc:"Preço unitário daquela compra; serve só para dizer o que mudou, nunca é copiado"`
	ComDesconto   bool       `json:"com_desconto" doc:"A compra teve desconto ou promoção, na linha ou no pedido; nada disso é copiado"`
	TabelaID      *uuid.UUID `json:"tabela_id" nullable:"true" doc:"Tabela de preço daquela compra, só se ainda está ativa, vale nesta loja e o vendedor pode usar; vazio = a padrão"`
	TabelaNome    string     `json:"tabela_nome" doc:"Tabela de preço usada naquela compra"`
	Fora          string     `json:"fora" enum:",excluido,inativo,variacao" doc:"Por que a linha não pode entrar hoje; vazio = pode (o catálogo ainda confere saldo e o que o vendedor vê)"`
	Kit           bool       `json:"kit" doc:"Kit: entra com a composição de hoje"`
	SemEstoque    bool       `json:"sem_estoque" doc:"Sem saldo vendável na loja atual na hora da leitura"`
}

// LinhasParaRepetir devolve, por pedido, as linhas que um pedido de hoje, na loja atual, pode repetir. Pedido de loja que a pessoa não
// enxerga não entra no mapa. A linha opcional que o cliente não aceitou não foi comprada e fica de fora.
func LinhasParaRepetir(ctx context.Context, tx pgx.Tx, pedidos []uuid.UUID) (map[uuid.UUID][]LinhaRepetir, error) {
	out := map[uuid.UUID][]LinhaRepetir{}
	if len(pedidos) == 0 {
		return out, nil
	}
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return nil, err
	}
	var filtro any
	if restrito {
		filtro = lojas
	}
	// as tabelas que o vendedor pode usar (regra do funcionário ou limite), as mesmas do pedido de campo
	regras := RegrasCampo{}
	r, err := cadastros.RegrasVendaDoUsuario(ctx, tx, authctx.Atual(ctx).Beneficiado())
	if err != nil {
		return nil, err
	}
	if r != nil {
		regras.Tabelas = r.Tabelas
	}
	if err := limitesNasRegras(ctx, tx, &regras); err != nil {
		return nil, err
	}
	permitidas := []uuid.UUID{}
	permitidas = append(permitidas, regras.Tabelas...)

	rows, err := tx.Query(ctx, `SELECT x.pedido_id, x.item_id, coalesce(i.pai_id, i.id), coalesce(pai.nome, i.nome), coalesce(i.variacao, ''), coalesce(x.unidade, ''),
			x.quantidade, x.valor_unit, (x.desconto > 0 OR x.desconto_promocao > 0 OR x.desconto_cupom > 0 OR p.desconto > 0),
			CASE WHEN tp.ativo AND (cardinality($5::uuid[]) = 0 OR tp.id = ANY($5))
				AND (NOT EXISTS (SELECT 1 FROM tabela_preco_lojas tl WHERE tl.tabela_id = tp.id) OR EXISTS (SELECT 1 FROM tabela_preco_lojas tl WHERE tl.tabela_id = tp.id AND tl.loja_id = $2)) THEN tp.id END,
			coalesce(tp.nome, ''),
			CASE WHEN coalesce(pai.deleted_at, CASE WHEN pai.id IS NULL THEN i.deleted_at END) IS NOT NULL THEN 'excluido'
				WHEN NOT coalesce(pai.ativo, i.ativo) THEN 'inativo'
				WHEN i.deleted_at IS NOT NULL OR NOT i.ativo OR i.possui_variacoes THEN 'variacao'
				ELSE '' END,
			i.possui_composicao,
			i.tipo = 'produto' AND i.movimenta_estoque AND NOT coalesce(g.campo_sem_estoque, false)
				AND `+movimento.SaldoLojaSQL("i.id", "$2")+` - `+movimento.VencidoBloqueadoSQL("i.id", "$2", "$3")+` <= 0
		FROM pedido_itens x
		JOIN pedidos p ON p.id = x.pedido_id
		JOIN itens i ON i.id = x.item_id
		LEFT JOIN itens pai ON pai.id = i.pai_id
		LEFT JOIN grupos_produtos g ON g.id = coalesce(pai.grupo_id, i.grupo_id)
		LEFT JOIN tabelas_preco tp ON tp.id = x.tabela_id
		WHERE x.pedido_id = ANY($1) AND p.deleted_at IS NULL AND ($4::uuid[] IS NULL OR p.loja_id = ANY($4))
			AND (NOT x.opcional OR coalesce(x.opcional_aceito, false))
		ORDER BY x.pedido_id, x.ordem`, pedidos, authctx.Atual(ctx).LojaID, br.Hoje(), filtro, permitidas)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var pedido uuid.UUID
		var l LinhaRepetir
		var q, v decimal.Decimal
		if err := rows.Scan(&pedido, &l.ItemID, &l.PaiID, &l.Nome, &l.Variacao, &l.Unidade, &q, &v, &l.ComDesconto, &l.TabelaID, &l.TabelaNome, &l.Fora, &l.Kit, &l.SemEstoque); err != nil {
			return nil, err
		}
		l.Quantidade, l.ValorAnterior = num.SemZeros(q.String()), dinheiro(v)
		out[pedido] = append(out[pedido], l)
	}
	return out, rows.Err()
}
