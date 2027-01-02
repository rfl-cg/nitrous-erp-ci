package plataforma

import (
	"context"
	"errors"
	"slices"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// CD-44: como o portão do console sabe qual rota está sendo chamada. opDono grava o OperationID no contexto; quem não veio por ele (ou
// um chamador interno, sem rota) só passa se for o dono.

type chaveOperacaoDoConsole struct{}

// metaOperacaoDoConsole marca a operação que grava o OperationID no contexto (a guarda confere que toda rota liberada a um papel a tem).
const metaOperacaoDoConsole = "console.operacao"

func comOperacaoDoConsole(o huma.Operation) huma.Operation {
	id := o.OperationID
	o.Middlewares = append(o.Middlewares, func(ctx huma.Context, next func(huma.Context)) {
		next(huma.WithValue(ctx, chaveOperacaoDoConsole{}, id))
	})
	meta := map[string]any{metaOperacaoDoConsole: true}
	for k, v := range o.Metadata {
		meta[k] = v
	}
	o.Metadata = meta
	return o
}

// NaRotaDoConsole devolve o contexto como se viesse da rota do console com este OperationID.
func NaRotaDoConsole(ctx context.Context, operacao string) context.Context {
	return context.WithValue(ctx, chaveOperacaoDoConsole{}, operacao)
}

func operacaoDoConsole(ctx context.Context) string {
	id, _ := ctx.Value(chaveOperacaoDoConsole{}).(string)
	return id
}

// equipeAlcanca diz se o papel pode chamar a rota. Rota sem classificação, ou sem id, é só do dono.
func equipeAlcanca(papel, operacao string) bool {
	return slices.Contains(acessoDoConsole[operacao], papel)
}

// telaDoConsole é uma tela do console e a rota que a carrega: o papel vê a tela quando pode chamar essa rota.
type telaDoConsole struct{ tela, operacao string }

// telasDoConsole são as telas que a equipe pode chegar a ver (o id é o do menu, em apps/console/src/app.tsx). Tela que não está aqui é
// só do dono.
var telasDoConsole = []telaDoConsole{
	{"visao", "plataforma-visao-geral"},
	{"vps", "plataforma-vps"},
	{"banco", "plataforma-banco"},
	{"filas", "plataforma-filas"},
	{"integracoes", "plataforma-integracoes"},
	{"status", "plataforma-status"},
	{"ideias", "plataforma-ideias"},
	{"planos", "plataforma-planos"},
	{"cupons", "plataforma-cupons"},
	{"custos", "plataforma-custos"},
	{"empresas", "plataforma-empresas"},
	{"ficha", "plataforma-empresa"}, // não é item do menu: diz se a lista de empresas abre a ficha
	{"saude", "plataforma-clientes-saude"},
	{"implantacao", "plataforma-implantacao"},
	{"uso", "plataforma-uso"},
	{"funil", "plataforma-funil"},
}

func telasDoPapel(papel string) []string {
	telas := []string{}
	for _, t := range telasDoConsole {
		if equipeAlcanca(papel, t.operacao) {
			telas = append(telas, t.tela)
		}
	}
	return telas
}

// papelNaEquipe devolve o papel vigente da pessoa ("" = não é da equipe). A conta precisa ser de uma empresa que também tem uma conta
// dona: assim o administrador de outra empresa não consegue redefinir a senha dela e entrar no console. A conferência é feita a cada
// requisição.
func (s *Service) papelNaEquipe(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (string, error) {
	var papel string
	err := tx.QueryRow(ctx, `SELECT e.papel FROM plataforma_equipe e JOIN users u ON u.id = e.user_id
		WHERE e.user_id = $1 AND e.removido_em IS NULL
		  AND EXISTS (SELECT 1 FROM users d WHERE d.tenant_id = u.tenant_id AND d.ativo AND lower(d.email) = ANY($2))`, userID, s.donos).Scan(&papel)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return papel, err
}
