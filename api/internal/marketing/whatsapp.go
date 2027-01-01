package marketing

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

type PedidoConsentimentoWhatsApp struct {
	URL string `json:"url"`
}

func (s *Service) PedirConsentimentoWhatsApp(ctx context.Context, id uuid.UUID) (out PedidoConsentimentoWhatsApp, err error) {
	if err = perms.Require(ctx, editarCliente); err != nil {
		return
	}
	app, motivo := rede.ValidarURL(s.appURL, rede.Regras{ExigeHost: true, SemUsuario: true})
	if motivo != rede.URLOk || s.segredo == "" {
		return out, apperr.Conflict("O endereço público do Nitrous ainda não foi configurado.")
	}
	app.RawQuery, app.Fragment = "", ""
	principal := authctx.Atual(ctx)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := confereCliente(ctx, tx, id, false)
		if err != nil {
			return err
		}
		if c.ativo {
			return apperr.Conflict("O cliente já autorizou o recebimento de promoções.")
		}
		numero := br.CelularOuTelefoneFunc(br.NumeroWhatsApp, c.celular, c.telefone)
		if numero == "" || !texto.EmailValido(c.email) {
			return apperr.Invalid(map[string]string{"cliente": "Salve um e-mail válido e um telefone com DDD na ficha do cliente."})
		}
		var empresa string
		if err := tx.QueryRow(ctx, `SELECT nome FROM tenants WHERE id=app_tenant()`).Scan(&empresa); err != nil {
			return err
		}
		token := s.assinarLink(linkEmail{Empresa: principal.TenantID, Cliente: id, EmailHash: s.hashEmail(principal.TenantID, c.email),
			Revisao: c.revisao, Expira: time.Now().Add(7 * 24 * time.Hour).Unix()})
		link := app.JoinPath("consentimento", token)
		mensagem := fmt.Sprintf("Olá. Você gostaria de receber as promoções de %s por e-mail? Se desejar, confirme a autorização neste link: %s", empresa, link)
		wa := url.URL{Scheme: "https", Host: "wa.me", Path: "/" + numero, RawQuery: url.Values{"text": {mensagem}}.Encode()}
		out.URL = wa.String()
		return nil
	})
	return
}
