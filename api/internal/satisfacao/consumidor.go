package satisfacao

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/token"
)

// Nome do consumidor no despachante de eventos.
const Nome = "satisfacao"

// Consumidor recebe «satisfacao.devida» (publicado pela rotina diária) e manda o e-mail com o link da pesquisa. Entrega «pelo
// menos uma vez», mas a pesquisa é uma por venda: o registro nasce antes do envio e só vira «enviada» depois dele.
type Consumidor struct{ s *Service }

func (s *Service) Consumidor() *Consumidor { return &Consumidor{s} }

func (*Consumidor) Nome() string { return Nome }

func (c *Consumidor) Tratar(ctx context.Context, e eventos.EventoSistema) error {
	if e.Tipo != eventos.SatisfacaoDevida {
		return nil
	}
	var carga struct {
		VendedorID *uuid.UUID `json:"vendedor_id"`
		ClienteID  uuid.UUID  `json:"cliente_id"`
		LojaID     uuid.UUID  `json:"loja_id"`
	}
	if err := json.Unmarshal(e.Carga, &carga); err != nil || carga.ClienteID == uuid.Nil || carga.LojaID == uuid.Nil {
		return nil // carga que não é nossa: tentar de novo não resolve
	}
	return c.s.enviar(authctx.With(ctx, principalSistema(e.TenantID)), e.AgregadoID, carga.LojaID, carga.ClienteID, carga.VendedorID)
}

// tokenDe devolve o token da venda (que só vai no e-mail) e o hash que fica no banco. O token sai de um HMAC da empresa e da venda:
// uma nova tentativa de envio (evento repetido, falha do e-mail) gera o mesmo link, então o primeiro e-mail continua valendo. Sem
// segredo configurado (só em teste), o token é aleatório.
func (s *Service) tokenDe(tenant, pedido uuid.UUID) (string, []byte) {
	b := token.Bytes(24)
	if s.segredo != "" {
		copy(b, segredo.HMAC([]byte(s.segredo), []byte("nitrous:satisfacao:token:v1:"), tenant[:], pedido[:]))
	}
	tok := base64.RawURLEncoding.EncodeToString(b)
	return tok, hashToken(tok)
}

func hashToken(tok string) []byte {
	return token.Hash(strings.TrimSpace(tok))
}

func primeiroNome(nome string) string {
	if f := strings.Fields(nome); len(f) > 0 {
		return f[0]
	}
	return ""
}

