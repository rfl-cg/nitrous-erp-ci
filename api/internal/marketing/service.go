package marketing

import (
	"context"
	psegredo "nitrous/api/internal/platform/segredo"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
)

const (
	verCliente      = "cadastros.clientes.ver|cadastros.clientes.editar"
	editarCliente   = "cadastros.clientes.editar"
	verBloqueios    = "marketing.bloqueios.ver|marketing.bloqueios.editar"
	editarBloqueios = "marketing.bloqueios.editar"
)

type SupressaoPlataforma interface {
	SupressoesMarketing(context.Context, []string) (map[string]bool, error)
}

type Service struct {
	db              *db.DB
	supressao       SupressaoPlataforma
	segredo, appURL string
	assin           *psegredo.Assinador // chave dos links de e-mail (SEG-18): subchave do segredo, com a antiga na janela
	sender          mail.SenderPromocao
	urlPublica      string
	arquivos        storage.Storage
}

func New(d *db.DB, sup SupressaoPlataforma, segredo, appURL string) *Service {
	return &Service{db: d, supressao: sup, segredo: segredo, appURL: appURL,
		assin: psegredo.NovoAssinador([]byte(segredo), "nitrous-marketing", []byte(segredo))}
}

// AssinaturaLegada liga ou desliga a janela em que o link assinado com a chave antiga (antes da SEG-18) ainda vale
// (NITROUS_ASSINATURA_LEGADA). Nasce ligada.
func (s *Service) AssinaturaLegada(sim bool) {
	s.assin.AceitarLegado(sim)
}

type EventoConsentimentoEmail struct {
	Acao      string     `json:"acao"`
	Origem    string     `json:"origem"`
	Detalhe   string     `json:"detalhe"`
	UsuarioID *uuid.UUID `json:"usuario_id,omitempty"`
	CriadoEm  time.Time  `json:"criado_em"`
}

type ConsentimentoEmail struct {
	Bloqueado bool                       `json:"bloqueado"`
	Ativo     bool                       `json:"ativo"`
	Origem    string                     `json:"origem"`
	Em        *time.Time                 `json:"em,omitempty"`
	Historico []EventoConsentimentoEmail `json:"historico"`
}

type AlterarConsentimentoEmail struct {
	Ativo   bool   `json:"ativo" jsonschema:"true: aceita receber promoções por e-mail; false: não recebe"`
	Origem  string `json:"origem" jsonschema:"de onde veio a autorização, ex.: balcão, site"`
	Detalhe string `json:"detalhe,omitempty" maxLength:"500" jsonschema:"detalhe do consentimento, opcional"`
}

func (s *Service) Consentimento(ctx context.Context, id uuid.UUID) (out ConsentimentoEmail, err error) {
	if err = perms.Require(ctx, verCliente); err != nil {
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := acesso.ExigirRegistro(ctx, tx, acesso.DomClientes, acesso.OpVer, id, "Cliente"); err != nil { // PERM-05
			return err
		}
		out, err = lerConsentimento(ctx, tx, id)
		if err != nil {
			return err
		}
		return s.completarBloqueio(ctx, tx, id, &out)
	})
	return
}

func (s *Service) completarBloqueio(ctx context.Context, tx pgx.Tx, id uuid.UUID, out *ConsentimentoEmail) error {
	if !out.Ativo || out.Bloqueado || s.supressao == nil {
		return nil
	}
	c, err := confereCliente(ctx, tx, id, false)
	if err != nil {
		return err
	}
	bloqueados, err := s.supressao.SupressoesMarketing(ctx, []string{c.email})
	out.Bloqueado = bloqueados[c.email]
	return err
}

// detalheConsentimentoInvalido diz se o detalhe passa de 500 caracteres (runas, não bytes: ROB-118) ou, na autorização por importação,
// falta a prova.
func detalheConsentimentoInvalido(in AlterarConsentimentoEmail) bool {
	return utf8.RuneCountInString(in.Detalhe) > 500 || (in.Ativo && in.Origem == "importacao" && in.Detalhe == "")
}

func (s *Service) AlterarConsentimento(ctx context.Context, id uuid.UUID, in AlterarConsentimentoEmail) (out ConsentimentoEmail, err error) {
	if err = perms.Require(ctx, editarCliente); err != nil {
		return
	}
	in.Detalhe = strings.TrimSpace(in.Detalhe)
	switch in.Origem {
	case "balcao", "escrito", "campo", "site", "mensagem", "importacao":
	default:
		return out, apperr.Invalid(map[string]string{"origem": "Informe a origem da autorização ou revogação."})
	}
	if detalheConsentimentoInvalido(in) {
		return out, apperr.Invalid(map[string]string{"detalhe": "Informe a prova da importação em até 500 caracteres."})
	}
	p := authctx.Atual(ctx)
	if in.Ativo && p.Canal == "mcp" {
		return out, apperr.Forbidden("O MCP só pode registrar revogações de consentimento.")
	}
	var usuario *uuid.UUID
	if p.UserID != uuid.Nil {
		usuario = &p.UserID
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := travarClienteEmail(ctx, tx, id)
		if err != nil {
			return err
		}
		if in.Ativo && !texto.EmailValido(c.email) {
			return apperr.Invalid(map[string]string{"email": "Salve um e-mail válido na ficha do cliente."})
		}
		if err := gravarConsentimento(ctx, tx, id, c, in, usuario, "", "", false); err != nil {
			return err
		}
		if in.Ativo && !c.ativo && in.Detalhe != "" {
			if _, err := tx.Exec(ctx, `DELETE FROM mk_bloqueios WHERE email_normalizado=$1 AND motivo IN ('descadastro','spam','pedido')`, c.email); err != nil {
				return err
			}
		}
		out, err = lerConsentimento(ctx, tx, id)
		if err != nil {
			return err
		}
		return s.completarBloqueio(ctx, tx, id, &out)
	})
	return
}
