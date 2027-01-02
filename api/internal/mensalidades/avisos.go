package mensalidades

// Avisos ao cliente (R25): evento (sino e integrações) na empresa e e-mail aos responsáveis. Saem depois da mudança gravada; quem marca o
// passo da régua marca antes, na transação da mudança (no máximo uma vez).

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail"
)

// aviso é o que sai depois do commit.
type aviso struct {
	empresa uuid.UUID
	evento  string // eventos.Mensalidade*
	passo   string
	motivo  string  // RestricaoAtraso ou RestricaoCancelamento
	fatura  *fatura // nil nos avisos de acesso
}

// daEmpresa é o principal de sistema da empresa, para a transação dela.
func daEmpresa(ctx context.Context, empresa uuid.UUID) context.Context {
	return authctx.With(ctx, authctx.Principal{TenantID: empresa, Nome: "Cobrança", Tipo: "sistema", Canal: "agendador"})
}

// textos devolve o assunto e o corpo do e-mail de um aviso.
func textos(a aviso) (string, string) {
	valor, venc := "", ""
	if a.fatura != nil {
		valor, venc = br.Reais(a.fatura.Valor), br.DataBRDe(a.fatura.Vencimento)
	}
	switch a.evento {
	case eventos.MensalidadeAVencer:
		if a.passo == passoRenovacao {
			return "Renovação anual da assinatura do Nitrous ERP", "A renovação anual da assinatura, de " + valor + ", vence em " + venc + "."
		}
		return "Mensalidade do Nitrous ERP a vencer", "A mensalidade de " + valor + " vence em " + venc + "."
	case eventos.MensalidadeVencida:
		if a.passo == passoVencimento {
			return "Mensalidade do Nitrous ERP com vencimento hoje", "A mensalidade de " + valor + " vence em " + venc + "."
		}
		return "Mensalidade do Nitrous ERP em atraso", "A mensalidade de " + valor + ", com vencimento em " + venc + ", está em atraso. Sem o pagamento, o acesso passa a somente consulta."
	case eventos.MensalidadePaga:
		return "Pagamento da mensalidade do Nitrous ERP confirmado", "O pagamento de " + valor + " foi confirmado."
	case eventos.MensalidadeAcessoRestrito:
		if a.motivo == RestricaoCancelamento {
			return "Acesso somente para consulta no Nitrous ERP", "A assinatura cancelada chegou ao fim do período pago. O acesso da empresa passou a somente consulta e os dados estão armazenados."
		}
		return "Acesso somente para consulta no Nitrous ERP", "O acesso da empresa passou a somente consulta. Os dados estão armazenados. Regularize em Meu plano."
	case eventos.MensalidadeReativada:
		return "Acesso restabelecido no Nitrous ERP", "O acesso completo da empresa foi restabelecido."
	}
	return "", ""
}

// avisar publica os eventos e envia os e-mails. Falha aqui não desfaz nada: só é registrada.
func (s *Service) avisar(ctx context.Context, avisos []aviso) {
	for _, a := range avisos {
		c := daEmpresa(ctx, a.empresa)
		var para []string
		err := s.db.Tx(c, func(tx pgx.Tx) error {
			carga := map[string]any{"id": a.empresa, "passo": a.passo, "motivo": a.motivo}
			if f := a.fatura; f != nil {
				carga["fatura_id"], carga["valor"], carga["vencimento"] = f.ID, f.Valor.StringFixed(2), data(f.Vencimento)
			}
			if err := eventos.PublicarNaLoja(c, tx, a.evento, a.empresa, nil, carga); err != nil {
				return err
			}
			var err error
			para, err = responsaveis(c, tx, a.empresa)
			return err
		})
		if err != nil {
			slog.ErrorContext(c, "cobrança: aviso não publicado", "err", err)
			continue
		}
		s.enviarEmail(c, a, para)
	}
}

func (s *Service) enviarEmail(ctx context.Context, a aviso, para []string) {
	assunto, corpo := textos(a)
	if s.mail == nil || !s.mail.Ativo() || assunto == "" {
		return
	}
	if a.fatura != nil && a.fatura.Link != "" && a.evento != eventos.MensalidadePaga {
		corpo += "\n\nPagar fatura: " + a.fatura.Link
	}
	if s.cfg.AppURL != "" {
		corpo += "\n\nMeu plano: " + s.cfg.AppURL + "/plano"
	}
	for _, p := range para {
		if err := s.mail.Enviar(ctx, mail.Msg{Para: p, Assunto: assunto, Corpo: corpo}); err != nil {
			slog.ErrorContext(ctx, "cobrança: e-mail não enviado", "err", err)
		}
	}
}

// responsaveis são os usuários ativos que gerenciam a empresa (config.empresa).
func responsaveis(ctx context.Context, tx pgx.Tx, empresa uuid.UUID) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT id, email FROM users WHERE ativo`)
	if err != nil {
		return nil, err
	}
	emails := map[uuid.UUID]string{}
	var ids []uuid.UUID
	var id uuid.UUID
	var email string
	if _, err := pgx.ForEachRow(rows, []any{&id, &email}, func() error {
		ids, emails[id] = append(ids, id), email
		return nil
	}); err != nil {
		return nil, err
	}
	pessoas, err := acesso.PrincipaisDasPessoas(ctx, tx, empresa, ids)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, p := range pessoas {
		if p.Can("config.empresa") {
			out = append(out, emails[p.UserID])
		}
	}
	return out, nil
}
