package marketing

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

func (s *Service) RegistrarEventoBrevo(ctx context.Context, e mail.BrevoWebhookEvento) (bool, error) {
	tipo := e.Evento
	switch tipo {
	case "unique_opened":
		tipo = "opened"
	case "delivered", "opened", "click", "unsubscribed", "hard_bounce", "soft_bounce", "invalid_email", "spam", "blocked":
	default:
		return false, nil
	}
	id := uuid.Nil
	for _, parte := range strings.Split(e.Custom, "|") {
		if token, ok := strings.CutPrefix(parte, marcaAviso); ok {
			return s.eventoDoAviso(ctx, tipo, token, texto.NormalizarEmail(e.Email))
		}
		if valor, ok := strings.CutPrefix(parte, "nitrous_envio:"); ok {
			id, _ = uuid.Parse(valor)
		}
	}
	if id == uuid.Nil && e.MessageID == "" {
		return false, nil
	}
	email := texto.NormalizarEmail(e.Email)
	var empresa, envio uuid.UUID
	err := s.db.Sys.QueryRow(ctx, `SELECT tenant_id,id FROM mk_envios
		WHERE email=$3 AND (id=$1 OR ($2<>'' AND provedor_msg_id=$2)) ORDER BY (id=$1) DESC LIMIT 1`, id, e.MessageID, email).Scan(&empresa, &envio)
	if errors.Is(err, pgx.ErrNoRows) {
		return id != uuid.Nil, nil
	}
	if err != nil {
		return false, err
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: empresa, Tipo: "sistema", Canal: "webhook", Nome: "Brevo"})
	ocorrido := time.Unix(e.Timestamp, 0)
	faltouData := e.Timestamp <= 0 && e.Epoch <= 0
	if e.Epoch > 0 {
		ocorrido = time.UnixMilli(e.Epoch)
	} else if faltouData {
		ocorrido = time.Now()
	}
	link := ""
	if tipo == "click" && len(e.Link) <= 2048 {
		if u, motivo := rede.ValidarURL(e.Link, rede.Regras{SemUsuario: true}); motivo == rede.URLOk {
			// Elimina tokens personalizados dos links registrados no relatório.
			if !strings.Contains(u.Path, "/d/") && !strings.Contains(u.Path, "/publico/descadastro/") && !strings.Contains(u.Path, "/publico/marketing/mensagem/") {
				link = u.String()
			}
		}
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var campanha uuid.UUID
		var cliente *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT campanha_id,cliente_id FROM mk_envios WHERE id=$1 AND email=$2`, envio, email).Scan(&campanha, &cliente)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if tipo == "spam" || tipo == "unsubscribed" {
			if err := travarEndereco(ctx, tx, email); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `SELECT id FROM pessoas WHERE papel='cliente' AND lower(btrim(email))=$1
				AND promo_email_consentimento ORDER BY id FOR UPDATE`, email); err != nil {
				return err
			}
		}
		var chave uuid.UUID
		err = tx.QueryRow(ctx, `SELECT id FROM mk_envios WHERE id=$1 AND email=$2 FOR UPDATE`, envio, email).Scan(&chave)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		// A trava do envio serializa a deduplicação dos eventos sem data do provedor.
		tag, err := tx.Exec(ctx, `INSERT INTO mk_eventos (envio_id,tipo,url,ocorrido_em,payload)
			SELECT $1,$2,$3,$4,CASE WHEN $5 THEN '{"sem_data":true}'::jsonb ELSE '{}'::jsonb END
			WHERE NOT $5 OR NOT EXISTS (SELECT FROM mk_eventos WHERE envio_id=$1 AND tipo=$2 AND url=$3
				AND (payload @> '{"sem_data":true}' OR ocorrido_em='epoch'::timestamptz))
			ON CONFLICT DO NOTHING`, envio, tipo, link, ocorrido, faltouData)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE mk_envios SET
				situacao=CASE WHEN $2 IN ('hard_bounce','soft_bounce','invalid_email') THEN 'devolvido'
				WHEN $2='blocked' THEN 'recusado' WHEN $2='delivered' AND situacao NOT IN ('devolvido','recusado') THEN 'entregue' ELSE situacao END,
				aberto_em=CASE WHEN $2='opened' THEN least(aberto_em,$3) ELSE aberto_em END,
				clicado_em=CASE WHEN $2='click' AND $4<>'' THEN least(clicado_em,$3) ELSE clicado_em END,
				descadastrado_em=CASE WHEN $2='unsubscribed' THEN least(descadastrado_em,$3) ELSE descadastrado_em END,
				spam_em=CASE WHEN $2='spam' THEN least(spam_em,$3) ELSE spam_em END
			WHERE id=$1`, envio, tipo, ocorrido, link)
		if err != nil {
			return err
		}
		return bloquearPorEvento(ctx, tx, tipo, email, cliente, &campanha)
	})
	return true, err
}

// bloquearPorEvento põe o endereço nos bloqueios (devolvido, spam ou descadastro) e, em spam e descadastro, retira o consentimento.
func bloquearPorEvento(ctx context.Context, tx pgx.Tx, tipo, email string, cliente, campanha *uuid.UUID) error {
	motivo := ""
	switch tipo {
	case "hard_bounce", "invalid_email":
		motivo = "devolvido"
	case "spam":
		motivo = "spam"
	case "unsubscribed":
		motivo = "descadastro"
	}
	if motivo == "" {
		return nil
	}
	tag, err := tx.Exec(ctx, `INSERT INTO mk_bloqueios(email_normalizado,motivo,cliente_id,campanha_id) VALUES ($1,$2,$3,$4)
		ON CONFLICT (tenant_id,email_normalizado) DO UPDATE SET motivo=excluded.motivo,cliente_id=excluded.cliente_id,campanha_id=excluded.campanha_id
		WHERE mk_bloqueios.motivo IN ('manual','devolvido') OR (excluded.motivo='spam' AND mk_bloqueios.motivo='descadastro')`, email, motivo, cliente, campanha)
	if err != nil {
		return err
	}
	if tag.RowsAffected() > 0 {
		if err := audit.Log(ctx, tx, "mk_bloqueio", uuid.Must(uuid.NewV7()), "bloqueado_por_retorno", map[string]any{"motivo": motivo}); err != nil {
			return err
		}
	}
	if motivo == "spam" || motivo == "descadastro" {
		return revogarEndereco(ctx, tx, email, AlterarConsentimentoEmail{
			Origem: "link", Detalhe: "Preferência recebida pelo webhook de e-mail.",
		}, "", "")
	}
	return nil
}

// marcaAviso identifica no X-Mailin-custom o aviso avulso (EnviarAviso), com o link de descadastro assinado: ele diz a empresa e o
// cliente sem precisar de uma linha em mk_envios.
const marcaAviso = "nitrous_aviso:"

func (s *Service) eventoDoAviso(ctx context.Context, tipo, token, email string) (bool, error) {
	l, err := s.abrirLink(token, true, true)
	if err != nil || !s.emailConfere(l.EmailHash, l.Empresa, email, true) {
		return false, nil // não é nosso: segue para a plataforma
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: l.Empresa, Tipo: "sistema", Canal: "webhook", Nome: "Brevo"})
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if tipo == "spam" || tipo == "unsubscribed" {
			if err := travarEndereco(ctx, tx, email); err != nil {
				return err
			}
		}
		return bloquearPorEvento(ctx, tx, tipo, email, &l.Cliente, nil)
	})
	return true, err
}
