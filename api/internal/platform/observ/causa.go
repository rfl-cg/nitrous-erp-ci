package observ

import (
	"context"
	"log/slog"
	"strconv"

	"nitrous/api/internal/platform/apperr"
)

// CausaDoErro registra a causa guardada num erro de domínio (apperr.Error.Causa, ROB-40): log e aviso ao Sentry. É o único lugar que
// faz isso, e os dois canais chamam (HTTP em httpapi.Err, MCP em mcpserver.erro, MCP-32): a frase que o usuário ou o agente recebe
// não muda e a causa nunca vai para ela (pode ter dado pessoal). Erro sem causa não registra nada. canal é «http» ou «mcp».
//
// Cada tipo de erro com causa tem o próprio nome de log e de aviso (quem investiga filtra por ele); tipo novo cai no padrão. Para
// um tipo ganhar nome (o ConflictCausa do ROB-69, o IndisponivelCausa do ROB-67), acrescente um case aqui, não um log no canal.
func CausaDoErro(ctx context.Context, canal string, e *apperr.Error) {
	if e == nil || e.Causa == nil {
		return
	}
	msg, operacao, tipo := "erro com causa", "erro_com_causa", e.Code
	switch e.Kind {
	case apperr.KindInvalid:
		// a entrada que o servidor não conseguiu ler é falha nossa, não do usuário
		msg, operacao, tipo = "entrada ilegível", "entrada_ilegivel", "entrada-ilegivel"
	case apperr.KindConflict:
		// o conflito que nasce de uma falha de baixo (e-mail que não abre, configuração quebrada); sem Code, a frase (fixa) agrupa
		msg, operacao = "conflito com causa", "conflito_com_causa"
		if tipo == "" {
			tipo = e.Msg
		}
	default:
		if tipo == "" {
			tipo = "tipo-" + strconv.Itoa(int(e.Kind))
		}
	}
	slog.WarnContext(ctx, msg, "canal_detalhe", canal, "tipo_detalhe", e.Kind, "mensagem", e.Msg, "err", Mascarar(e.Causa.Error()))
	if e.Kind == apperr.KindUnavailable {
		return // a falha de infraestrutura já foi enviada ao Sentry (observ.Falha) por quem criou o erro (ROB-67): só o log, sem duplicar
	}
	Aviso(ctx, canal+"."+operacao, tipo, e.Causa)
}
