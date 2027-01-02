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
// ficam de fora, ditos pelo nome. A regra é que o pedido repetido custe o mesmo que os mesmos itens digitados à mão hoje: a tabela só segue
// quando é das que se escolhe à mão (de uso «ilimitada», não a padrão) e ainda vale; a linha vendida em caixa volta como caixa.

// Por que uma linha da compra não pode entrar num pedido de hoje.
const (
	ForaExcluido = "excluido"
	ForaInativo  = "inativo"
	ForaVariacao = "variacao"
)

// motivoFora é o motivo de ficar de fora, em palavras: o mesmo na tela e na Conversa. `temVariacao`: a linha da compra era de uma variação.
func motivoFora(fora string, temVariacao bool) string {
	switch fora {
	case ForaExcluido:
		return "não é mais vendido"
	case ForaInativo:
		return "está inativo"
	case ForaVariacao:
		if !temVariacao {
			return "agora tem variações: escolha no catálogo"
		}
		return "essa variação não existe mais"
	}
	return ""
}

// PedidoNaoCanceladoSQL é a condição «o pedido `alias` não está numa situação que cancela», na etapa em que ele está. Pedido cancelado não é
// compra: não se repete, nem pelo botão nem pela Conversa.
func PedidoNaoCanceladoSQL(alias string) string {
	return `NOT EXISTS (SELECT 1 FROM situacoes_pedido sc WHERE sc.cancela AND sc.id = CASE ` + alias + `.etapa WHEN 'venda' THEN ` + alias + `.situacao_venda_id ELSE ` + alias + `.situacao_orcamento_id END)`
}

// tabelaNaLojaSQL é a condição «a tabela de preço `alias` vale na loja do parâmetro `loja`»: sem loja marcada vale em todas.
func tabelaNaLojaSQL(alias, loja string) string {
	return `(NOT EXISTS (SELECT 1 FROM tabela_preco_lojas tl WHERE tl.tabela_id = ` + alias + `.id) OR EXISTS (SELECT 1 FROM tabela_preco_lojas tl WHERE tl.tabela_id = ` + alias + `.id AND tl.loja_id = ` + loja + `))`
}

// LinhaRepetir é uma linha de uma compra, pronta para ser posta num pedido de hoje.
type LinhaRepetir struct {
	ItemID        uuid.UUID  `json:"item_id"`
	PaiID         uuid.UUID  `json:"pai_id" doc:"Produto do catálogo (o próprio item quando não é variação)"`
	Nome          string     `json:"nome"`
	Variacao      string     `json:"variacao"`
	Unidade       string     `json:"unidade"`
	Quantidade    string     `json:"quantidade" doc:"Na unidade base"`
	ValorAnterior string     `json:"valor_anterior" doc:"Preço unitário daquela compra; usado apenas para indicar o que foi alterado, nunca é copiado"`
	ComDesconto   bool       `json:"com_desconto" doc:"A compra teve desconto ou promoção, na linha ou no pedido; nada disso é copiado"`
	TabelaID      *uuid.UUID `json:"tabela_id" nullable:"true" doc:"Tabela daquela compra a selecionar novamente: apenas a de seleção manual (de uso ilimitado, não a padrão), ativa, desta loja e permitida ao vendedor; vazio: como num item novo"`
	TabelaNome    string     `json:"tabela_nome" doc:"Tabela de preço usada naquela compra"`
	Embalagem     string     `json:"embalagem" doc:"Sigla da caixa (embalagem) em que a linha foi vendida; vazio: unidade"`
	EmbalagemID   *uuid.UUID `json:"embalagem_id" nullable:"true" doc:"A mesma embalagem, se o produto ainda a vende"`
	Fora          string     `json:"fora" enum:",excluido,inativo,variacao" doc:"Por que a linha não pode entrar hoje; vazio: pode (o catálogo ainda confere saldo e o que o vendedor vê)"`
	Motivo        string     `json:"motivo" doc:"O mesmo que «fora», em palavras"`
	Kit           bool       `json:"kit" doc:"Kit: incluído com a composição atual"`
	KitSemEstoque bool       `json:"kit_por_componentes" doc:"Kit sem estoque próprio: a venda baixa os componentes, e o saldo do kit não se confere"`
	SemEstoque    bool       `json:"sem_estoque" doc:"Sem saldo vendável na loja atual no momento da consulta"`
	// Só para a Conversa, que copia linha a linha: a opcional que o cliente não aceitou e o fator de hoje da embalagem.
	NaoAceita bool            `json:"-"`
	Fator     decimal.Decimal `json:"-"`
}

