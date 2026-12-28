package atendimentoia

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/notificacoes"
)

// Motivos em português, para o aviso do sino e para a linha do tempo.
var textoMotivo = map[string]string{
	MotivoPediuHumano: "pediu atendimento humano",
	MotivoReclamacao:  "fez uma reclamação",
	MotivoNegociacao:  "quer negociar preço ou desconto",
	MotivoPagamento:   "tratou de pagamento ou cobrança",
	MotivoNaoSei:      "fez uma pergunta que a IA não soube responder",
	MotivoOutro:       "pediu algo que a IA não pode fazer",
	MotivoLimite:      "passou do limite de respostas automáticas do dia",
	MotivoTeto:        "o limite de gasto da IA foi atingido",
	MotivoAnexo:       "enviou uma imagem, áudio ou documento",
	MotivoErroIA:      "a IA ficou indisponível",
}

// avisarSino avisa, no sino de quem pode responder conversas (permissão e preferência do tipo vêm do catálogo de notificacoes), que uma
// conversa espera uma pessoa. Usa o emissor comum de avisos, na transação que muda o estado da conversa.
func avisarSino(ctx context.Context, tx pgx.Tx, conversa, evento uuid.UUID, motivo string) error {
	var nome string
	if err := tx.QueryRow(ctx, `SELECT nome FROM msg_conversas WHERE id = $1`, conversa).Scan(&nome); err != nil {
		return err
	}
	if strings.TrimSpace(nome) == "" {
		nome = "Um cliente"
	}
	texto := textoMotivo[motivo]
	if texto == "" {
		texto = "precisa de atendimento humano"
	}
	_, err := notificacoes.AvisarEmpresaTx(ctx, tx, notificacoes.NovoAviso{Tipo: AvisoSino, EventoID: evento, Titulo: "Conversa precisa de atendente",
		Texto: nome + " " + texto + ".", Link: "/vendas/conversas"})
	return err
}
