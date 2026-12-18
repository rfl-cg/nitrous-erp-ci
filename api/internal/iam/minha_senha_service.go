package iam

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/perms"
)

const (
	// Troca de senha: no máximo senhaMaxErros tentativas com a senha atual por usuário dentro de senhaJanela; o acerto zera.
	senhaMaxErros = 5
	senhaJanela   = 15 * time.Minute
)

// LimitarTrocaSenha troca o limite de tentativas da senha atual por usuário (a janela é fixa). n <= 0 mantém o padrão.
func (s *Service) LimitarTrocaSenha(n int) {
	if n > 0 {
		s.senhaFalha = limite.NovoLimitador(n, senhaJanela)
	}
}

// TrocarMinhaSenhaInput: a troca exige a senha atual, mesmo com a sessão aberta (quem pega um computador logado não
// consegue trancar o dono para fora).
type TrocarMinhaSenhaInput struct {
	SenhaAtual string `json:"senha_atual" minLength:"1" writeOnly:"true"`
	SenhaNova  string `json:"senha_nova" minLength:"1" writeOnly:"true" doc:"Pelo menos 8 caracteres e diferente da atual"`
}

// TrocarMinhaSenha troca a senha de quem está logado. Só sessão web (JWT): chave de API e token OAuth do MCP não
// trocam senha. A senha atual passa pelo mesmo limite de tentativas do login (por usuário), com o Argon2id fora da
// transação. Dá certo: revoga todos os refresh tokens do usuário MENOS o da sessão atual (refreshAtual; sem ele ou de
// outro usuário, revoga todos). Os access tokens já emitidos valem até expirar (15 min), como na troca pelo admin.
func (s *Service) TrocarMinhaSenha(ctx context.Context, in TrocarMinhaSenhaInput, refreshAtual string) error {
	p, err := perms.PrincipalUsuario(ctx)
	if err != nil {
		return err
	}
	if p.Tipo != "usuario" {
		return apperr.Forbidden("Chave de API e acesso de agentes não trocam a senha. Entre pelo navegador.")
	}
	chave := p.UserID.String()
	if espera, ok := s.senhaFalha.Permitir(chave); !ok {
		return apperr.TooManyRequests("Muitas tentativas com a senha atual. Aguarde alguns minutos e tente de novo.", espera)
	}
	// O Argon2id roda fora de qualquer transação: esperar vaga no semáforo não segura conexão do pool.
	var u usuarioSessao
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		u, err = s.carregar(ctx, tx, "u.id = $1", p.UserID)
		return err
	}); err != nil {
		return apperr.Unauthorized("Sua sessão expirou. Entre novamente.")
	}
	if err := s.checarAcesso(ctx, u); err != nil {
		return err
	}
	certa, err := ConfereSenha(ctx, u.senhaHash, in.SenhaAtual)
	if err != nil {
		return err
	}
	if !certa {
		return apperr.Invalid(map[string]string{"senha_atual": "Senha atual incorreta."})
	}
	f := apperr.Fields{}
	validaSenha(f, "senha_nova", in.SenhaNova)
	if len(in.SenhaNova) >= 8 && in.SenhaNova == in.SenhaAtual {
		f.Add("senha_nova", "A nova senha precisa ser diferente da atual.")
	}
	if err := f.Err(); err != nil {
		return err
	}
	s.senhaFalha.Zerar(chave)
	novoHash, err := HashSenha(ctx, in.SenhaNova)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		// relê com trava: troca de senha, desativação ou novo acesso feito enquanto o Argon2id rodava vale aqui
		atual, err := s.carregar(ctx, tx, "u.id = $1 FOR UPDATE OF u", p.UserID)
		if err != nil || atual.senhaHash != u.senhaHash {
			return apperr.Unauthorized("Sua sessão expirou. Entre novamente.")
		}
		if err := s.checarAcesso(ctx, atual); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET senha_hash = $2 WHERE id = $1`, p.UserID, novoHash); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = now() WHERE user_id = $1 AND (revoked_at IS NULL OR revoked_at > now()) AND (token_hash <> $2 OR rotated_at IS NOT NULL)`,
			p.UserID, sha(refreshAtual)); err != nil {
			return err
		}
		if err := RevogarMembrosDaPessoa(ctx, tx, p.UserID); err != nil {
			return err
		}
		// o link de "esqueci a senha" pedido antes da troca não vale depois
		if err := RevogarLinksSenha(ctx, tx, p.UserID); err != nil {
			return err
		}
		// aparece em "Eventos" da ficha do funcionário, quando há ficha; sem ela, fica como evento do usuário
		entidade, id := "usuario", p.UserID
		fid, ok, err := db.FuncionarioDoUsuario(ctx, tx, p.UserID)
		if err != nil {
			return err
		}
		if ok {
			entidade, id = "funcionario", fid
		}
		return audit.Log(ctx, tx, entidade, id, "senha_trocada", nil)
	})
}
