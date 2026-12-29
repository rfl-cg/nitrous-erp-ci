package cobranca

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail"
)

// Nome do consumidor da régua no despachante de eventos.
const Nome = "cobranca"

// Consumidor é o canal «régua de cobrança» do despachante (W-01): recebe cobranca.passo, que a rotina diária da W-01b
// publica, e manda o e-mail do passo ao cliente pelo SMTP da empresa (CF-08) ou do sistema. Entrega «pelo menos uma vez»,
// mas o e-mail sai uma única vez: o histórico (cobranca_envios) é reservado antes do envio e desfeito se o envio falha.
type Consumidor struct{ s *Service }

func (s *Service) Consumidor() *Consumidor { return &Consumidor{s} }

func (*Consumidor) Nome() string { return Nome }

func (c *Consumidor) Tratar(ctx context.Context, e eventos.EventoSistema) error {
	if e.Tipo != eventos.CobrancaPasso {
		return nil
	}
	var carga struct {
		PassoDias int `json:"passo_dias"`
	}
	if err := json.Unmarshal(e.Carga, &carga); err != nil {
		return nil // carga que não é nossa: não adianta tentar de novo
	}
	ctx = authctx.With(ctx, principalSistema(e.TenantID))
	c.s.enfileirarWhatsApp(ctx, e, carga.PassoDias) // CH: antes do e-mail, para o WhatsApp não depender dele (a chave evita repetir)
	return c.s.enviarPasso(ctx, e, carga.PassoDias)
}

func (s *Service) enviarPasso(ctx context.Context, e eventos.EventoSistema, dias int) error {
	envio, err := mail.Preparar(ctx, s.mail)
	if err != nil {
		return err
	}
	var msg mail.Msg
	var reserva uuid.UUID
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var ja bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cobranca_envios WHERE evento_id = $1)`, e.ID).Scan(&ja); err != nil || ja {
			return err
		}
		c, err := lerConta(ctx, tx, e.AgregadoID)
		if ae, ok := apperr.As(err); ok && ae.Kind == apperr.KindNotFound {
			return nil // conta apagada depois do evento
		}
		if err != nil {
			return err
		}
		ignorar := func(motivo string, destino string) error {
			_, err := tx.Exec(ctx, `INSERT INTO cobranca_envios (id, tenant_id, lancamento_id, loja_id, pessoa_id, passo_dias, vencimento, canal, status, motivo, destinatario, evento_id, ator_nome)
				VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, 'email', 'ignorado', $7, $8, $9, $10) ON CONFLICT DO NOTHING`,
				uuid.Must(uuid.NewV7()), e.AgregadoID, c.loja, c.pessoa, dias, c.vencimento, motivo, destino, e.ID, "Régua de cobrança")
			return err
		}
		pol, err := lerPolitica(ctx, tx, c.loja)
		if err != nil {
			return err
		}
		switch {
		case !c.cobravel() || c.cancelada || c.saldo.Sign() <= 0:
			return ignorar("A conta já foi quitada ou cancelada.", "")
		case !pol.Regua:
			return ignorar("A régua desta loja foi desativada.", "")
		case c.pessoa == nil:
			return ignorar("A conta não tem cliente.", "")
		}
		pe, err := lerPessoa(ctx, tx, *c.pessoa)
		if err != nil {
			return err
		}
		var passo Passo
		err = tx.QueryRow(ctx, `SELECT dias, assunto, mensagem, ativo FROM cobranca_passos WHERE dias = $1 AND ativo`, dias).Scan(&passo.Dias, &passo.Assunto, &passo.Mensagem, &passo.Ativo)
		switch {
		case err == pgx.ErrNoRows:
			return ignorar("O passo foi desativado ou removido da régua.", pe.email)
		case err != nil:
			return err
		case pe.excluida:
			return ignorar("Cliente excluído.", pe.email)
		case pe.inativa:
			return ignorar("Cliente inativo.", pe.email)
		case pe.saiu:
			return ignorar("O cliente foi removido da cobrança automática.", pe.email)
		case pe.email == "":
			return ignorar("O cliente não tem e-mail cadastrado.", "")
		case envio == nil || !envio.Ativo():
			return ignorar("Não há servidor de e-mail configurado.", pe.email)
		}
		d, err := dadosDoLembrete(ctx, tx, c, pol, pe, e.OcorridoEm)
		if err != nil {
			return err
		}
		msg = mail.Msg{Para: pe.email, Assunto: d.Montar(passo.Assunto), Corpo: d.Montar(passo.Mensagem), LojaID: c.loja}
		reserva = uuid.Must(uuid.NewV7())
		r, err := tx.Exec(ctx, `INSERT INTO cobranca_envios (id, tenant_id, lancamento_id, loja_id, pessoa_id, passo_dias, vencimento, canal, status, destinatario, assunto, evento_id, ator_nome)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, 'email', 'enviado', $7, $8, $9, $10) ON CONFLICT DO NOTHING`,
			reserva, e.AgregadoID, c.loja, c.pessoa, dias, c.vencimento, pe.email, msg.Assunto, e.ID, "Régua de cobrança")
		if err == nil && r.RowsAffected() == 0 {
			reserva = uuid.Nil // outro evento do mesmo passo já enviou
		}
		return err
	})
	if err != nil || reserva == uuid.Nil {
		return err
	}
	if err = envio.Enviar(ctx, msg); err == nil {
		return nil
	}
	limpeza, cancelar := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelar()
	if errors.Is(err, mail.ErrEnderecoSuprimido) {
		return s.db.Tx(limpeza, func(tx pgx.Tx) error {
			_, e := tx.Exec(limpeza, `UPDATE cobranca_envios SET status = 'ignorado', motivo = $2 WHERE id = $1`, reserva, err.Error())
			return e
		})
	}
	if e2 := s.db.Tx(limpeza, func(tx pgx.Tx) error {
		_, e := tx.Exec(limpeza, `DELETE FROM cobranca_envios WHERE id = $1`, reserva)
		return e
	}); e2 != nil {
		return err
	}
	return err
}

// dadosDoLembrete monta o que o texto do lembrete usa (e-mail e WhatsApp), com os encargos no dia do evento.
func dadosDoLembrete(ctx context.Context, tx pgx.Tx, c contaCobranca, pol Politica, pe pessoaCobranca, ocorrido time.Time) (DadosMensagem, error) {
	loja, achou, err := db.NomeDe(ctx, tx, "lojas", c.loja)
	if err == nil && !achou {
		err = pgx.ErrNoRows
	}
	if err != nil {
		return DadosMensagem{}, err
	}
	calc := encargosDe(c, pol, br.DiaEmBrasilia(ocorrido), decimal.Zero)
	return DadosMensagem{Cliente: pe.nome, Loja: loja, Numero: strconv.FormatInt(c.numero, 10), Vencimento: c.vencimento.Format(time.DateOnly), Valor: c.saldo,
		Multa: decimal.RequireFromString(calc.Multa), Juros: decimal.RequireFromString(calc.Juros), Atraso: calc.DiasAtraso}, nil
}
