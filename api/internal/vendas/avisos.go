package vendas

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
)

// OE-05: avisos do cadastro (cliente e produto) e alerta de pedido duplicado. Só informam; nunca bloqueiam.

// AvisoCadastro é um aviso de venda do cadastro, mostrado no pedido.
type AvisoCadastro struct {
	Origem string `json:"origem" enum:"cliente,item,restricao" doc:"restricao: cliente em espera ou bloqueado para vender (CAD-04)"`
	Nome   string `json:"nome" doc:"Cliente ou produto a que o aviso pertence"`
	Texto  string `json:"texto"`
}

// avisosDoPedido junta o aviso do cliente e o de cada produto do pedido (a variação herda o do produto pai).
func avisosDoPedido(ctx context.Context, tx pgx.Tx, p *Pedido) error {
	p.AvisosCadastro = []AvisoCadastro{}
	if p.ClienteID != nil {
		var texto string
		if err := tx.QueryRow(ctx, `SELECT coalesce(aviso_venda, '') FROM pessoas WHERE id = $1`, *p.ClienteID).Scan(&texto); err != nil {
			return err
		}
		if texto != "" {
			nome := p.ClienteFantasia
			if nome == "" {
				nome = p.ClienteNome
			}
			p.AvisosCadastro = append(p.AvisosCadastro, AvisoCadastro{"cliente", nome, texto})
		}
		// CAD-04: cliente em espera ou bloqueado (a volta pela data de liberação já vem da leitura)
		nome, r, err := cadastros.LerRestricao(ctx, tx, *p.ClienteID, "venda")
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if aviso := r.Aviso(nome); err == nil && aviso != "" {
			p.AvisosCadastro = append(p.AvisosCadastro, AvisoCadastro{"restricao", "Situação de venda", aviso})
		}
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (i.id) coalesce(pai.nome, i.nome), coalesce(nullif(i.aviso_venda, ''), pai.aviso_venda, '')
		FROM pedido_itens x JOIN itens i ON i.id = x.item_id LEFT JOIN itens pai ON pai.id = i.pai_id
		WHERE x.pedido_id = $1 AND coalesce(nullif(i.aviso_venda, ''), pai.aviso_venda, '') <> '' ORDER BY i.id`, p.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var a AvisoCadastro
		a.Origem = "item"
		if err := rows.Scan(&a.Nome, &a.Texto); err != nil {
			return err
		}
		p.AvisosCadastro = append(p.AvisosCadastro, a)
	}
	return rows.Err()
}

// avisoDuplicado diz se já existe, do mesmo cliente e na mesma etapa, um rascunho (situação que permite edição e não lança
// estoque nem financeiro) com exatamente os mesmos produtos e quantidades. Devolve o texto do alerta ou vazio.
func avisoDuplicado(ctx context.Context, tx pgx.Tx, p Pedido) (string, error) {
	if p.ClienteID == nil || len(p.Itens) == 0 {
		return "", nil
	}
	sit := "p.situacao_orcamento_id"
	num := "p.numero_orcamento"
	if p.Etapa == Venda {
		sit, num = "p.situacao_venda_id", "p.numero_venda"
	}
	const assinatura = `(SELECT string_agg(x.item_id::text || ':' || trim_scale(x.quantidade)::text, ',' ORDER BY x.item_id, x.quantidade) FROM pedido_itens x WHERE x.pedido_id = %s AND NOT (x.opcional AND x.opcional_aceito IS NOT TRUE))` // ORC-03: opcional não aceito não conta
	var numero int64
	// PERM-05: o alerta só cita o documento de quem a pessoa alcança (o número de outro vendedor não vaza)
	pred, err := acesso.Escopo(ctx, tx, dominioDaEtapa(p.Etapa), acesso.OpVer)
	if err != nil {
		return "", err
	}
	escopo, args := pred.AnexarA([]any{p.ID, p.Etapa, *p.ClienteID}, "p")
	if escopo != "" {
		escopo = " AND " + escopo
	}
	// x:ok sql: num/sit são colunas de dois literais (orçamento ou venda, escolha por etapa fixa), assinatura é constante do pacote; ids em $n
	err = tx.QueryRow(ctx, fmt.Sprintf(`SELECT coalesce(`+num+`, 0) FROM pedidos p JOIN situacoes_pedido s ON s.id = `+sit+`
		WHERE p.id <> $1 AND p.deleted_at IS NULL AND p.etapa = $2 AND p.cliente_id = $3 AND s.permite_edicao AND NOT s.lanca_estoque AND NOT s.lanca_financeiro
		  AND `+assinatura+` = `+assinatura+escopo+` ORDER BY p.created_at DESC LIMIT 1`, "p.id", "$1"), args...).Scan(&numero)
	if err == pgx.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Já existe %s nº %d deste cliente com os mesmos produtos e quantidades. Confira se não é duplicado.", artigoEtapa(p.Etapa), numero), nil
}

func artigoEtapa(etapa string) string {
	if etapa == Venda {
		return "a venda"
	}
	return "o orçamento"
}
