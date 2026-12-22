package relatorios

import (
	"context"

	"nitrous/api/internal/aprovacao"
)

// protegerSaida passa a tabela pelo guarda único de exportação (aprovacao.ProtegerSaida): motivo, aprovação presa ao conteúdo e marca.
// Vale para a tela, a exportação, o PDF e o relatório agendado (que roda com as regras de quem agendou).
func (s *Service) protegerSaida(ctx context.Context, p Pedido, t Tabela) (Tabela, error) {
	origem, err := aprovacao.NewService(s.db).ProtegerSaida(ctx, aprovacao.Saida{Modulo: "relatorios", Titulo: t.Titulo, Cabecalho: t.Cabecalho,
		Linhas: t.Linhas, Motivo: p.MotivoExportacao, Pedir: p.pedirAprovacao, Agendada: agendada(ctx)})
	if err != nil {
		return Tabela{}, err
	}
	t.origem = origem
	return t, nil
}

type chaveAgendada struct{}

// ComAgendada marca o contexto da rodada de um relatório agendado: sem pessoa na tela, uma exportação que exige aprovação falha em vez de pedir.
func ComAgendada(ctx context.Context) context.Context {
	return context.WithValue(ctx, chaveAgendada{}, true)
}

func agendada(ctx context.Context) bool { b, _ := ctx.Value(chaveAgendada{}).(bool); return b }
