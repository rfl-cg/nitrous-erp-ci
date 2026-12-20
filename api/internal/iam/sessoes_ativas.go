package iam

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/seguranca"
)

// SES-01 (LX-13 d): aparelhos e sessões ativas. Uma sessão é uma família de refresh tokens (family_id): o token vigente da
// família guarda o rótulo do aparelho, a rede mascarada e o instante da última renovação. Encerrar usa o MESMO caminho do Logout
// e da troca de senha (revogarFamilia sob a trava do usuário). A conferência da família viva em toda
// requisição (acessoDaSessao, PEN01-F01) derruba também o access token já emitido: o encerramento vale na hora.
//
// O bloqueio por aparelho, o aparelho confiável e o limite de sessões (PERM-20) estão em sessoes_aparelhos.go e sessoes_admin.go.

const (
	PermSessoesDeOutros = "usuarios.sessoes"
	maxAparelhoTexto    = 60
	minMotivoSessao     = 3
)

// SessaoAtiva é uma sessão aberta de uma pessoa. ID é o id da família: serve para encerrar, nunca abre a sessão.
type SessaoAtiva struct {
	ID          uuid.UUID `json:"id"`
	Aparelho    string    `json:"aparelho" doc:"Rótulo curto do navegador e do sistema, como «Chrome em Android»"`
	Rede        string    `json:"rede,omitempty" doc:"Começo do endereço de IP, como «203.0.*.*»"`
	EntrouEm    time.Time `json:"entrou_em"`
	UltimoUsoEm time.Time `json:"ultimo_uso_em" doc:"Última renovação da sessão (o acesso curto de 15 minutos renova sozinho enquanto a pessoa usa)"`
	Atual       bool      `json:"atual" doc:"É a sessão de quem fez a consulta"`
	// AparelhoID liga a sessão ao aparelho (PERM-20); vazio em sessão aberta antes disso ou por cliente sem cookie.
	AparelhoID *uuid.UUID `json:"aparelho_id,omitempty"`
	Confiavel  bool       `json:"confiavel,omitempty" doc:"O aparelho foi marcado como confiável"`
}

// SessoesAtivas é a resposta da lista.
type SessoesAtivas struct {
	Itens []SessaoAtiva `json:"itens"`
}

// aparelhoDaRequisicao devolve o rótulo curto e a rede mascarada da requisição (nulos quando não há), nunca o User-Agent nem o IP inteiros.
func aparelhoDaRequisicao(ctx context.Context) (aparelho, redeMasc *string) {
	if a := seguranca.ResumirNavegador(authctx.UserAgent(ctx)); a != "" {
		if utf8.RuneCountInString(a) > maxAparelhoTexto {
			a = string([]rune(a)[:maxAparelhoTexto])
		}
		aparelho = &a
	}
	if r := rede.MascararIP(authctx.IP(ctx)); r != "" {
		redeMasc = &r
	}
	return aparelho, redeMasc
}

func (s *Service) quemPede(ctx context.Context, soUsuario bool) (authctx.Principal, error) {
	p, err := perms.PrincipalUsuario(ctx)
	if err != nil {
		return p, err
	}
	if soUsuario && p.Tipo != "usuario" {
		return p, apperr.Forbidden("Chave de API e acesso de agentes não encerram sessões. Entre pelo navegador.")
	}
	return p, nil
}

// listarSessoes lê as sessões vigentes (uma por família) do usuário; quem chama já está numa transação com RLS.
func listarSessoes(ctx context.Context, tx pgx.Tx, uid, atual uuid.UUID) ([]SessaoAtiva, error) {
	rows, err := tx.Query(ctx, `SELECT r.family_id, coalesce(r.aparelho, ''), coalesce(r.ip_rede, ''),
			(SELECT min(f.created_at) FROM refresh_tokens f WHERE f.family_id = r.family_id), coalesce(r.ultimo_uso_em, r.created_at),
			r.aparelho_id, a.confiavel_em IS NOT NULL
		FROM refresh_tokens r LEFT JOIN sessoes_aparelhos a ON a.id = r.aparelho_id
		WHERE r.user_id = $1 AND r.revoked_at IS NULL AND r.expires_at > statement_timestamp()
		ORDER BY coalesce(r.ultimo_uso_em, r.created_at) DESC, r.id DESC`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SessaoAtiva{}
	for rows.Next() {
		var x SessaoAtiva
		if err := rows.Scan(&x.ID, &x.Aparelho, &x.Rede, &x.EntrouEm, &x.UltimoUsoEm, &x.AparelhoID, &x.Confiavel); err != nil {
			return nil, err
		}
		if x.Aparelho == "" {
			x.Aparelho = "Aparelho desconhecido"
		}
		x.Atual = atual != uuid.Nil && x.ID == atual
		out = append(out, x)
	}
	return out, rows.Err()
}

// MinhasSessoes lista as sessões abertas de quem está logado, marcando a atual.
// Chave de API (MCP) lê as sessões de quem a criou (Principal.LojasDe, SEG-20): o agente só enxerga a pessoa que o conectou.
func (s *Service) MinhasSessoes(ctx context.Context) (SessoesAtivas, error) {
	p, dono, err := perms.Dono(ctx, "Esta chave de API não está ligada a uma pessoa. Crie outra chave pelo navegador.")
	if err != nil {
		return SessoesAtivas{}, err
	}
	var out SessoesAtivas
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		out.Itens, e = listarSessoes(ctx, tx, dono, p.FamiliaSessao)
		return e
	})
	return out, err
}

