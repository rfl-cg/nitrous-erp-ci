package fidelidade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail"
)

// Nome do consumidor do aviso de pontos a vencer no despachante de eventos.
const Nome = "fidelidade"

// Consumidor manda o e-mail de «seus pontos vão vencer» quando a rotina diária publica fidelidade.pontos_vencendo (que já só sai
// para cliente com consentimento; aqui confere de novo, caso o cliente tenha revogado no meio do caminho). Entrega «pelo menos uma vez»:
// a marca por evento impede o e-mail repetido, e é desfeita se o envio falha.
type Consumidor struct{ s *Service }

func (s *Service) Consumidor() *Consumidor { return &Consumidor{s} }

func (*Consumidor) Nome() string { return Nome }

func (c *Consumidor) Tratar(ctx context.Context, e eventos.EventoSistema) error {
	if e.Tipo != eventos.FidelidadePontosVencendo || (c.s.mail == nil && c.s.fila == nil) {
		return nil
	}
	var carga cargaAviso
	if err := json.Unmarshal(e.Carga, &carga); err != nil {
		return nil // carga que não é nossa
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: e.TenantID, Nome: "Fidelidade", Tipo: "sistema", Canal: "agendador"})
	if c.s.fila != nil {
		return c.pelaFila(ctx, e, carga)
	}
	envio, err := mail.Preparar(ctx, c.s.mail)
	if err != nil || envio == nil || !envio.Ativo() {
		return err
	}
	var msg mail.Msg
	var marca string
	err = c.s.db.Tx(ctx, func(tx pgx.Tx) error {
		var nome, email string
		var aceita bool
		// mesma regra da janela do aviso: consentimento ativo e endereço fora dos bloqueios de marketing
		err := tx.QueryRow(ctx, `SELECT nome, coalesce(email, ''), promo_email_consentimento FROM pessoas p WHERE id = $1 AND papel = 'cliente' AND deleted_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM mk_bloqueios b WHERE b.email_normalizado = lower(btrim(p.email)))`, e.AgregadoID).Scan(&nome, &email, &aceita)
		if err == pgx.ErrNoRows || (err == nil && (!aceita || email == "")) {
			return nil
		}
		if err != nil {
			return err
		}
		loja, achou, err := db.NomeDe(ctx, tx, "lojas", carga.LojaID)
		if err != nil {
			return err
		}
		if !achou {
			return pgx.ErrNoRows
		}
		marca = chaveAviso(e)
		r, err := tx.Exec(ctx, `INSERT INTO evento_marcas (tenant_id, chave, expira_em) VALUES (app_tenant(), $1, current_date + 90) ON CONFLICT DO NOTHING`, marca)
		if err != nil {
			return err
		}
		if r.RowsAffected() == 0 {
			marca = "" // já enviado
			return nil
		}
		rodape := ""
		if c.s.descadastro != nil {
			rodape = "\n\nPara não receber mais promoções e avisos: " + c.s.descadastro(e.TenantID, e.AgregadoID, email)
		}
		msg = textoAviso(carga, nome, loja, email)
		msg.Corpo += rodape
		return nil
	})
	if err != nil || marca == "" {
		return err
	}
	if err = envio.Enviar(ctx, msg); err == nil || errors.Is(err, mail.ErrEnderecoSuprimido) {
		return nil // endereço suprimido: não adianta tentar de novo
	}
	limpeza, cancelar := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelar()
	_ = c.s.db.TxRegistrando(limpeza, "fidelidade.desfazer_marca_aviso", func(tx pgx.Tx) error {
		_, e := tx.Exec(limpeza, `DELETE FROM evento_marcas WHERE chave = $1`, marca)
		return e
	})
	return err
}

type cargaAviso struct {
	LojaID  uuid.UUID `json:"loja_id"`
	Pontos  int       `json:"pontos"`
	VenceEm string    `json:"vence_em"`
}

func chaveAviso(e eventos.EventoSistema) string { return "fidelidade.email:" + e.ID.String() }

// textoAviso é o e-mail de «seus pontos vão vencer», sem o rodapé de descadastro (quem manda é que o acrescenta).
func textoAviso(carga cargaAviso, nome, loja, email string) mail.Msg {
	venc := carga.VenceEm
	if t, okData := br.DataISO(venc); okData {
		venc = br.DataBRDe(t)
	}
	return mail.Msg{Para: email, LojaID: carga.LojaID, Aviso: true, Assunto: fmt.Sprintf("%s: seus pontos de fidelidade estão próximos do vencimento", loja),
		Corpo: fmt.Sprintf("Olá, %s.\n\nVocê tem %d pontos de fidelidade na %s que começam a vencer em %s. Use no seu próximo pedido ou troque por um vale-compra no balcão.\n\nVocê recebe este aviso porque aceitou receber nossas promoções por e-mail. Para não receber mais, use o link abaixo.", nome, carga.Pontos, loja, venc)}
}

// pelaFila entrega o aviso ao caminho das promoções, que confere consentimento e bloqueios na hora de mandar e marca a chave.
func (c *Consumidor) pelaFila(ctx context.Context, e eventos.EventoSistema, carga cargaAviso) error {
	if d, ok := br.DataISO(carga.VenceEm); ok && d.Before(br.HojeData()) {
		return nil // o envio esperou demais: os pontos já venceram
	}
	var msg mail.Msg
	achou := false
	err := c.s.db.Tx(ctx, func(tx pgx.Tx) error {
		var nome, email string
		err := tx.QueryRow(ctx, `SELECT nome, coalesce(email, '') FROM pessoas WHERE id = $1 AND papel = 'cliente' AND deleted_at IS NULL`, e.AgregadoID).Scan(&nome, &email)
		if err == pgx.ErrNoRows || (err == nil && email == "") {
			return nil
		}
		if err != nil {
			return err
		}
		loja, ok, err := db.NomeDe(ctx, tx, "lojas", carga.LojaID)
		if err != nil || !ok {
			return err
		}
		msg, achou = textoAviso(carga, nome, loja, email), true
		return nil
	})
	if err != nil || !achou {
		return err
	}
	return c.s.fila(ctx, chaveAviso(e), e.AgregadoID, msg)
}
