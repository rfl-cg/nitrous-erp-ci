package notasservico

// Link público do DANFSe e o envio por WhatsApp, sobre o motor do LINK-01 (platform/linkpublico). Nada sai sozinho: o link nasce
// quando a pessoa pede e a mensagem abre no WhatsApp dela, que é quem toca em enviar.

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/perms"
)

// PermEnviar é quem manda a nota ao cliente (e-mail, link ou WhatsApp): quem emite ou edita notas, não quem só consulta.
const PermEnviar = "fiscal.nfse.emitir|fiscal.nfse.editar"

const msgLinkSemNota = "O link só existe para NFS-e aprovada ou cancelada."

func temDANFSe(status string) bool { return status == Aprovada || status == Cancelada }

func (s *Service) linkDANFSe(token string) string {
	return s.urlAPI + "/v1/publico/nfse/" + token + "/danfse"
}

// AlvoLink é o link público do DANFSe: vê quem vê a nota; gera e cancela quem pode enviá-la, na loja dela.
func (s *Service) AlvoLink() linkpublico.Alvo {
	return linkpublico.Alvo{Nome: "nfse", Caminho: "/fiscal/nfse/{id}", Rotulo: "DANFSe da NFS-e", Tipo: linkpublico.NFSe,
		Conferir: func(ctx context.Context, tx pgx.Tx, id, _ uuid.UUID, escrita bool) (linkpublico.Conferido, error) {
			exige := "fiscal.nfse.ver"
			if escrita {
				exige = PermEnviar
			}
			if err := perms.Require(ctx, exige); err != nil {
				return linkpublico.Conferido{}, err
			}
			n, err := s.lerNota(ctx, tx, id, false)
			if err != nil {
				return linkpublico.Conferido{}, err
			}
			if escrita && !temDANFSe(n.Status) {
				return linkpublico.Conferido{}, apperr.Conflict(msgLinkSemNota)
			}
			return linkpublico.Conferido{ID: id, Entidade: "nota_servico", EntidadeID: id, URL: s.linkDANFSe}, nil
		}}
}

// EnviarLink prepara o envio por WhatsApp: a validade do link recomeça (ou nasce um link) e fica no histórico. A mensagem é
// aberta no aparelho da pessoa; o ERP não envia nada.
func (s *Service) EnviarLink(ctx context.Context, id uuid.UUID) (linkpublico.LinkPublico, error) {
	var out linkpublico.LinkPublico
	if err := perms.Require(perms.SemPlano(ctx), PermEnviar); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		n, err := s.lerNota(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if !temDANFSe(n.Status) {
			return apperr.Conflict(msgLinkSemNota)
		}
		tok, err := s.links.Renovar(ctx, tx, linkpublico.NFSe, id, true)
		if err != nil {
			return err
		}
		e, err := s.links.Estado(ctx, tx, linkpublico.NFSe, id)
		if err != nil {
			return err
		}
		out = linkpublico.LinkPublico{Link: s.linkDANFSe(tok), ValeAte: e.ValeAte(), Situacao: "ativo"}
		return audit.Log(ctx, tx, "nota_servico", id, "link_enviado_whatsapp", map[string]any{"vale_ate": out.ValeAte})
	})
	return out, err
}

// DANFSePorToken é o PDF do DANFSe aberto pelo link, sem login: o token resolve a empresa e a nota (app_link_documento já recusa o
// link vencido ou cancelado).
func (s *Service) DANFSePorToken(ctx context.Context, token string) ([]byte, string, error) {
	var tenant, id uuid.UUID
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT tenant_id, id FROM app_link_documento('notas_servico', $1)`, strings.TrimSpace(token)).Scan(&tenant, &id)
	}); err != nil {
		return nil, "", linkpublico.Indisponivel()
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: tenant, Nome: "Visitante (link)", Tipo: "cliente", Canal: "link"})
	var status string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT status FROM notas_servico WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&status)
	}); err != nil || !temDANFSe(status) {
		return nil, "", linkpublico.Indisponivel()
	}
	doc, nome, err := s.montarDANFSe(ctx, id)
	if err != nil {
		return nil, "", err
	}
	pdf, err := doc.PDF()
	if err != nil {
		return nil, "", err
	}
	return pdf, nome + ".pdf", nil
}
