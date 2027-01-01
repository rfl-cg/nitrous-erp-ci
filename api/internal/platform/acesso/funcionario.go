package acesso

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
)

// FuncionarioDoPrincipal devolve o funcionário (não excluído) por trás do principal do contexto, no tx da empresa (RLS): o
// usuário da sessão ou do OAuth, ou o criador da chave de API (authctx.Principal.DonoID). É o ponto único da consulta
// «pessoa → funcionário» que as regras «só os meus» (comissões, metas, painel, rotas, flex...) repetiam em oito cópias
// (permissoes-v2.md §1.4). Sem principal, sem dono (contador) ou sem funcionário ligado devolve ok=false, sem erro; só falha de
// banco volta em err. Cada chamador decide o que fazer quando não há vínculo, porque a mensagem de cada tela é diferente.
func FuncionarioDoPrincipal(ctx context.Context, tx pgx.Tx) (uuid.UUID, bool, error) {
	p, ok := authctx.From(ctx)
	if !ok || p.Beneficiado() == uuid.Nil {
		return uuid.Nil, false, nil
	}
	return db.FuncionarioDoUsuario(ctx, tx, p.Beneficiado())
}
