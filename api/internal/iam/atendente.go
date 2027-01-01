package iam

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// WA-02: o time conversa com o Assistente pelo WhatsApp. Este arquivo cuida só da PESSOA: o aceite dela (usuario_celular.atendente_em), a
// busca de quem é dono de um número verificado (o webhook chega sem sessão e sem empresa) e a montagem do acesso dela, com as mesmas
// regras do login (usuário ativo, e-mail confirmado, funcionário ativo, horário de acesso, loja ativa). O atendente em si fica no pacote atendente.

// ConfigurarAtendente liga o atendente neste ambiente (há segredo do webhook e provedor de WhatsApp).
func (s *Service) ConfigurarAtendente(ativo bool) { s.atendenteAtivo = ativo }

func (s *Service) atendenteLigado() bool { return s.atendenteAtivo && s.WhatsAppDisponivel() }

// empresaLiberouAtendente lê a chave da empresa (ia_config.whatsapp_ligado, desligada por padrão) para quem está logado.
func (s *Service) empresaLiberouAtendente(ctx context.Context) bool {
	var ligado bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT whatsapp_ligado AND ia_ligada FROM ia_config`).Scan(&ligado)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	return err == nil && ligado
}

// DefinirAtendente liga ou desliga o aceite de conversar com o Assistente pelo WhatsApp. Ligar exige celular confirmado e a chave da empresa.
func (s *Service) DefinirAtendente(ctx context.Context, ligado bool) error {
	p, err := s.souUsuario(ctx)
	if err != nil {
		return err
	}
	if ligado {
		if !s.atendenteLigado() {
			return apperr.Conflict("O Assistente por WhatsApp não está disponível neste ambiente.")
		}
		if !s.empresaLiberouAtendente(ctx) {
			return apperr.Conflict("A sua empresa não liberou o Assistente pelo WhatsApp. Solicite a liberação ao administrador (Assistente › Configurações).")
		}
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 FOR NO KEY UPDATE`, p.UserID); err != nil {
			return err
		}
		l, err := carregarCelular(ctx, tx, p.UserID)
		if err != nil {
			return err
		}
		if ligado && (l.numero == "" || l.verificadoEm == nil) {
			return apperr.Conflict("Cadastre e confirme o seu celular antes de ativar o Assistente por WhatsApp.")
		}
		var em any
		acao := "atendente_desligado"
		if ligado {
			em, acao = s.Now(), "atendente_ligado"
		}
		if _, err := tx.Exec(ctx, `UPDATE usuario_celular SET atendente_em = $2 WHERE user_id = $1`, p.UserID, em); err != nil {
			return err
		}
		return auditarDe(ctx, tx, p.UserID, acao)
	})
}

// CandidatoAtendente é uma pessoa (de uma empresa) dona do número que escreveu.
type CandidatoAtendente struct {
	TenantID uuid.UUID
	UserID   uuid.UUID
}