// Caixas é a quantidade da linha em embalagens de hoje; falso quando a linha não era de caixa, a caixa saiu do cadastro ou a quantidade
// não fecha caixas inteiras (aí entra por unidade).
func (l LinhaRepetir) Caixas() (string, bool) {
	q := num.DecOuZero(l.Quantidade)
	if l.EmbalagemID == nil || !l.Fator.IsPositive() || !q.Mod(l.Fator).IsZero() {
		return "", false
	}
	return q.Div(l.Fator).String(), true
}

// LinhasParaRepetir devolve, por pedido, as linhas que um pedido de hoje, na loja atual, pode repetir, na ordem do pedido. Pedido de loja
// que a pessoa não enxerga e pedido cancelado não entram no mapa. A opcional que o cliente não aceitou vem marcada (`NaoAceita`).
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
			CASE WHEN tp.ativo AND NOT tp.padrao AND tp.forma_utilizacao = 'ilimitada' AND (cardinality($5::uuid[]) = 0 OR tp.id = ANY($5))
				AND `+tabelaNaLojaSQL("tp", "$2")+` THEN tp.id END,
			coalesce(tp.nome, ''),
			coalesce(x.embalagem_sigla, ''), e.id, coalesce(e.fator, 0),
			CASE WHEN coalesce(pai.deleted_at, CASE WHEN pai.id IS NULL THEN i.deleted_at END) IS NOT NULL THEN 'excluido'
				WHEN NOT coalesce(pai.ativo, i.ativo) THEN 'inativo'
				WHEN i.deleted_at IS NOT NULL OR NOT i.ativo OR i.possui_variacoes THEN 'variacao'
				ELSE '' END,
			i.possui_composicao, i.possui_composicao AND NOT i.estoque_proprio_kit,
			NOT `+semSaldoOKSQL+` AND NOT (i.possui_composicao AND NOT i.estoque_proprio_kit)
				AND `+movimento.SaldoLojaSQL("i.id", "$2")+` - `+movimento.VencidoBloqueadoSQL("i.id", "$2", "$3")+` <= 0,
			x.opcional AND NOT coalesce(x.opcional_aceito, false)
		FROM pedido_itens x
		JOIN pedidos p ON p.id = x.pedido_id
		JOIN itens i ON i.id = x.item_id
		LEFT JOIN itens pai ON pai.id = i.pai_id
		LEFT JOIN grupos_produtos g ON g.id = coalesce(pai.grupo_id, i.grupo_id)
		LEFT JOIN tabelas_preco tp ON tp.id = x.tabela_id
		LEFT JOIN item_embalagens e ON e.id = x.embalagem_id AND e.item_id = x.item_id AND e.uso IN ('ambos', 'venda')
		WHERE x.pedido_id = ANY($1) AND p.deleted_at IS NULL AND ($4::uuid[] IS NULL OR p.loja_id = ANY($4))
			AND `+PedidoNaoCanceladoSQL("p")+`
		ORDER BY x.pedido_id, x.ordem`, pedidos, authctx.Atual(ctx).LojaID, br.Hoje(), filtro, permitidas)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var pedido uuid.UUID
		var l LinhaRepetir
		var q, v decimal.Decimal
		if err := rows.Scan(&pedido, &l.ItemID, &l.PaiID, &l.Nome, &l.Variacao, &l.Unidade, &q, &v, &l.ComDesconto, &l.TabelaID, &l.TabelaNome,
			&l.Embalagem, &l.EmbalagemID, &l.Fator, &l.Fora, &l.Kit, &l.KitSemEstoque, &l.SemEstoque, &l.NaoAceita); err != nil {
			return nil, err
		}
		l.Quantidade, l.ValorAnterior = num.SemZeros(q.String()), dinheiro(v)
		l.Motivo = motivoFora(l.Fora, l.Variacao != "")
		out[pedido] = append(out[pedido], l)
	}
	return out, rows.Err()
}
