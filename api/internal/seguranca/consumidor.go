package seguranca

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/retencao"
)

// Nome do consumidor do e-mail de segurança no despachante de eventos. O sino é outro consumidor (pacote notificacoes).
const Nome = "seguranca_email"

type Consumidor struct{ s *Service }

func (s *Service) Consumidor() *Consumidor { return &Consumidor{s} }

func (*Consumidor) Nome() string { return Nome }

// Tratar manda o e-mail do alerta a cada destinatário escolhido, pelo servidor da empresa ou, sem ele, pelo da plataforma.
// Entrega «pelo menos uma vez»: só repete se nenhum e-mail saiu.
func (c *Consumidor) Tratar(ctx context.Context, e eventos.EventoSistema) error {
	if e.Tipo != eventos.SegurancaAlerta {
		return nil
	}
	var carga struct {
		Tipo          string      `json:"tipo"`
		Titulo        string      `json:"titulo"`
		Texto         string      `json:"texto"`
		IP            string      `json:"ip"`
		Destinatarios []uuid.UUID `json:"destinatarios"`
		Email         bool        `json:"email"`
	}
	if err := json.Unmarshal(e.Carga, &carga); err != nil || !carga.Email || len(carga.Destinatarios) == 0 {
		return nil
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: e.TenantID, Nome: "Segurança", Tipo: "sistema", Canal: "agendador"})
	envio, err := mail.Preparar(ctx, c.s.mail) // fora de transação
	if err != nil {
		return err
	}
	if envio == nil || !envio.Ativo() {
		return nil
	}
	if _, ok := c.s.emailsHora.Permitir(e.TenantID.String()); !ok {
		slog.WarnContext(ctx, "segurança: teto de e-mails de alerta por hora atingido; este vai só ao sino", "tenant", e.TenantID)
		return nil
	}
	var nomes, emails []string
	if err := c.s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT nome, email FROM users WHERE id = ANY($1) AND ativo ORDER BY id`, carga.Destinatarios)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n, m string
			if err := rows.Scan(&n, &m); err != nil {
				return err
			}
			nomes, emails = append(nomes, n), append(emails, m)
		}
		return rows.Err()
	}); err != nil {
		return err
	}
	var enviados int
	var falha error
	for i, para := range emails {
		corpo := corpoEmail(nomes[i], carga.Titulo, carga.Texto, carga.IP, e.OcorridoEm, c.s.appURL)
		err := envio.Enviar(ctx, mail.Msg{Para: para, Assunto: "Alerta de segurança do Nitrous ERP: " + carga.Titulo, Corpo: corpo})
		switch {
		case err == nil:
			enviados++
		case errors.Is(err, mail.ErrEnderecoSuprimido):
		default:
			falha = err
			slog.ErrorContext(ctx, "segurança: falha ao enviar o alerta por e-mail", "err", err)
		}
	}
	if enviados == 0 && falha != nil {
		return falha
	}
	return nil
}

func corpoEmail(nome, titulo, texto, ip string, quando time.Time, appURL string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Olá, %s.\n\n%s\n\n%s\n", nome, titulo, texto)
	if ip != "" {
		fmt.Fprintf(&b, "\nRede: %s (apenas o início do endereço é exibido).", ip)
	}
	fmt.Fprintf(&b, "\nQuando: %s (horário de Brasília).\n", br.DataHoraBREm(quando))
	if appURL != "" {
		fmt.Fprintf(&b, "\nConsulte o histórico e selecione os alertas a receber em %s/configuracoes/seguranca.\n", appURL)
	}
	b.WriteString("\nEste aviso nunca contém senha nem código. Caso identifique algo irregular, altere as senhas das contas envolvidas.\n")
	return b.String()
}

// Expurgar apaga os alertas com mais de DiasGuarda dias e os aparelhos sem uso nesse tempo, entre empresas (roda pelo
// registro único de retenção).
func (c *Consumidor) Expurgar(ctx context.Context) error {
	_, err := c.expurgar(ctx)
	return err
}

func (c *Consumidor) expurgar(ctx context.Context) (int64, error) {
	corte := time.Now().AddDate(0, 0, -DiasGuarda)
	var total int64
	for _, q := range []string{
		`DELETE FROM seguranca_alertas WHERE id IN (SELECT id FROM seguranca_alertas WHERE ocorrido_em < $1 LIMIT $2)`,
		`DELETE FROM seguranca_dispositivos WHERE id IN (SELECT id FROM seguranca_dispositivos WHERE ultimo_em < $1 LIMIT $2)`,
	} {
		n, err := retencao.EmLotes(ctx, c.s.db, retencao.LotePadrao, func(ctx context.Context, tx pgx.Tx, lote int) (int64, error) {
			tag, err := tx.Exec(ctx, q, corte, lote)
			return tag.RowsAffected(), err
		})
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// RotinaRetencao é a rotina dos alertas e aparelhos de segurança no registro único (platform/retencao).
func (c *Consumidor) RotinaRetencao() retencao.Rotina {
	return retencao.Rotina{Nome: "seguranca", Tabelas: []string{"seguranca_alertas", "seguranca_dispositivos"}, Intervalo: time.Hour, Atraso: time.Minute,
		Regra:    fmt.Sprintf("alertas de segurança e aparelhos sem uso com mais de %d dias", DiasGuarda),
		Executar: c.expurgar}
}
