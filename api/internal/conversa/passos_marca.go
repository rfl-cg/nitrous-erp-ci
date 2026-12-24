package conversa

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
)

// O «Desfazer» dos módulos só vale enquanto o registro está como o Assistente o deixou. A «marca» resume o estado dele e do que depende
// dele (baixas, envios, conciliação, recebimento…), sem os campos de controle: se mudou, desfazer apagaria ou reverteria a mudança.

type marcado struct {
	tabela  string   // apelido r
	fora    string   // colunas de controle que não contam, além de updated_at
	ligados []string // «tabela x WHERE …» que também fazem parte do estado
	recusa  string
}

func ligadosPor(coluna string, tabelas ...string) []string {
	out := make([]string, len(tabelas))
	for i, t := range tabelas {
		out[i] = t + " x WHERE x." + coluna + " = r.id"
	}
	return out
}

func recusaDeMarca(registro, tela string) string {
	return registro + " mudou depois que o Assistente fez isto (edição, recebimento, pagamento, conciliação ou envio), ou não dá para saber se mudou. Nada foi apagado: confira e ajuste pela tela de " + tela + "."
}

var marcadoLancamento = marcado{tabela: "lancamentos", fora: "busca", recusa: recusaDeMarca("Este lançamento", "Financeiro"),
	ligados: append(ligadosPor("lancamento_id", "lancamento_rateios", "boletos", "boleto_envios", "cobranca_envios", "nota_envios", "mp_cobrancas",
		"mp_point_cobrancas", "banco_api_pix", "notas_servico", "cliente_portal_links", "cheques", "extrato_linhas", "extrato_linha_itens"),
		"lancamento_baixas x WHERE x.lancamento_id = r.id AND x.estornada_em IS NULL")} // baixa estornada volta ao que era

var marcados = map[string]marcado{
	"excluir_lancamento": marcadoLancamento,
	"estornar_baixa":     marcadoLancamento,
	"excluir_compra": {tabela: "compras", fora: "busca", recusa: recusaDeMarca("Esta compra", "Compras"),
		ligados: append(ligadosPor("compra_id", "compra_itens", "compra_parcelas", "compra_recebimentos", "compra_envios", "compra_acompanhamento",
			"devolucoes_compra", "antecipacoes_parciais"),
			// das contas a pagar da compra só o que é dinheiro: baixar e estornar volta ao mesmo estado
			`(SELECT valor, valor_pago, vencimento, cancelado_em, deleted_at FROM lancamentos WHERE origem = 'compra' AND origem_id = r.id) x`)},
	"excluir_cotacao": {tabela: "cotacoes", fora: "publico_atualizado_em", recusa: recusaDeMarca("Esta cotação", "Cotações"),
		ligados: ligadosPor("cotacao_id", "cotacao_itens", "cotacao_fornecedores")},
	"transferencia_inversa": {tabela: "transferencias", recusa: recusaDeMarca("Esta transferência", "Transferências"),
		ligados: ligadosPor("transferencia_id", "transferencia_itens", "notas_fiscais")},
	"excluir_agenda": {tabela: "agenda_itens", recusa: recusaDeMarca("Este item da agenda", "Agenda"),
		ligados: append(ligadosPor("item_id", "agenda_excecoes", "agenda_participantes"), "agenda_lembretes x WHERE x.item_id = r.id AND x.disparado_em IS NOT NULL")},
}

// marcaDe trava o registro do passo e devolve a marca dele; "" = não há registro (quem apaga responde que não achou).
func marcaDe(ctx context.Context, tx pgx.Tx, m marcado, id string) (string, error) {
	var q strings.Builder
	q.WriteString("SELECT md5((to_jsonb(r) - ARRAY['updated_at', '" + m.fora + "'])::text")
	for _, l := range m.ligados {
		q.WriteString(" || '|' || coalesce((SELECT jsonb_agg(to_jsonb(x) ORDER BY to_jsonb(x)::text) FROM " + l + ")::text, '')")
	}
	q.WriteString(") FROM " + m.tabela + " r WHERE r.id = $1 FOR UPDATE")
	var marca string
	_, err := db.Opcional(tx.QueryRow(ctx, q.String(), id), &marca)
	return marca, err
}

// conferenciaDe é o que o service do módulo confere, na transação dele, antes de executar o reverso do passo.
func conferenciaDe(passo uuid.UUID, rv reverso) edicao.Conferencia {
	return func(ctx context.Context, tx pgx.Tx) error {
		// o ajuste não se edita; o que o invalida é uma contagem (ou «zerar») depois dele nos mesmos produtos. Não depende de marca.
		if rv.Acao == "ajuste_inverso" {
			ids := []string{}
			for _, it := range rv.Itens {
				ids = append(ids, textoDe(it, "item_id"))
			}
			var contado bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM estoque_movimentos WHERE loja_id = $1 AND item_id = ANY($2::uuid[])
				AND origem IN ('zerar', 'contagem', 'estorno_contagem') AND created_at > (SELECT created_at FROM ia_passos WHERE id = $3))`, rv.LojaID, ids, passo).Scan(&contado); err != nil {
				return err
			}
			if contado {
				return apperr.Conflict("O estoque destes produtos foi contado ou zerado depois deste ajuste, e desfazer somaria por cima. Confira o saldo na tela de Estoque.")
			}
			return nil
		}
		m, ok := marcados[rv.Acao]
		if !ok {
			return nil
		}
		marca, err := marcaDe(ctx, tx, m, rv.ID)
		if err != nil || marca == "" {
			return err
		}
		if marca != rv.Marca {
			return apperr.Conflict(m.recusa)
		}
		return nil
	}
}
