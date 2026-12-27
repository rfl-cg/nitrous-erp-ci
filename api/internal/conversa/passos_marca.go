package conversa

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/estoque"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
)

// O «Desfazer» dos módulos só vale enquanto o registro está como o Assistente o deixou. A «marca» resume o estado dele e do que depende
// dele (baixas, envios, conciliação, recebimento…), sem os campos de controle: se mudou, desfazer apagaria ou reverteria a mudança.

type marcado struct {
	tabela   string   // apelido r
	fora     string   // colunas de controle que não contam, além de updated_at
	ligados  []string // «tabela x WHERE …» que também fazem parte do estado
	registro string   // como a recusa chama o registro
	tela     string   // por onde resolver
	mudancas string   // o que costuma mudá-lo; vazio = o texto geral
}

func ligadosPor(coluna string, tabelas ...string) []string {
	out := make([]string, len(tabelas))
	for i, t := range tabelas {
		out[i] = t + " x WHERE x." + coluna + " = r.id"
	}
	return out
}

// porEntidade são as tabelas comuns (anexos, anotações) que apontam para o registro por (entidade, entidade_id).
func porEntidade(entidade string, tabelas ...string) []string {
	out := make([]string, len(tabelas))
	for i, t := range tabelas {
		out[i] = t + " x WHERE x.entidade = '" + entidade + "' AND x.entidade_id = r.id"
	}
	return out
}

func (m marcado) recusa(acao string) string {
	mudancas, sobrou := m.mudancas, "Nada foi excluído"
	if mudancas == "" {
		mudancas = "edição, recebimento, pagamento, conciliação, envio ou anexo"
	}
	if acao == "estornar_baixa" || acao == "transferencia_inversa" { // aqui o desfazer não apagaria nada
		sobrou = "Nada foi desfeito"
	}
	return m.registro + " mudou depois que o Assistente fez isto (" + mudancas + "), ou não é possível verificar se mudou. " + sobrou + ": confira e ajuste pela tela de " + m.tela + "."
}

var marcadoLancamento = marcado{tabela: "lancamentos", fora: "busca", registro: "Este lançamento", tela: "Financeiro",
	ligados: slices.Concat(ligadosPor("lancamento_id", "lancamento_rateios", "boletos", "boleto_envios", "cobranca_envios", "nota_envios", "mp_cobrancas",
		"mp_point_cobrancas", "banco_api_pix", "notas_servico", "cliente_portal_links", "cheques", "extrato_linhas", "extrato_linha_itens"),
		porEntidade("lancamento", "anexos", "anotacoes"),
		[]string{"lancamento_baixas x WHERE x.lancamento_id = r.id AND x.estornada_em IS NULL"})} // baixa estornada volta ao que era

