package iam

import (
	"context"
	"crypto/sha256"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/seguranca"
)

// PERM-20 (permissoes-v2.md §16): o aparelho de cada sessão e as regras de sessão na entrada e na renovação. A decisão é de
// platform/acesso/sessoes.go; aqui ficam as leituras, o encerramento (o mesmo revogarFamilia do «Sair») e os alertas. Tudo roda na
// transação que emite o token, com o usuário travado: duas entradas ao mesmo tempo não passam do limite.

// Tipos de problema que a tela reconhece.
const (
	CodigoAparelhoBloqueado = "aparelho-bloqueado"
	CodigoLimiteDeSessoes   = "limite-de-sessoes"
	msgAparelhoBloqueado    = "Este aparelho foi bloqueado pelo administrador da empresa. Fale com ele para acessar novamente por este aparelho."
	msgLimiteDeSessoes      = "Você já está no número máximo de sessões abertas. Saia em outro aparelho ou solicite ao administrador o encerramento de uma sessão."
)

// diasSemUsoAparelho: aparelho sem uso há mais que isso, sem confiança nem bloqueio, sai da lista (entrada em janela anônima cria um por vez).
const diasSemUsoAparelho = 180

type aparelhoSessao struct {
	id       *uuid.UUID
	restrita bool
}

// noTenant roda fn com a empresa definida na transação e devolve a definição anterior. O login e a renovação são do nitrous_sys, sem
// empresa: assim a tenant_isolation das tabelas de aparelho vale também para eles, sem policy que enxergue todas as empresas.
func noTenant(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, fn func() error) error {
	var antes string
	if err := tx.QueryRow(ctx, `SELECT coalesce(current_setting('app.tenant_id', true), '')`).Scan(&antes); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenant.String()); err != nil {
		return err
	}
	if err := fn(); err != nil {
		return err // a transação será desfeita, com a definição junto
	}
	_, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, antes)
	return err
}

type aparelhoLido struct {
	id                  uuid.UUID
	bloqueado, confiado bool
}

// impressaoAparelho é o que fica no banco: o hash do identificador do navegador. O User-Agent fica de fora de propósito, para trocar o texto do
// navegador não desfazer um bloqueio.
func impressaoAparelho(id string) []byte {
	h := sha256.Sum256([]byte("web|" + id))
	return h[:]
}

// registrarAparelho acha ou cria o aparelho da requisição para a pessoa. Sem identificador (cliente de API em modo=token) devolve nil.
func registrarAparelho(ctx context.Context, tx pgx.Tx, tenant, uid uuid.UUID) (*aparelhoLido, error) {
	id := authctx.Aparelho(ctx)
	if id == "" {
		return nil, nil
	}
	rotulo, redeMasc := aparelhoDaRequisicao(ctx)
	var a aparelhoLido
	var novo bool
	if err := tx.QueryRow(ctx, `INSERT INTO sessoes_aparelhos (id, tenant_id, usuario_id, impressao, rotulo, ip_rede) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (tenant_id, usuario_id, impressao) DO UPDATE SET visto_em = now(),
			rotulo = coalesce(excluded.rotulo, sessoes_aparelhos.rotulo), ip_rede = coalesce(excluded.ip_rede, sessoes_aparelhos.ip_rede)
		RETURNING id, bloqueado_em IS NOT NULL, confiavel_em IS NOT NULL, (xmax = 0)`,
		uuid.Must(uuid.NewV7()), tenant, uid, impressaoAparelho(id), rotulo, redeMasc).Scan(&a.id, &a.bloqueado, &a.confiado, &novo); err != nil {
		return nil, err
	}
	if novo {
		if _, err := tx.Exec(ctx, `DELETE FROM sessoes_aparelhos WHERE usuario_id = $1 AND confiavel_em IS NULL AND bloqueado_em IS NULL
			AND visto_em < now() - make_interval(days => $2)`, uid, diasSemUsoAparelho); err != nil {
			return nil, err
		}
	}
	return &a, nil
}

// politicaDeSessao combina as regras dos grupos da pessoa (o principal e os adicionais vigentes).
func politicaDeSessao(ctx context.Context, tx pgx.Tx, uid uuid.UUID) (acesso.PoliticaSessao, error) {
	rows, err := tx.Query(ctx, `SELECT coalesce(p.sessoes_max, 0), p.ao_exceder = 'recusar', p.exige_confiavel, p.confiar_com_2fa
		FROM sessoes_politicas p WHERE p.grupo_id IN (
			SELECT grupo_id FROM users WHERE id = $1
			UNION SELECT grupo_id FROM usuario_grupos WHERE usuario_id = $1
				AND (valido_de IS NULL OR valido_de <= now()) AND (valido_ate IS NULL OR valido_ate > now()))`, uid)
	if err != nil {
		return acesso.PoliticaSessao{}, err
	}
	ps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (acesso.PoliticaSessao, error) {
		var p acesso.PoliticaSessao
		err := r.Scan(&p.Max, &p.Recusar, &p.ExigeConfiavel, &p.ConfiarCom2FA)
		return p, err
	})
	return acesso.CombinarSessoes(ps), err
}

