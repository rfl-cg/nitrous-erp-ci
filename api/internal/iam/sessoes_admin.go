package iam

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// PERM-20: o que a administração faz com os aparelhos de outra pessoa (bloquear, confiar, encerrar tudo), a confirmação do próprio aparelho
// e as regras de sessão por grupo. O poder sobre a pessoa é o mesmo de encerrar a sessão dela (sessoesDeOutro): ninguém age sobre si
// (não há como se trancar) nem sobre quem tem mais poder (só outro administrador total mexe num administrador total).

// AparelhoPessoa é um aparelho já usado por uma pessoa.
type AparelhoPessoa struct {
	ID             uuid.UUID  `json:"id"`
	Aparelho       string     `json:"aparelho" doc:"Rótulo curto do navegador e do sistema"`
	Rede           string     `json:"rede,omitempty" doc:"Começo do último endereço de IP"`
	PrimeiroUsoEm  time.Time  `json:"primeiro_uso_em"`
	UltimoUsoEm    time.Time  `json:"ultimo_uso_em"`
	Confiavel      bool       `json:"confiavel"`
	BloqueadoEm    *time.Time `json:"bloqueado_em,omitempty"`
	MotivoBloqueio string     `json:"motivo_bloqueio,omitempty"`
	Sessoes        int        `json:"sessoes" doc:"Sessões abertas no momento neste aparelho"`
}

// AparelhosPessoa é a resposta da lista.
type AparelhosPessoa struct {
	Itens []AparelhoPessoa `json:"itens"`
}

// outraPessoa abre a transação de uma ação sobre outra pessoa: sessão de usuário, permissão usuarios.sessoes e poder sobre ela.
func (s *Service) outraPessoa(ctx context.Context, uid uuid.UUID, fn func(pgx.Tx, authctx.Principal) error) error {
	p, err := s.quemPede(ctx, true)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.sessoesDeOutro(ctx, tx, p, uid); err != nil {
			return err
		}
		return fn(tx, p)
	})
}

// AparelhosDe lista os aparelhos de outra pessoa da empresa (permissão usuarios.sessoes). Os bloqueados vêm primeiro: nunca somem do corte de 100.
func (s *Service) AparelhosDe(ctx context.Context, uid uuid.UUID) (AparelhosPessoa, error) {
	out := AparelhosPessoa{Itens: []AparelhoPessoa{}}
	err := s.outraPessoa(ctx, uid, func(tx pgx.Tx, _ authctx.Principal) error {
		rows, err := tx.Query(ctx, `SELECT a.id, coalesce(a.rotulo, 'Aparelho desconhecido'), coalesce(a.ip_rede, ''), a.criado_em, a.visto_em,
				a.confiavel_em IS NOT NULL, a.bloqueado_em, coalesce(a.bloqueio_motivo, ''),
				(SELECT count(DISTINCT r.family_id) FROM refresh_tokens r WHERE r.aparelho_id = a.id AND r.revoked_at IS NULL AND r.expires_at > statement_timestamp())
			FROM sessoes_aparelhos a WHERE a.usuario_id = $1 ORDER BY (a.bloqueado_em IS NULL), a.visto_em DESC, a.id DESC LIMIT 100`, uid)
		if err != nil {
			return err
		}
		itens, err := pgx.CollectRows(rows, pgx.RowToStructByPos[AparelhoPessoa])
		out.Itens = append(out.Itens, itens...)
		return err
	})
	return out, err
}

// motivoObrigatorio é o mesmo mínimo do encerramento de sessão: o motivo fica na auditoria.
func motivoObrigatorio(motivo string) (string, error) {
	motivo = strings.TrimSpace(motivo)
	if utf8.RuneCountInString(motivo) < minMotivoSessao {
		return "", apperr.Invalid(map[string]string{"motivo": "Informe o motivo (pelo menos 3 caracteres)."})
	}
	return motivo, nil
}

// aparelhoDe trava o aparelho da pessoa (404 se não for dela).
func aparelhoDe(ctx context.Context, tx pgx.Tx, uid, id uuid.UUID) (bloqueado bool, rotulo string, err error) {
	err = tx.QueryRow(ctx, `SELECT bloqueado_em IS NOT NULL, coalesce(rotulo, '') FROM sessoes_aparelhos WHERE id = $1 AND usuario_id = $2 FOR UPDATE`, id, uid).
		Scan(&bloqueado, &rotulo)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, "", apperr.NotFound("Aparelho")
	}
	return bloqueado, rotulo, err
}

