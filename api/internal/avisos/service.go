// Package avisos configura e envia os avisos opcionais por e-mail da empresa (CF-13): contas a pagar e a receber
// vencendo, estoque abaixo do mínimo e certificado A1 vencendo.
package avisos

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
)

const permAvisos = "config.avisos"

// Tipos de aviso. O estoque não tem antecedência: avisa enquanto o saldo estiver abaixo do mínimo.
const (
	TipoPagar       = "pagar"
	TipoReceber     = "receber"
	TipoEstoque     = "estoque"
	TipoCertificado = "certificado"
)

var tipos = []string{TipoPagar, TipoReceber, TipoEstoque, TipoCertificado}

type Service struct {
	db   *db.DB
	mail mail.Sender
	st   storage.Storage
}

func New(d *db.DB, m mail.Sender) *Service { return &Service{db: d, mail: m} }

// ComArquivos permite incluir a logomarca nos avisos de uma única loja.
func (s *Service) ComArquivos(st storage.Storage) *Service { s.st = st; return s }

// AvisoEmail é a configuração de um tipo de aviso.
type AvisoEmail struct {
	Tipo          string      `json:"tipo" enum:"pagar,receber,estoque,certificado" jsonschema:"Qual aviso. Valores: pagar, receber, estoque, certificado"`
	Ativo         bool        `json:"ativo" jsonschema:"true ativa o aviso por e-mail; false desativa"`
	Antecedencia  int         `json:"antecedencia" minimum:"0" maximum:"365" doc:"Dias antes do vencimento. Não se aplica ao estoque."`
	Destinatarios []uuid.UUID `json:"destinatarios" maxItems:"200" doc:"Usuários da empresa que recebem o aviso"`
}

// EntradaAvisos é o corpo de PUT /config/avisos-email.
type EntradaAvisos struct {
	edicao.Precondicao
	Avisos []AvisoEmail `json:"avisos" maxItems:"200" jsonschema:"lista dos avisos por e-mail, cada um ativado ou desativado"`
}

// UsuarioAviso é um usuário ativo da empresa que pode ser escolhido como destinatário.
type UsuarioAviso struct {
	ID    uuid.UUID `json:"id"`
	Nome  string    `json:"nome"`
	Email string    `json:"email"`
	Tipos []string  `json:"tipos"`
}

// ConfigAvisos é a configuração completa, com os usuários que podem receber.
type ConfigAvisos struct {
	AtualizadoEm time.Time      `json:"atualizado_em"`
	Avisos       []AvisoEmail   `json:"avisos"`
	Usuarios     []UsuarioAviso `json:"usuarios"`
}

// Ler devolve os quatro avisos (os que nunca foram configurados vêm desligados) e os usuários ativos.
func (s *Service) Ler(ctx context.Context) (ConfigAvisos, error) {
	var out ConfigAvisos
	if err := perms.Require(ctx, permAvisos); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var versao time.Time
		if err := edicao.AvisosEmail.Ler(ctx, tx, &versao); err != nil {
			return err
		}
		var err error
		out, err = ler(ctx, tx)
		out.AtualizadoEm = versao
		return err
	})
	return out, err
}

// Salvar grava os avisos informados (os tipos ausentes ficam como estão). Aviso ligado precisa de destinatário.
func (s *Service) Salvar(ctx context.Context, in EntradaAvisos) (ConfigAvisos, error) {
	var out ConfigAvisos
	if err := perms.Require(ctx, permAvisos); err != nil {
		return out, err
	}
	f := apperr.Fields{}
	ok := texto.CabeLista(f, "avisos", len(in.Avisos), texto.MaxLinhasFilho, "A lista de avisos")
	for _, a := range in.Avisos {
		ok = texto.CabeLista(f, "avisos.destinatarios", len(a.Destinatarios), texto.MaxDestinatarios, "A lista de destinatários") && ok
	}
	if !ok {
		return out, f.Err()
	}
	visto := map[string]bool{}
	for _, a := range in.Avisos {
		if !slices.Contains(tipos, a.Tipo) || visto[a.Tipo] {
			return out, apperr.InvalidMsg("Tipo de aviso desconhecido ou repetido.")
		}
		visto[a.Tipo] = true
		if a.Antecedencia < 0 || a.Antecedencia > 365 {
			return out, apperr.InvalidMsg("A antecedência vai de 0 a 365 dias.")
		}
		if a.Ativo && len(a.Destinatarios) == 0 {
			return out, apperr.InvalidMsg("Escolha ao menos um destinatário para o aviso ativado.")
		}
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := edicao.AvisosEmail.Conferir(ctx, tx, in.Versao); err != nil {
			return err
		}
		for _, a := range in.Avisos {
			if err := confere(ctx, tx, a.Tipo, a.Destinatarios); err != nil {
				return err
			}
			if a.Tipo == TipoEstoque {
				a.Antecedencia = 0
			}
			if err := salvar(ctx, tx, a); err != nil {
				return err
			}
		}
		var err error
		out, err = ler(ctx, tx)
		if err != nil {
			return err
		}
		if err := edicao.AvisosEmail.Avancar(ctx, tx, &out.AtualizadoEm); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "avisos_email", authctx.Atual(ctx).TenantID, "config", map[string]any{"avisos": len(in.Avisos)})
	})
	return out, err
}

// principalPodeReceber diz se o acesso (com as negações das camadas) deixa receber o tipo, pelo mesmo verificador dos services.
func principalPodeReceber(p authctx.Principal, tipo string) bool {
	switch tipo {
	case TipoPagar:
		return p.Can("financeiro.pagar.ver")
	case TipoReceber:
		return p.Can("financeiro.receber.ver")
	case TipoEstoque:
		return p.Can("itens.produtos.ver") || p.Can("estoque.movimentacoes.ver")
	case TipoCertificado:
		return p.Can("fiscal.certificado.ver")
	}
	return false
}