var marcados = map[string]marcado{
	"excluir_lancamento": marcadoLancamento,
	"estornar_baixa":     marcadoLancamento,
	"excluir_compra": {tabela: "compras", fora: "busca", registro: "Esta compra", tela: "Compras",
		ligados: slices.Concat(ligadosPor("compra_id", "compra_itens", "compra_parcelas", "compra_recebimentos", "compra_envios", "compra_acompanhamento",
			"devolucoes_compra", "antecipacoes_parciais"), porEntidade("compra", "anexos"), []string{
			// NF conferida depois contra este pedido
			"compras x WHERE x.pedido_origem_id = r.id AND x.deleted_at IS NULL",
			// das contas a pagar da compra só o que é dinheiro: baixar e estornar volta ao mesmo estado
			`(SELECT valor, valor_pago, vencimento, cancelado_em, deleted_at FROM lancamentos WHERE origem = 'compra' AND origem_id = r.id) x`})},
	"excluir_cotacao": {tabela: "cotacoes", fora: "publico_atualizado_em", registro: "Esta cotação", tela: "Cotações",
		ligados: slices.Concat(ligadosPor("cotacao_id", "cotacao_itens", "cotacao_fornecedores"), porEntidade("cotacao", "anexos"))},
	"transferencia_inversa": {tabela: "transferencias", registro: "Esta transferência", tela: "Transferências",
		ligados: ligadosPor("transferencia_id", "transferencia_itens", "notas_fiscais")},
	"excluir_agenda": {tabela: "agenda_itens", registro: "Este item da agenda", tela: "Agenda", mudancas: "edição, lembrete já disparado ou resposta de um participante",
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
	// x:ok sql: tabela, campos e ligados vêm do mapa «marcados» deste arquivo (constantes); o id vai em $1
	_, err := db.Opcional(tx.QueryRow(ctx, q.String(), id), &marca)
	return marca, err
}

// conferenciaDe é o que o service do módulo confere, na transação dele, antes de executar o reverso do passo.
func conferenciaDe(passo uuid.UUID, rv reverso) edicao.Conferencia {
	return func(ctx context.Context, tx pgx.Tx) error {
		// o ajuste não se edita; o que o invalida é contagem ou «zerar» depois dele nos mesmos produtos. Não depende de marca.
		if rv.Acao == "ajuste_inverso" {
			return conferirContagem(ctx, tx, passo, rv)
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
			return apperr.Conflict(m.recusa(rv.Acao))
		}
		if rv.Acao == "transferencia_inversa" {
			return conferirVolta(ctx, tx, rv.ID)
		}
		return nil
	}
}

// conferirContagem recusa o desfazer do ajuste quando o saldo foi conferido depois dele: contagem fechada que inclui o produto (mesmo sem
// diferença, que não gera movimento), contagem desfeita (estorno) ou «zerar» da loja (que pula o que já está em zero).
func conferirContagem(ctx context.Context, tx pgx.Tx, passo uuid.UUID, rv reverso) error {
	ids := []string{}
	for _, it := range rv.Itens {
		ids = append(ids, textoDe(it, "item_id"))
	}
	var contado bool
	if err := tx.QueryRow(ctx, `WITH p AS (SELECT created_at FROM ia_passos WHERE id = $3)
		SELECT EXISTS (SELECT 1 FROM contagem_itens ci JOIN contagens c ON c.id = ci.contagem_id, p
				WHERE c.loja_id = $1 AND ci.item_id = ANY($2::uuid[]) AND ci.contado IS NOT NULL AND c.fechada_em > p.created_at)
			OR EXISTS (SELECT 1 FROM estoque_movimentos m, p WHERE m.loja_id = $1 AND m.item_id = ANY($2::uuid[]) AND m.origem = 'estorno_contagem' AND m.created_at > p.created_at)
			OR EXISTS (SELECT 1 FROM estoque_ajustes a, p WHERE a.loja_id = $1 AND a.tipo = 'zerar' AND a.created_at > p.created_at)`,
		rv.LojaID, ids, passo).Scan(&contado); err != nil {
		return err
	}
	if contado {
		return apperr.Conflict("O estoque destes produtos foi contado ou zerado depois deste ajuste, e desfazer somaria a quantidade novamente. Confira o saldo na tela de Estoque.")
	}
	return nil
}

// conferirVolta: a volta de uma transferência imediata, com os dois passos ligados depois, ficaria pendente de recebimento. A que está em
// trânsito não passa por aqui como volta: é cancelada.
func conferirVolta(ctx context.Context, tx pgx.Tx, id string) error {
	var situacao string
	if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT situacao FROM transferencias WHERE id = $1`, id), &situacao); err != nil || situacao != "concluida" {
		return err
	}
	cfg, err := estoque.LerConfig(ctx, tx)
	if err != nil {
		return err
	}
	if cfg.TransferenciaTransito {
		return apperr.Conflict("A transferência em dois passos foi ativada depois desta, e a volta ficaria aguardando recebimento. Nada foi desfeito: faça a volta pela tela de Transferências.")
	}
	return nil
}