func ehDono(perms []string) bool { return slices.Contains(perms, "*") }

// aoAbrirSessao aplica o bloqueio de aparelho (sempre) e as regras da empresa (módulo «config» em «ativo») a uma sessão nova.
func (s *Service) aoAbrirSessao(ctx context.Context, tx pgx.Tx, ss sessao, familia uuid.UUID) (aparelhoSessao, error) {
	var out aparelhoSessao
	err := noTenant(ctx, tx, ss.tenantID, func() error {
		a, err := registrarAparelho(ctx, tx, ss.tenantID, ss.userID)
		if err != nil {
			return err
		}
		if a != nil {
			if a.bloqueado {
				s.alertarSessao(ctx, ss, seguranca.SessaoAparelhoBloqueado, "aparelho:"+a.id.String(),
					"Aparelho bloqueado tentou entrar: "+ss.nome, ss.nome+" (ou alguém com a senha) tentou entrar por um aparelho bloqueado.")
				s.auditarRecusaSessao(ctx, ss, "entrada_recusada_aparelho_bloqueado")
				return apperr.ForbiddenCode(CodigoAparelhoBloqueado, msgAparelhoBloqueado)
			}
			out.id = &a.id
		}
		modo := acesso.ModoSessoes(ss.modos)
		if modo == acesso.ModoCompat {
			return nil
		}
		pol, err := politicaDeSessao(ctx, tx, ss.userID)
		if err != nil || !pol.Restringe() {
			return err
		}
		var abertas []acesso.SessaoAberta
		if pol.Max > 0 {
			// a trava do usuário serializa as entradas: a segunda espera a primeira confirmar e conta a sessão dela
			if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR NO KEY UPDATE`, ss.userID); err != nil {
				return err
			}
			if abertas, err = sessoesAbertas(ctx, tx, ss.userID, familia, out.id); err != nil {
				return err
			}
		}
		d := acesso.DecidirEntrada(pol, ehDono(ss.perms), a != nil && a.confiado, abertas)
		excedeu := d.Recusar || len(d.Encerrar) > 0 && slices.ContainsFunc(abertas, func(x acesso.SessaoAberta) bool {
			return !x.MesmoAparelho && slices.Contains(d.Encerrar, x.Familia)
		})
		if modo == acesso.ModoSombra {
			if excedeu {
				acesso.RegistrarSombraSessao(ss.tenantID, ss.userID, acesso.MotivoSombraLimiteSessoes)
			}
			if d.Restrita {
				acesso.RegistrarSombraSessao(ss.tenantID, ss.userID, acesso.MotivoSombraAparelho)
			}
			return nil
		}
		if excedeu {
			texto := ss.nome + " chegou ao limite de sessões abertas e a mais inativa foi encerrada."
			if d.Recusar {
				texto = ss.nome + " chegou ao limite de sessões abertas e a entrada nova foi recusada."
			}
			s.alertarSessao(ctx, ss, seguranca.SessaoLimiteExcedido, "usuario:"+ss.userID.String(), "Limite de sessões: "+ss.nome, texto)
		}
		if d.Recusar {
			s.auditarRecusaSessao(ctx, ss, "entrada_recusada_limite_de_sessoes")
			return apperr.ForbiddenCode(CodigoLimiteDeSessoes, msgLimiteDeSessoes)
		}
		for _, f := range d.Encerrar {
			if _, err := revogarFamilia(ctx, tx, f); err != nil {
				return err
			}
			if err := audit.LogSys(ctx, tx, atorSessao(ss.tenantID, ss.userID, ss.lojaID, ss.nome), "sessao", ss.userID, "sessao_encerrada_limite"); err != nil {
				return err
			}
		}
		out.restrita = d.Restrita
		return nil
	})
	return out, err
}

// sessoesAbertas são as sessões vivas da pessoa (uma por família, sem a que está nascendo), da mais parada para a mais recente.
func sessoesAbertas(ctx context.Context, tx pgx.Tx, uid, nova uuid.UUID, aparelho *uuid.UUID) ([]acesso.SessaoAberta, error) {
	rows, err := tx.Query(ctx, `SELECT family_id, coalesce(aparelho_id = $3, false) FROM refresh_tokens
		WHERE user_id = $1 AND family_id <> $2 AND rotated_at IS NULL AND expires_at > statement_timestamp()
			AND (revoked_at IS NULL OR revoked_at > statement_timestamp())
		ORDER BY coalesce(ultimo_uso_em, created_at), id`, uid, nova, aparelho)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[acesso.SessaoAberta])
}

// aoRenovarSessao mantém o aparelho da família (a sessão anterior a esta tarefa ganha o da requisição) e refaz a conta do aparelho confiável.
// O limite de sessões não vale na renovação: ela não abre sessão nova.
func (s *Service) aoRenovarSessao(ctx context.Context, tx pgx.Tx, ss sessao, pai uuid.UUID) (aparelhoSessao, error) {
	var out aparelhoSessao
	err := noTenant(ctx, tx, ss.tenantID, func() error {
		var id *uuid.UUID
		var bloqueado, confiado bool
		if err := tx.QueryRow(ctx, `SELECT r.aparelho_id, a.bloqueado_em IS NOT NULL, a.confiavel_em IS NOT NULL
			FROM refresh_tokens r LEFT JOIN sessoes_aparelhos a ON a.id = r.aparelho_id WHERE r.id = $1`, pai).Scan(&id, &bloqueado, &confiado); err != nil {
			return err
		}
		if id == nil {
			a, err := registrarAparelho(ctx, tx, ss.tenantID, ss.userID)
			if err != nil {
				return err
			}
			if a != nil {
				id, bloqueado, confiado = &a.id, a.bloqueado, a.confiado
			}
		} else if _, err := tx.Exec(ctx, `UPDATE sessoes_aparelhos SET visto_em = now() WHERE id = $1`, *id); err != nil {
			return err
		}
		if bloqueado {
			return apperr.Unauthorized(apperr.MsgSessaoExpirada)
		}
		out.id = id
		modo := acesso.ModoSessoes(ss.modos)
		if modo == acesso.ModoCompat {
			return nil
		}
		pol, err := politicaDeSessao(ctx, tx, ss.userID)
		if err != nil {
			return err
		}
		restrita := acesso.SessaoRestrita(pol, ehDono(ss.perms), confiado)
		if restrita && modo == acesso.ModoSombra {
			acesso.RegistrarSombraSessao(ss.tenantID, ss.userID, acesso.MotivoSombraAparelho)
			return nil
		}
		out.restrita = restrita && modo == acesso.ModoAtivo
		return nil
	})
	return out, err
}

// auditarRecusaSessao deixa na trilha a entrada recusada (aparelho bloqueado, limite de sessões), numa transação própria: a entrada é desfeita, o
// rastro fica. Falhar aqui não muda a resposta.
func (s *Service) auditarRecusaSessao(ctx context.Context, ss sessao, acao string) {
	actx := atorUsuario(ctx, ss.tenantID, ss.userID, ss.nome)
	_ = s.db.TxRegistrando(actx, "sessoes.recusa", func(tx pgx.Tx) error {
		return audit.Log(actx, tx, "sessao", ss.userID, acao, map[string]any{"conta": ss.nome})
	})
}

// recusarAparelhoBloqueado confere, antes de gastar o código da verificação em duas etapas, se o aparelho da requisição está bloqueado.
func (s *Service) recusarAparelhoBloqueado(ctx context.Context, d *desafioInfo) error {
	id := authctx.Aparelho(ctx)
	if id == "" {
		return nil
	}
	var bloqueado bool
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return noTenant(ctx, tx, d.tenant, func() error {
			e := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sessoes_aparelhos WHERE usuario_id = $1 AND impressao = $2 AND bloqueado_em IS NOT NULL)`,
				d.uid, impressaoAparelho(id)).Scan(&bloqueado)
			return e
		})
	})
	if err != nil || !bloqueado {
		return err
	}
	s.auditarRecusaSessao(ctx, sessao{tenantID: d.tenant, userID: d.uid}, "entrada_recusada_aparelho_bloqueado")
	return apperr.ForbiddenCode(CodigoAparelhoBloqueado, msgAparelhoBloqueado)
}

// alertarSessao grava o alerta numa transação própria: a entrada recusada é desfeita, o alerta fica. Vai sem user_id de propósito, porque a
// chave estrangeira esperaria a trava que o login segura na linha da pessoa. Falhar aqui não muda a resposta da entrada.
func (s *Service) alertarSessao(ctx context.Context, ss sessao, tipo, chave, titulo, texto string) {
	actx := atorUsuario(ctx, ss.tenantID, ss.userID, ss.nome)
	_ = s.db.TxRegistrando(actx, "sessoes.alerta", func(tx pgx.Tx) error {
		_, err := seguranca.Registrar(actx, tx, seguranca.Alerta{Tipo: tipo, Chave: chave, Titulo: titulo, Texto: texto,
			IP: authctx.IP(ctx), Detalhe: map[string]any{"conta": ss.nome}})
		return err
	})
}