func (s *Service) enviar(ctx context.Context, pedido, loja, cliente uuid.UUID, vendedor *uuid.UUID) error {
	envio, err := mail.Preparar(ctx, s.mail)
	if err != nil {
		return err
	}
	p := authctx.Atual(ctx)
	var msg mail.Msg
	var pesquisa uuid.UUID
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var ativo bool
		var validade int
		if err := tx.QueryRow(ctx, `SELECT ativo, validade_dias FROM satisfacao_config`).Scan(&ativo, &validade); err != nil || !ativo {
			if err == pgx.ErrNoRows {
				err = nil
			}
			return err // desligada depois do evento: nada a fazer
		}
		// uma pesquisa por vez por cliente: a regra dos 30 dias é conferida depois da trava, num comando novo (snapshot novo)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('satisfacao_cliente'), hashtext($1::text))`, cliente.String()); err != nil {
			return err
		}
		var nome, email, lojaNome string
		var consente, vendaOK, lojaOK, recente bool
		err := tx.QueryRow(ctx, `SELECT c.nome, lower(btrim(coalesce(c.email, ''))), c.promo_email_consentimento AND c.ativo AND c.deleted_at IS NULL, l.nome,
				EXISTS (SELECT 1 FROM pedidos p LEFT JOIN situacoes_pedido sv ON sv.id = p.situacao_venda_id
					WHERE p.id = $1 AND p.etapa = 'venda' AND p.deleted_at IS NULL AND p.cliente_id = c.id AND p.loja_id = l.id
					  AND lower(coalesce(sv.nome, '')) NOT LIKE 'cancelad%' AND NOT EXISTS (SELECT 1 FROM devolucoes dv WHERE dv.pedido_id = p.id)),
				(NOT EXISTS (SELECT 1 FROM satisfacao_config_lojas) OR EXISTS (SELECT 1 FROM satisfacao_config_lojas sl WHERE sl.loja_id = l.id)),
				EXISTS (SELECT 1 FROM pesquisas_satisfacao ps WHERE ps.cliente_id = c.id AND ps.pedido_id <> $1 AND ps.estado <> 'ignorada' AND ps.created_at > now() - interval '30 days')
			FROM pessoas c, lojas l WHERE c.id = $2 AND l.id = $3`, pedido, cliente, loja).Scan(&nome, &email, &consente, &lojaNome, &vendaOK, &lojaOK, &recente)
		if err == pgx.ErrNoRows {
			return nil // cliente ou loja apagados depois do evento
		}
		if err != nil {
			return err
		}
		motivo := ""
		switch {
		case !vendaOK || !lojaOK:
			return nil // venda excluída, cancelada ou devolvida, ou loja fora do filtro, depois do evento
		case recente:
			motivo = "O cliente já recebeu uma pesquisa nos últimos 30 dias."
		case !consente || email == "":
			motivo = "O cliente não aceita e-mails ou não tem e-mail."
		case envio == nil || !envio.Ativo():
			motivo = "Não há servidor de e-mail configurado."
		default:
			var bloqueado bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mk_bloqueios WHERE email_normalizado = $1)`, email).Scan(&bloqueado); err != nil {
				return err
			}
			if !bloqueado {
				sup, err := s.supressao.SupressoesMarketing(ctx, []string{email})
				if err != nil {
					return err
				}
				bloqueado = sup[email]
			}
			if bloqueado {
				motivo = "O destinatário solicitou não receber e-mails."
			}
		}
		tok, hash := s.tokenDe(p.TenantID, pedido)
		estado := "pendente"
		if motivo != "" {
			estado = "ignorada"
		}
		// Uma pesquisa por venda. Evento repetido: só refaz o token de quem ainda não chegou a mandar (pendente).
		err = tx.QueryRow(ctx, `INSERT INTO pesquisas_satisfacao (tenant_id, pedido_id, loja_id, cliente_id, vendedor_id, token_hash, estado, motivo, expira_em)
			VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7, now() + make_interval(days => $8))
			ON CONFLICT (tenant_id, pedido_id) DO UPDATE SET token_hash = excluded.token_hash, expira_em = excluded.expira_em, estado = excluded.estado, motivo = excluded.motivo
			WHERE pesquisas_satisfacao.estado = 'pendente'
			RETURNING id`, pedido, loja, cliente, vendedor, hash, estado, motivo, validade).Scan(&pesquisa)
		if err == pgx.ErrNoRows {
			return nil // já enviada, respondida ou ignorada
		}
		if err != nil || motivo != "" {
			pesquisa = uuid.Nil
			return err
		}
		desc := s.appURL + "/d/" + s.descadastro.LinkDescadastro(p.TenantID, cliente, email)
		msg = mail.Msg{Para: email, LojaID: loja, Aviso: true, Assunto: "Como foi sua compra na " + lojaNome + "?",
			Corpo: fmt.Sprintf("Olá, %s.\n\nAgradecemos a sua compra na %s. De 0 a 10, qual a probabilidade de você nos recomendar a um amigo?\n"+
				"Responda em menos de um minuto:\n\n%s/pesquisa/%s\n\nO link vale por %d dias.\n\n"+
				"Você recebe este e-mail porque aceitou receber mensagens da %s. Para deixar de receber: %s\n",
				primeiroNome(nome), lojaNome, s.appURL, tok, validade, lojaNome, desc)}
		return nil
	})
	if err != nil || pesquisa == uuid.Nil {
		return err
	}
	err = envio.Enviar(ctx, msg)
	fim, cancelar := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelar()
	switch {
	case err == nil:
		return s.db.Tx(fim, func(tx pgx.Tx) error {
			_, e := tx.Exec(fim, `UPDATE pesquisas_satisfacao SET estado = 'enviada', enviada_em = now() WHERE id = $1 AND estado = 'pendente'`, pesquisa)
			return e
		})
	case errors.Is(err, mail.ErrEnderecoSuprimido):
		return s.db.Tx(fim, func(tx pgx.Tx) error {
			_, e := tx.Exec(fim, `UPDATE pesquisas_satisfacao SET estado = 'ignorada', motivo = 'O destinatário solicitou não receber e-mails.' WHERE id = $1 AND estado = 'pendente'`, pesquisa)
			return e
		})
	}
	return err // fica «pendente»: a nova entrega do evento refaz o token e tenta de novo
}