// BloquearAparelho encerra as sessões do aparelho e recusa a próxima entrada dele. Bloquear também tira a confiança.
func (s *Service) BloquearAparelho(ctx context.Context, uid, id uuid.UUID, motivo string) error {
	return s.outraPessoa(ctx, uid, func(tx pgx.Tx, p authctx.Principal) error {
		motivo, err := motivoObrigatorio(motivo)
		if err != nil {
			return err
		}
		// mesma ordem do login e do logout: trava o usuário antes do resto, para uma entrada em voo não escapar
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, uid); err != nil {
			return err
		}
		_, rotulo, err := aparelhoDe(ctx, tx, uid, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sessoes_aparelhos SET bloqueado_em = now(), bloqueado_por = $2, bloqueio_motivo = $3, confiavel_em = NULL, confiavel_por = NULL
			WHERE id = $1`, id, p.UserID, motivo); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = statement_timestamp() WHERE family_id IN
				(SELECT family_id FROM refresh_tokens WHERE user_id = $1 AND aparelho_id = $2)
			AND (revoked_at IS NULL OR revoked_at > statement_timestamp())`, uid, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "sessao", uid, "aparelho_bloqueado", map[string]any{"aparelho_id": id, "aparelho": rotulo, "motivo": motivo})
	})
}

// DesbloquearAparelho deixa o aparelho entrar de novo (sem confiança).
func (s *Service) DesbloquearAparelho(ctx context.Context, uid, id uuid.UUID) error {
	return s.outraPessoa(ctx, uid, func(tx pgx.Tx, _ authctx.Principal) error {
		bloqueado, rotulo, err := aparelhoDe(ctx, tx, uid, id)
		if err != nil || !bloqueado {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE sessoes_aparelhos SET bloqueado_em = NULL, bloqueado_por = NULL, bloqueio_motivo = NULL WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "sessao", uid, "aparelho_desbloqueado", map[string]any{"aparelho_id": id, "aparelho": rotulo})
	})
}

// ConfiarAparelho marca (ou desmarca) o aparelho como confiável. Vale na próxima renovação da sessão dele (até 15 minutos).
func (s *Service) ConfiarAparelho(ctx context.Context, uid, id uuid.UUID, confiavel bool) error {
	return s.outraPessoa(ctx, uid, func(tx pgx.Tx, p authctx.Principal) error {
		bloqueado, rotulo, err := aparelhoDe(ctx, tx, uid, id)
		if err != nil {
			return err
		}
		if confiavel && bloqueado {
			return apperr.Conflict("Este aparelho está bloqueado. Desbloqueie antes de confiar nele.")
		}
		acao := "aparelho_confiado"
		if !confiavel {
			acao = "aparelho_desconfiado"
		}
		if _, err := tx.Exec(ctx, `UPDATE sessoes_aparelhos SET confiavel_em = CASE WHEN $2 THEN now() END, confiavel_por = CASE WHEN $2 THEN $3::uuid END
			WHERE id = $1`, id, confiavel, p.UserID); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "sessao", uid, acao, map[string]any{"aparelho_id": id, "aparelho": rotulo})
	})
}

