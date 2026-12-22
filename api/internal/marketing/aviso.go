package marketing

import (
	"context"
	"errors"
	"html"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/texto"
)

var errSemCota = errors.New("marketing: cota do dia esgotada")

// proximaAbertura é a próxima vez em que a janela de envio (8h às 20h de Brasília) abre depois de agora.
func proximaAbertura(agora time.Time) time.Time {
	l := agora.In(br.Local())
	abre := time.Date(l.Year(), l.Month(), l.Day(), 8, 0, 0, 0, br.Local())
	if !abre.After(l) {
		abre = abre.AddDate(0, 0, 1)
	}
	return abre
}

// EnviarAviso é a entrada de envio avulso de outros módulos pelo mesmo caminho das promoções (FID-02): só dentro da janela das 8h às
// 20h, com a mesma trava e a mesma cota diária, só para cliente que aceitou promoções e fora dos bloqueios, com o link de descadastro,
// uma vez por chave. msg leva o destinatário (Para), o assunto e o texto, sem o rodapé de descadastro. Quando ainda não dá para mandar,
// devolve eventos.Adiar. Sem o envio de promoções configurado, ou com o cliente fora das regras, não manda e não devolve erro.
func (s *Service) EnviarAviso(ctx context.Context, agora time.Time, chave string, cliente uuid.UUID, msg mail.Msg) error {
	if s.sender == nil || !s.sender.Ativo() {
		return nil
	}
	if h := agora.In(br.Local()).Hour(); h < 8 || h >= 20 {
		return eventos.Adiar(proximaAbertura(agora))
	}
	empresa := authctx.Atual(ctx).TenantID
	email := texto.NormalizarEmail(msg.Para)
	return s.db.SysTx(ctx, func(sys pgx.Tx) error {
		var trava bool
		if err := sys.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(673151)`).Scan(&trava); err != nil {
			return err
		}
		if !trava { // a fila de promoções está mandando
			return eventos.Adiar(agora.Add(time.Minute))
		}
		pausada, err := contaPausada(ctx, sys, agora)
		if err != nil {
			return err
		}
		if pausada {
			return eventos.Adiar(agora.Add(30 * time.Minute))
		}
		var ultima *time.Time
		if err := sys.QueryRow(ctx, `SELECT max(ultima_tentativa) FROM mk_cota_diaria WHERE dia=$1::text::date`, diaCota(agora)).Scan(&ultima); err != nil {
			return err
		}
		if ultima != nil {
			if falta := ultima.Add(time.Second).Sub(agora); falta > 0 && falta <= time.Second {
				if err := espera.Dormir(ctx, falta); err != nil {
					return err
				}
			}
		}
		mandar := false
		err = s.db.Tx(ctx, func(tx pgx.Tx) error {
			var id uuid.UUID
			err := tx.QueryRow(ctx, `SELECT id FROM pessoas p WHERE id=$1 AND papel='cliente' AND ativo AND deleted_at IS NULL
				AND promo_email_consentimento AND lower(btrim(email))=$2
				AND NOT EXISTS(SELECT FROM mk_bloqueios WHERE email_normalizado=$2) FOR SHARE`, cliente, email).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			bloqueios, err := s.supressao.SupressoesMarketing(ctx, []string{email})
			if err != nil || bloqueios[email] {
				return err
			}
			tag, err := tx.Exec(ctx, `INSERT INTO evento_marcas (tenant_id, chave, expira_em) VALUES (app_tenant(), $1, current_date + 90) ON CONFLICT DO NOTHING`, chave)
			if err != nil || tag.RowsAffected() == 0 {
				return err // já enviado
			}
			var reservou bool
			if err := tx.QueryRow(ctx, `SELECT mk_reservar_envio($1::timestamptz)`, agora).Scan(&reservou); err != nil {
				return err
			}
			if !reservou {
				return errSemCota // desfaz a marca
			}
			mandar = true
			return nil
		})
		if errors.Is(err, errSemCota) {
			return eventos.Adiar(proximaAbertura(agora))
		}
		if err != nil || !mandar {
			return err
		}
		token := s.LinkDescadastro(empresa, cliente, email)
		pagina := strings.TrimRight(s.appURL, "/") + "/d/" + token
		msg.Para, msg.Aviso = email, true
		msg.HTML = "<p>" + strings.ReplaceAll(html.EscapeString(msg.Corpo), "\n", "<br>") + `</p><p><a href="` + html.EscapeString(pagina) + `">Não receber mais promoções e avisos</a></p>`
		msg.Corpo += "\n\nPara não receber mais promoções e avisos: " + pagina
		// O id estável é a chave de idempotência no provedor.
		_, falha := s.sender.EnviarPromocao(ctx, mail.Promocao{Msg: msg, ID: uuid.NewSHA1(empresa, []byte(chave)), Descadastro: s.urlPublica + "/v1/publico/descadastro/" + token})
		if falha == nil {
			return nil
		}
		limpeza, cancelar := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancelar()
		if _, err := s.pausarConta(limpeza, agora, falha); err != nil {
			return err
		}
		if err := s.db.TxRegistrando(limpeza, "marketing.desfazer_marca_aviso", func(tx pgx.Tx) error {
			_, e := tx.Exec(limpeza, `DELETE FROM evento_marcas WHERE chave = $1`, chave)
			return e
		}); err != nil {
			return err
		}
		return falha
	})
}
