package iam

import (
	"context"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/perms"
)

// ConfirmarIdentidade é a reconfirmação de quem já está logado antes de uma ação sensível (exportar todos os dados da empresa, EXP-01):
// pede a senha atual (com o mesmo limite de tentativas da troca de senha) e, se a pessoa tem um segundo fator ligado, também um código:
// o do aplicativo autenticador (ou de recuperação) ou, com o código por WhatsApp/e-mail ligado, o código enviado (metodo «enviado»,
// pedido antes por EnviarCodigoConfirmacao). Os dois passam pelo mesmo bloqueio por código errado do login. Só sessão web: chave de API
// e agente não reconfirmam nada.
func (s *Service) ConfirmarIdentidade(ctx context.Context, senha, codigo, metodo string) error {
	p, err := perms.PrincipalUsuario(ctx)
	if err != nil {
		return err
	}
	if p.Tipo != "usuario" {
		return apperr.Forbidden("Esta ação só vale numa sessão do navegador: chave de API e agentes não podem fazê-la.")
	}
	if err := s.confirmarSenhaAtual(ctx, p, senha); err != nil {
		return err
	}
	var app, enviado bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM usuario_2fa WHERE user_id = $1 AND ativada_em IS NOT NULL),
			EXISTS (SELECT 1 FROM usuario_celular WHERE user_id = $1 AND codigo_2fa_em IS NOT NULL)`, p.UserID).Scan(&app, &enviado)
	}); err != nil {
		return err
	}
	if !app && !enviado {
		return nil
	}
	if codigo == "" {
		return apperr.Invalid(map[string]string{"codigo": "Informe o código da verificação em duas etapas."})
	}
	if metodo == "enviado" && enviado || metodo != "enviado" && !app {
		// código enviado por WhatsApp ou e-mail (o único fator ligado, ou o escolhido)
		return s.conferirCodigoDaConta(ctx, p.TenantID, p.UserID, codigo)
	}
	_, err = s.conferirCodigo(ctx, s.db.Tx, p.TenantID, p.UserID, codigo, false)
	return err
}