// CandidatosDoCelular acha, entre todas as empresas, quem tem este número (E.164) CONFIRMADO, ativo, com e-mail confirmado, que aceitou o
// atendente e cujo número passou da carência de troca (contra troca de chip). Duas pessoas da MESMA empresa com o mesmo número não se
// distinguem: essa empresa fica de fora (a pessoa precisa deixar só um cadastro com o número). Roda como nitrous_sys (ainda não há empresa).
func (s *Service) CandidatosDoCelular(ctx context.Context, e164 string) ([]CandidatoAtendente, error) {
	desde := s.Now().Add(-s.carenciaTroca())
	var out []CandidatoAtendente
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT c.tenant_id, c.user_id FROM usuario_celular c JOIN users u ON u.id = c.user_id
			WHERE c.numero = $1 AND c.verificado_em IS NOT NULL AND c.atendente_em IS NOT NULL AND c.alterado_em <= $2
			AND u.ativo AND u.email_confirmado ORDER BY c.tenant_id, c.user_id LIMIT 20`, e164, desde)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c CandidatoAtendente
			if err := rows.Scan(&c.TenantID, &c.UserID); err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	n := map[uuid.UUID]int{}
	for _, c := range out {
		n[c.TenantID]++
	}
	filtrados := out[:0]
	for _, c := range out {
		if n[c.TenantID] == 1 {
			filtrados = append(filtrados, c)
		}
	}
	return filtrados, nil
}

func (s *Service) carenciaTroca() time.Duration {
	if s.codigos == nil {
		return 0
	}
	return s.codigos.carencia
}

// AcessoDoAtendente monta o acesso da pessoa, como se ela tivesse entrado: as permissões do grupo dela e a primeira loja ativa dela.
// Nada de permissão a mais: se o acesso foi desativado, está fora do horário ou a loja inativou, devolve erro e o atendente cala.
// Falha do banco devolve apperr.Indisponivel (503), nunca Forbidden: quem chama não pode tratar a queda como «sem acesso».
func (s *Service) AcessoDoAtendente(ctx context.Context, tenant, uid uuid.UUID) (authctx.Principal, error) {
	var lid uuid.UUID
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		lojas, err := perms.LojasAtivasDoUsuario(ctx, tx, uid)
		if err != nil {
			return err
		}
		if len(lojas) == 0 {
			return apperr.Forbidden("Você não tem acesso a nenhuma loja ativa.")
		}
		lid = lojas[0]
		return nil
	})
	if err != nil {
		return authctx.Principal{}, s.indisponivelSeInfra(ctx, "iam.acesso_do_atendente", err) // banco fora não é «sem acesso» (ROB-04)
	}
	u, err := s.acessoAtual(ctx, s.db.Sys, uid, lid, "ia")
	if err != nil {
		return authctx.Principal{}, s.indisponivelSeInfra(ctx, "iam.acesso_do_atendente", err)
	}
	if u.tenantID != tenant {
		return authctx.Principal{}, apperr.Forbidden("Empresa inválida.")
	}
	return acesso.Anexar(authctx.Principal{TenantID: tenant, UserID: uid, LojasDe: uid, LojaID: lid, Nome: u.nome, Tipo: "usuario", Canal: "ia", Perms: u.perms, PermsNega: u.permsNega, PermsNovas: u.permsNovas, PoliticaVersao: u.politicaVersao, AcessoVersao: u.acessoVersao, AcessoModos: u.acessoModos, Campos: u.campos, PerfilIA: u.perfilIA}), nil
}

// DonoDoProdutoPorCelular diz se o número (E.164) é de quem administra o produto (MEL-03: «ideia: …» pelo WhatsApp): usuário ativo, e-mail
// confirmado e na lista NITROUS_ADMIN_PRODUTO_EMAILS, com o celular confirmado e já fora da carência de troca. Não exige o aceite do
// Assistente nem a chave da empresa: é um recurso do dono, não do atendente. Roda como nitrous_sys.
func (s *Service) DonoDoProdutoPorCelular(ctx context.Context, e164 string) (bool, error) {
	if len(s.adminProduto) == 0 {
		return false, nil
	}
	desde := s.Now().Add(-s.carenciaTroca())
	var emails []string
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT lower(u.email) FROM usuario_celular c JOIN users u ON u.id = c.user_id
			WHERE c.numero = $1 AND c.verificado_em IS NOT NULL AND c.alterado_em <= $2 AND u.ativo AND u.email_confirmado LIMIT 20`, e164, desde)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e string
			if err := rows.Scan(&e); err != nil {
				return err
			}
			emails = append(emails, e)
		}
		return rows.Err()
	})
	if err != nil {
		return false, err
	}
	for _, e := range emails {
		if slices.Contains(s.adminProduto, strings.TrimSpace(e)) {
			return true, nil
		}
	}
	return false, nil
}

// CelularesDosDonos são os celulares confirmados (e fora da carência de troca) de quem administra o produto, para os alertas do
// console (CD-43). Roda como nitrous_sys.
func (s *Service) CelularesDosDonos(ctx context.Context) ([]string, error) {
	if len(s.adminProduto) == 0 {
		return nil, nil
	}
	desde := s.Now().Add(-s.carenciaTroca())
	var out []string
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT lower(u.email), c.numero FROM usuario_celular c JOIN users u ON u.id = c.user_id
			WHERE c.verificado_em IS NOT NULL AND c.alterado_em <= $1 AND u.ativo AND u.email_confirmado ORDER BY c.numero`, desde)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var email, numero string
			if err := rows.Scan(&email, &numero); err != nil {
				return err
			}
			if slices.Contains(s.adminProduto, strings.TrimSpace(email)) && !slices.Contains(out, numero) {
				out = append(out, numero)
			}
		}
		return rows.Err()
	})
	return out, err
}

type semIPKey struct{}

// chaveLivreDoContexto: a chave com as sessões em «ativo» ignora a lista de IPs e o horário da pessoa (§23.1); em compat e sombra a regra de
// hoje continua valendo (regra 11).
func chaveLivreDoContexto(ctx context.Context, u usuarioSessao) bool {
	return authctx.EhChave(ctx) && acesso.ModoSessoes(u.acessoModos) == acesso.ModoAtivo
}

func semListaDeIP(ctx context.Context) bool { v, _ := ctx.Value(semIPKey{}).(bool); return v }

// AcessoDoCalendario monta o acesso da pessoa para o feed iCal da Agenda (AGE-01): igual ao AcessoDoAtendente, mas sem a lista de IPs
// do funcionário (o calendário busca de IPs compartilhados do provedor; a credencial é o link secreto de 256 bits). Seguem valendo
// acesso ativo, horário, empresa não suspensa e as permissões do grupo.
func (s *Service) AcessoDoCalendario(ctx context.Context, tenant, uid uuid.UUID) (authctx.Principal, error) {
	return s.AcessoDoAtendente(context.WithValue(ctx, semIPKey{}, true), tenant, uid)
}
