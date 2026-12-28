package satisfacao

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// PermTodosVendedores: quem tem vê as respostas de todos os vendedores; os demais, só as das vendas do vendedor ligado ao seu usuário
// (a mesma regra dos cartões de venda do Painel).
const PermTodosVendedores = "vendas.comissoes.todos"

// EscopoVendedor devolve o vendedor a que o usuário fica restrito (vazio = todos). Sem a permissão e sem funcionário ligado ao
// usuário, a restrição é a um id que não existe: não vê resposta nenhuma (nunca «todas»).
func EscopoVendedor(ctx context.Context, tx pgx.Tx) (string, error) {
	if perms.Has(ctx, PermTodosVendedores) {
		return "", nil
	}
	// DonoID: o usuário, ou o criador da chave de API (a chave mcp:read não leva PermTodosVendedores, SEG-17/SEG-20: vê o que o vendedor
	// de quem a criou vê)
	p, ok := authctx.From(ctx)
	if !ok || p.DonoID() == uuid.Nil {
		return uuid.Nil.String(), nil
	}
	id, ok, err := acesso.FuncionarioDoPrincipal(ctx, tx) // também usa o DonoID
	if err != nil || !ok {
		return uuid.Nil.String(), err
	}
	return id.String(), nil
}
