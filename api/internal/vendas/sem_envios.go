package vendas

import "context"

type semEnviosChave struct{}

// SemEnvios marca o contexto de quem cria vendas que não podem ter nenhum efeito para fora (DEMO-01, dados de exemplo): depois de
// gravar, o service não envia a mensagem da situação (e-mail ou WhatsApp) e não gera nem emite nota fiscal (de produto ou de
// serviço) pela automação da situação. O resto da venda (estoque, financeiro, numeração) acontece normalmente, dentro da transação.
//
// Uso: `ctx = vendas.SemEnvios(ctx)` antes de Criar. O contexto vale só para essa chamada; nenhuma rota de API ou MCP o liga.
func SemEnvios(ctx context.Context) context.Context {
	return context.WithValue(ctx, semEnviosChave{}, true)
}

func semEnvios(ctx context.Context) bool {
	v, _ := ctx.Value(semEnviosChave{}).(bool)
	return v
}