// EncerrarMinhaSessao encerra uma sessão da própria pessoa. atual diz que era a sessão em uso (quem chama sai do sistema).
func (s *Service) EncerrarMinhaSessao(ctx context.Context, id uuid.UUID) (atual bool, err error) {
	p, err := s.quemPede(ctx, true)
	if err != nil {
		return false, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		return encerrarFamilia(ctx, tx, p.UserID, id, "o próprio usuário", "")
	})
	return err == nil && id == p.FamiliaSessao, err
}

// EncerrarOutrasSessoes encerra todas as sessões da pessoa, menos a atual. Devolve quantas encerrou.
func (s *Service) EncerrarOutrasSessoes(ctx context.Context) (int, error) {
	p, err := s.quemPede(ctx, true)
	if err != nil {
		return 0, err
	}
	if p.FamiliaSessao == uuid.Nil {
		return 0, apperr.Conflict("Não foi possível identificar a sua sessão atual. Entre novamente.")
	}
	var n int
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// mesma ordem do Logout e da troca de senha: trava o usuário e depois revoga
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, p.UserID); err != nil {
			return err
		}
		// conta famílias (sessões), não tokens: quem acabou de renovar tem dois tokens vivos na mesma família (o rotado em janela e o novo)
		if err := tx.QueryRow(ctx, `WITH r AS (UPDATE refresh_tokens SET revoked_at = statement_timestamp() WHERE id IN (
				SELECT id FROM refresh_tokens WHERE user_id = $1 AND family_id <> $2 AND (revoked_at IS NULL OR revoked_at > statement_timestamp()) ORDER BY id FOR UPDATE)
			RETURNING family_id) SELECT count(DISTINCT family_id) FROM r`, p.UserID, p.FamiliaSessao).Scan(&n); err != nil {
			return err
		}
		// as sessões da mesma pessoa nas outras empresas do grupo econômico também são «outras» (a mesma regra da troca de senha)
		if err := RevogarMembrosDaPessoa(ctx, tx, p.UserID); err != nil {
			return err
		}
		if n == 0 {
			return nil
		}
		return audit.Log(ctx, tx, "sessao", p.UserID, "sessoes_encerradas", map[string]any{"por": "o próprio usuário", "restantes": "só a atual"})
	})
	return n, err
}

// encerrarFamilia revoga a sessão id do usuário uid (404 se não for dele ou já estiver encerrada) e registra na auditoria.
func encerrarFamilia(ctx context.Context, tx pgx.Tx, uid, id uuid.UUID, por, motivo string) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, uid); err != nil {
		return err
	}
	var aparelho string
	err := tx.QueryRow(ctx, `SELECT coalesce(aparelho, '') FROM refresh_tokens WHERE user_id = $1 AND family_id = $2 AND revoked_at IS NULL AND expires_at > statement_timestamp() LIMIT 1`, uid, id).Scan(&aparelho)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound("Sessão")
	}
	if err != nil {
		return err
	}
	if n, err := revogarFamilia(ctx, tx, id); err != nil {
		return err
	} else if n == 0 {
		return apperr.NotFound("Sessão")
	}
	d := map[string]any{"sessao": id, "aparelho": aparelho, "por": por}
	if motivo != "" {
		d["motivo"] = motivo
	}
	return audit.Log(ctx, tx, "sessao", uid, "sessao_encerrada", d)
}

// sessoesDeOutro confere a permissão, o poder sobre a pessoa (mesma regra de desativar e redefinir 2FA) e que ela é da empresa.
func (s *Service) sessoesDeOutro(ctx context.Context, tx pgx.Tx, p authctx.Principal, uid uuid.UUID) error {
	if err := perms.Require(ctx, PermSessoesDeOutros); err != nil {
		return err
	}
	if uid == p.UserID {
		return apperr.Conflict("Para as suas próprias sessões, use «Aparelhos e sessões» no seu acesso.")
	}
	return ExigirPoderSobreUsuario(ctx, tx, uid) // RLS: usuário de outra empresa não existe aqui (404)
}

// SessoesDe lista as sessões de outra pessoa da empresa (permissão usuarios.sessoes).
func (s *Service) SessoesDe(ctx context.Context, uid uuid.UUID) (SessoesAtivas, error) {
	p, err := s.quemPede(ctx, true)
	if err != nil {
		return SessoesAtivas{}, err
	}
	var out SessoesAtivas
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.sessoesDeOutro(ctx, tx, p, uid); err != nil {
			return err
		}
		var e error
		out.Itens, e = listarSessoes(ctx, tx, uid, uuid.Nil)
		return e
	})
	return out, err
}

// EncerrarSessaoDe derruba uma sessão de outra pessoa da empresa. O motivo é obrigatório e vai para a auditoria.
func (s *Service) EncerrarSessaoDe(ctx context.Context, uid, id uuid.UUID, motivo string) error {
	p, err := s.quemPede(ctx, true)
	if err != nil {
		return err
	}
	motivo = strings.TrimSpace(motivo)
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.sessoesDeOutro(ctx, tx, p, uid); err != nil {
			return err
		}
		if utf8.RuneCountInString(motivo) < minMotivoSessao {
			return apperr.Invalid(map[string]string{"motivo": "Diga o motivo (pelo menos 3 letras)."})
		}
		return encerrarFamilia(ctx, tx, uid, id, "gestor "+p.Nome, motivo)
	})
}
