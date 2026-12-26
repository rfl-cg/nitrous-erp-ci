package vendas

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/estoque/reserva"
)

// OE-32: reserva de estoque do pedido. A regra mora aqui, no mesmo lugar onde a situação decide a baixa (relancar/lancarEstoque):
// o documento diz O QUE precisa reservar (as mesmas linhas que a baixa tiraria: kit nos componentes, só produto que movimenta
// estoque) e o motor comum (estoque/reserva) grava a diferença. Quem reserva é decidido pelo estado do documento, nunca por quem
// chamou: por isso cada gravação, troca de situação, geração de venda, exclusão e agrupamento termina chamando reservarPedido, e
// liberar na baixa, na perda, no cancelamento, no vencimento, na edição e na exclusão é o mesmo caminho.
//
// Reserva (com a loja ligada em estoque_config.reserva_lojas):
//   - orçamento: situação com reserva_estoque, ainda não virou venda, sem motivo de perda e dentro da validade;
//   - venda: situação com reserva_estoque, sem baixa de estoque feita e que não baixa (lanca_estoque);
//   - nunca numa situação que cancela (OE-22b, situacoes_pedido.cancela), mesmo marcada para reservar;
//   - só as linhas que contam no total: o item opcional do orçamento (ORC-03) reserva depois que o cliente o aceita.

type semReservaChave struct{}

// SemReserva marca o contexto de um fluxo que cria pedidos que NÃO reservam estoque (pedido importado de planilha ou de outro
// sistema, V-02b): o documento já nasce no estado em que está e não deve segurar saldo.
//
// Vale só para a criação; depois dela o próprio documento (pedidos.importado) já não reserva, em qualquer edição ou reavaliação.
//
// Uso (V-02b): `ctx = vendas.SemReserva(ctx)` antes de chamar Criar/gravar/TrocarSituacao do documento importado, dentro da mesma
// transação ou chamada. O contexto vale só para essa chamada. Pedido de marketplace (canais/pedidos_import.go) NÃO usa isto: é venda real e reserva (decisão do Rafael).
func SemReserva(ctx context.Context) context.Context {
	return context.WithValue(ctx, semReservaChave{}, true)
}

func semReserva(ctx context.Context) bool {
	v, _ := ctx.Value(semReservaChave{}).(bool)
	return v
}

func docReserva(p Pedido) reserva.Doc {
	return reserva.Doc{Tipo: reserva.DocPedido, ID: p.ID, Numero: p.Numero(), LojaID: p.LojaID}
}

// reservarPedido faz a reserva refletir o estado atual de p (relido do banco pelo chamador, depois da mudança). Devolve o aviso
// de reserva além do saldo («» se não houve). Loja com a opção desligada: não faz nada além de soltar o que ainda houver.
func reservarPedido(ctx context.Context, tx pgx.Tx, p Pedido, motivo string) (string, error) {
	if semReserva(ctx) {
		return "", nil
	}
	ativa, err := reserva.LojaAtiva(ctx, tx, p.LojaID)
	if err != nil {
		return "", err
	}
	if !ativa {
		// loja sem a opção: nada muda para ela (regra 11). Só solta o que sobrou de quando a opção estava ligada
		var ha bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM estoque_reservas WHERE doc_tipo = $1 AND doc_id = $2)`, reserva.DocPedido, p.ID).Scan(&ha); err != nil || !ha {
			return "", err
		}
		return "", reserva.Liberar(ctx, tx, docReserva(p), "opcao_desligada")
	}
	var sitReserva bool
	var validade *time.Time
	var perdido bool
	if p.Situacao.ID != uuid.Nil {
		if err := tx.QueryRow(ctx, `SELECT reserva_estoque FROM situacoes_pedido WHERE id = $1`, p.Situacao.ID).Scan(&sitReserva); err != nil {
			return "", err
		}
	}
	if err := tx.QueryRow(ctx, `SELECT validade_ate, motivo_perda_id IS NOT NULL FROM pedidos WHERE id = $1`, p.ID).Scan(&validade, &perdido); err != nil {
		return "", err
	}
	razao := motivo
	deve := sitReserva
	switch {
	case p.Importado:
		deve, razao = false, "importado" // histórico de planilha (V-02b): a situação só rotula, nunca segura saldo (nem em edição ou reavaliação)
	case p.Etapa == Venda && (p.EstoqueLancado || p.Situacao.LancaEstoque):
		deve, razao = false, "baixa"
	case situacaoCancela(p.Situacao):
		deve, razao = false, "cancelado"
	case p.Etapa == Orcamento && perdido:
		deve, razao = false, "perdido"
	case p.Etapa == Orcamento && p.NumeroVenda != nil:
		deve, razao = false, "virou_venda"
	case !sitReserva:
		razao = "situacao_sem_reserva"
	}
	var itens []reserva.Item
	if deve {
		var contam []PedidoItem
		for _, it := range p.Itens {
			if it.contaNoTotal() {
				contam = append(contam, it)
			}
		}
		porLinha, err := baixaDeItens(ctx, tx, p.LojaID, contam)
		if err != nil {
			return "", err
		}
		for _, m := range juntar(porLinha) {
			itens = append(itens, reserva.Item{ItemID: m.ItemID, Qtd: m.Qtd})
		}
	}
	var expira *time.Time
	if p.Etapa == Orcamento && validade != nil {
		expira = validade
	}
	ex, err := reserva.Definir(ctx, tx, docReserva(p), itens, expira, razao)
	if err != nil {
		return "", err
	}
	return reserva.Aviso(ex), nil
}

// reservarPorID relê o pedido (já com a mudança aplicada) e reserva conforme o estado dele.
func reservarPorID(ctx context.Context, tx pgx.Tx, id uuid.UUID, motivo string) (string, error) {
	p, err := obterPedido(ctx, tx, id, false)
	if err != nil {
		return "", err
	}
	return reservarPedido(ctx, tx, p, motivo)
}

// liberarReserva solta tudo do pedido (excluído ou agrupado).
func liberarReserva(ctx context.Context, tx pgx.Tx, p Pedido, motivo string) error {
	return reserva.Liberar(ctx, tx, docReserva(p), motivo)
}

// ReavaliarReservas refaz a reserva de todos os pedidos da loja que reservam ou poderiam reservar. É chamada quando a opção da loja
// liga (os orçamentos aprovados e as vendas em aberto passam a reservar) ou desliga (tudo é solto). Roda na transação da configuração.
func (s *Service) ReavaliarReservas(ctx context.Context, tx pgx.Tx, loja uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT p.id FROM pedidos p WHERE p.loja_id = $1 AND p.deleted_at IS NULL
		AND ((p.etapa = 'orcamento' AND p.numero_venda IS NULL) OR (p.etapa = 'venda' AND NOT p.estoque_lancado)
		     OR EXISTS (SELECT 1 FROM estoque_reservas r WHERE r.doc_id = p.id))
		ORDER BY p.created_at`, loja)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := reservarPorID(ctx, tx, id, "opcao_ligada"); err != nil {
			return err
		}
	}
	return nil
}