// EncerrarTodasSessoesDe derruba todas as sessões de outra pessoa (devolve quantas). O motivo vai para a auditoria.
func (s *Service) EncerrarTodasSessoesDe(ctx context.Context, uid uuid.UUID, motivo string) (int, error) {
	var n int
	err := s.outraPessoa(ctx, uid, func(tx pgx.Tx, p authctx.Principal) error {
		motivo, err := motivoObrigatorio(motivo)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, uid); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(DISTINCT family_id) FROM refresh_tokens WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > statement_timestamp()`, uid).Scan(&n); err != nil {
			return err
		}
		if err := RevogarSessoes(ctx, tx, uid); err != nil {
			return err
		}
		if err := RevogarMembrosDaPessoa(ctx, tx, uid); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "sessao", uid, "sessoes_encerradas", map[string]any{"por": "gestor " + p.Nome, "motivo": motivo, "quantas": n})
	})
	return n, err
}

// ConfiarMeuAparelho é o caminho da própria pessoa: com o código do aplicativo da verificação em duas etapas, se a regra do grupo permite.
// A sessão restrita não consegue LIGAR a verificação (é escrita), então só quem já a tinha usa este caminho.
func (s *Service) ConfiarMeuAparelho(ctx context.Context, codigo string) error {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return err
	}
	var aparelho *uuid.UUID
	var pol acesso.PoliticaSessao
	var tem2FA, bloqueado bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT r.aparelho_id, coalesce(a.bloqueado_em IS NOT NULL, false) FROM refresh_tokens r LEFT JOIN sessoes_aparelhos a ON a.id = r.aparelho_id
			WHERE r.user_id = $1 AND r.family_id = $2 AND r.revoked_at IS NULL LIMIT 1`,
			p.UserID, p.FamiliaSessao).Scan(&aparelho, &bloqueado); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM usuario_2fa WHERE user_id = $1 AND ativada_em IS NOT NULL)`, p.UserID).Scan(&tem2FA); err != nil {
			return err
		}
		var e error
		pol, e = politicaDeSessao(ctx, tx, p.UserID)
		return e
	}); err != nil {
		return err
	}
	switch {
	case !pol.ConfiarCom2FA:
		return apperr.Forbidden("Nesta empresa somente o administrador pode confiar em um aparelho. Solicite a ele.")
	case aparelho == nil:
		return apperr.Conflict("Não foi possível identificar este aparelho. Saia e entre novamente.")
	case !tem2FA:
		return apperr.Conflict("Você não tem a verificação em duas etapas ativada. Solicite ao administrador que confie neste aparelho.")
	case bloqueado:
		// antes de gastar o código: um código de recuperação usado numa recusa não volta
		return apperr.Conflict("Este aparelho está bloqueado. Fale com o administrador.")
	}
	if _, err := s.conferirCodigo(ctx, s.db.Tx, p.TenantID, p.UserID, codigo, false); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE sessoes_aparelhos SET confiavel_em = now(), confiavel_por = $2 WHERE id = $1 AND usuario_id = $2 AND bloqueado_em IS NULL`,
			*aparelho, p.UserID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 { // bloqueado no meio do caminho: não finge que confiou
			return apperr.Conflict("Este aparelho está bloqueado. Fale com o administrador.")
		}
		return audit.Log(ctx, tx, "sessao", p.UserID, "aparelho_confiado", map[string]any{"aparelho_id": *aparelho, "por": "a própria pessoa (2FA)"})
	})
}

// ---------- Regras de sessão por grupo ----------

// RegraSessaoGrupo é a regra de um grupo. Sem limite e sem exigir aparelho confiável é o padrão (nada muda).
type RegraSessaoGrupo struct {
	GrupoID        uuid.UUID `json:"grupo_id"`
	Grupo          string    `json:"grupo,omitempty" readOnly:"true" required:"false"`
	SessoesMax     int       `json:"sessoes_max" minimum:"0" maximum:"50" doc:"Sessões simultâneas por pessoa; 0 = sem limite"`
	AoExceder      string    `json:"ao_exceder,omitempty" required:"false" enum:"encerrar_antiga,recusar" doc:"No limite: encerrar a sessão mais parada (padrão) ou recusar a entrada"`
	ExigeConfiavel bool      `json:"exige_confiavel" doc:"Aparelho ainda não confiável entra em somente leitura"`
	ConfiarCom2FA  bool      `json:"confiar_com_2fa" doc:"A própria pessoa pode confiar no aparelho com o código da verificação em duas etapas"`
}

// RegrasSessao é a resposta das regras. EmVigor diz se elas valem agora (módulo «config» em «ativo»).
type RegrasSessao struct {
	Modo    string             `json:"modo" enum:"compat,sombra,ativo" doc:"Modo do controle de acesso de Configurações na empresa"`
	EmVigor bool               `json:"em_vigor" doc:"As regras só valem com o modo «ativo»; em «sombra» apenas registram a diferença"`
	Grupos  []RegraSessaoGrupo `json:"grupos"`
}

// RegrasSessaoInput troca as regras dos grupos enviados (os demais ficam como estão).
type RegrasSessaoInput struct {
	Grupos []RegraSessaoGrupo `json:"grupos" maxItems:"200"`
}

// ListarRegrasSessao devolve todos os grupos com a regra de cada um (permissão config.grupos).
func (s *Service) ListarRegrasSessao(ctx context.Context) (RegrasSessao, error) {
	if err := perms.Require(ctx, "config.grupos"); err != nil {
		return RegrasSessao{}, err
	}
	out := RegrasSessao{Grupos: []RegraSessaoGrupo{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var bruto []byte
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT modo FROM acesso_config), '{}'::jsonb)`).Scan(&bruto); err != nil {
			return err
		}
		modo := acesso.ModoSessoes(acesso.LerModos(bruto))
		out.Modo, out.EmVigor = string(modo), modo == acesso.ModoAtivo
		rows, err := tx.Query(ctx, `SELECT g.id, g.nome, coalesce(p.sessoes_max, 0), coalesce(p.ao_exceder, 'encerrar_antiga'),
				coalesce(p.exige_confiavel, false), coalesce(p.confiar_com_2fa, false)
			FROM grupos_acesso g LEFT JOIN sessoes_politicas p ON p.grupo_id = g.id ORDER BY g.nome, g.id`)
		if err != nil {
			return err
		}
		itens, err := pgx.CollectRows(rows, pgx.RowToStructByPos[RegraSessaoGrupo])
		out.Grupos = append(out.Grupos, itens...)
		return err
	})
	return out, err
}

// SalvarRegrasSessao grava as regras dos grupos enviados. Regra sem limite e sem exigência apaga a linha.
func (s *Service) SalvarRegrasSessao(ctx context.Context, in RegrasSessaoInput) (RegrasSessao, error) {
	if err := perms.Require(ctx, "config.grupos"); err != nil {
		return RegrasSessao{}, err
	}
	p := authctx.Atual(ctx)
	campos := apperr.Fields{}
	ids := make([]uuid.UUID, 0, len(in.Grupos))
	for i, g := range in.Grupos {
		ids = append(ids, g.GrupoID)
		if g.SessoesMax < 0 || g.SessoesMax > 50 {
			campos["grupos."+strconv.Itoa(i)+".sessoes_max"] = "Informe de 1 a 50, ou 0 para não limitar."
		}
		if g.AoExceder != "" && g.AoExceder != "encerrar_antiga" && g.AoExceder != "recusar" {
			campos["grupos."+strconv.Itoa(i)+".ao_exceder"] = "Escolha encerrar a sessão mais inativa ou recusar a entrada."
		}
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if len(ids) > 0 {
			if err := db.ConferirIds(ctx, tx, campos, "grupos", db.GruposAcesso, "Algum grupo escolhido não existe.", ids...); err != nil {
				return err
			}
		}
		if len(campos) > 0 {
			return apperr.Invalid(campos)
		}
		for _, g := range in.Grupos {
			if g.SessoesMax == 0 && !g.ExigeConfiavel {
				if _, err := tx.Exec(ctx, `DELETE FROM sessoes_politicas WHERE grupo_id = $1`, g.GrupoID); err != nil {
					return err
				}
				continue
			}
			var max *int
			if g.SessoesMax > 0 {
				max = &g.SessoesMax
			}
			if g.AoExceder == "" {
				g.AoExceder = "encerrar_antiga"
			}
			if _, err := tx.Exec(ctx, `INSERT INTO sessoes_politicas (grupo_id, sessoes_max, ao_exceder, exige_confiavel, confiar_com_2fa, atualizado_por)
				VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (tenant_id, grupo_id) DO UPDATE SET sessoes_max = excluded.sessoes_max, ao_exceder = excluded.ao_exceder,
				exige_confiavel = excluded.exige_confiavel, confiar_com_2fa = excluded.confiar_com_2fa, atualizado_em = now(), atualizado_por = excluded.atualizado_por`,
				g.GrupoID, max, g.AoExceder, g.ExigeConfiavel, g.ExigeConfiavel && g.ConfiarCom2FA, p.UserID); err != nil {
				return err
			}
		}
		if err := s.naoTrancarQuemSalva(ctx, tx, p); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "sessoes_politicas", p.TenantID, "salvas", map[string]any{"grupos": in.Grupos})
	})
	if err != nil {
		return RegrasSessao{}, err
	}
	return s.ListarRegrasSessao(ctx)
}

// naoTrancarQuemSalva recusa (e desfaz) a regra que deixaria quem a salva em somente leitura neste aparelho: ele não conseguiria mais mexer na
// própria regra. Quem tem acesso total (`*`) nunca é restringido; os demais precisam estar num aparelho já confiável.
func (s *Service) naoTrancarQuemSalva(ctx context.Context, tx pgx.Tx, p authctx.Principal) error {
	if ehDono(p.Perms) {
		return nil
	}
	pol, err := politicaDeSessao(ctx, tx, p.UserID)
	if err != nil || !pol.ExigeConfiavel {
		return err
	}
	var confiado bool
	if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT a.confiavel_em IS NOT NULL FROM refresh_tokens r JOIN sessoes_aparelhos a ON a.id = r.aparelho_id
		WHERE r.user_id = $1 AND r.family_id = $2 AND r.revoked_at IS NULL LIMIT 1), false)`, p.UserID, p.FamiliaSessao).Scan(&confiado); err != nil {
		return err
	}
	if acesso.SessaoRestrita(pol, false, confiado) {
		return apperr.ConflictCode("regra_tranca_voce", "Esta regra deixaria você em somente leitura neste aparelho e você não conseguiria desfazê-la. Solicite a outro administrador (ou ao dono) que confie neste aparelho antes.")
	}
	return nil
}
