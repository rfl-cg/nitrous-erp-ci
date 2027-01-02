package marketing

import (
	"context"
	"net"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/texto"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type clienteEmail struct {
	email, nome, celular, telefone string
	ativo                          bool
	revisao                        int64
}

const clienteAtivoSQL = "papel='cliente' AND deleted_at IS NULL"

func confereCliente(ctx context.Context, tx pgx.Tx, id uuid.UUID, trava bool) (c clienteEmail, err error) {
	q := `SELECT coalesce(email,''), nome, coalesce(celular,''), coalesce(telefone,''), promo_email_consentimento, promo_email_revisao
		FROM pessoas WHERE id=$1 AND ` + clienteAtivoSQL
	if trava {
		q += " FOR UPDATE"
	}
	err = tx.QueryRow(ctx, q, id).Scan(&c.email, &c.nome, &c.celular, &c.telefone, &c.ativo, &c.revisao)
	c.email = texto.NormalizarEmail(c.email)
	if err == nil { // PERM-05: cliente fora do escopo da pessoa é 404 (sem principal, como nos links públicos, o escopo é neutro)
		err = acesso.ExigirRegistro(ctx, tx, acesso.DomClientes, acesso.OpVer, id, "Cliente")
	}
	return
}

// Serializa alterações de consentimento para fichas que compartilham o endereço.
func travarClienteEmail(ctx context.Context, tx pgx.Tx, id uuid.UUID) (clienteEmail, error) {
	c, err := confereCliente(ctx, tx, id, false)
	if err != nil {
		return c, err
	}
	if err := travarEndereco(ctx, tx, c.email); err != nil {
		return c, err
	}
	atual, err := confereCliente(ctx, tx, id, true)
	if err == nil && atual.email != c.email {
		return atual, apperr.Conflict("O e-mail mudou. Confira a ficha e tente novamente.")
	}
	return atual, err
}

func travarEndereco(ctx context.Context, tx pgx.Tx, email string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text || ':mk:' || $1, 0))`, email)
	return err
}

func revogarEndereco(ctx context.Context, tx pgx.Tx, email string, in AlterarConsentimentoEmail, ip, agente string) error {
	rows, err := tx.Query(ctx, `WITH revogados AS (
		UPDATE pessoas SET promo_email_consentimento=false, promo_email_origem=$2, promo_email_em=now(),
			promo_email_por=NULL, promo_email_revisao=promo_email_revisao+1
		WHERE papel='cliente' AND promo_email_consentimento AND lower(btrim(email))=$1 RETURNING id
	)
	INSERT INTO cliente_consentimentos (cliente_id, acao, origem, detalhe, ip, user_agent)
	SELECT id,'revogado',$2,$3,$4,$5 FROM revogados RETURNING id, cliente_id`, email, in.Origem, in.Detalhe, net.ParseIP(ip), agente)
	if err != nil {
		return err
	}
	type revogado struct{ Registro, Cliente uuid.UUID }
	feitos, err := pgx.CollectRows(rows, pgx.RowToStructByPos[revogado])
	if err != nil {
		return err
	}
	// um por ficha que tinha o consentimento: o mesmo endereço pode estar em mais de um cadastro
	for _, r := range feitos {
		if err := registrarConsentimento(ctx, tx, r.Registro, r.Cliente, "revogado", in.Origem); err != nil {
			return err
		}
	}
	return nil
}

func lerConsentimento(ctx context.Context, tx pgx.Tx, id uuid.UUID) (out ConsentimentoEmail, err error) {
	err = tx.QueryRow(ctx, `SELECT promo_email_consentimento, coalesce(promo_email_origem,''), promo_email_em,
		EXISTS (SELECT FROM mk_bloqueios WHERE email_normalizado=lower(btrim(pessoas.email)))
		FROM pessoas WHERE id=$1 AND `+clienteAtivoSQL, id).Scan(&out.Ativo, &out.Origem, &out.Em, &out.Bloqueado)
	if err != nil {
		return
	}
	rows, err := tx.Query(ctx, `SELECT acao, origem, detalhe, usuario_id, criado_em
		FROM cliente_consentimentos WHERE cliente_id=$1 ORDER BY criado_em DESC, id DESC`, id)
	if err != nil {
		return out, err
	}
	out.Historico, err = pgx.CollectRows(rows, pgx.RowToStructByPos[EventoConsentimentoEmail])
	return
}

func gravarConsentimento(ctx context.Context, tx pgx.Tx, id uuid.UUID, c clienteEmail, in AlterarConsentimentoEmail, usuario *uuid.UUID, ip, agente string, reconfirmado bool) error {
	if in.Ativo == c.ativo && !reconfirmado {
		return nil
	}
	acao := "revogado"
	if in.Ativo {
		acao = "concedido"
	}
	_, err := tx.Exec(ctx, `UPDATE pessoas SET promo_email_consentimento=$2, promo_email_origem=$3,
		promo_email_em=now(), promo_email_por=$4, promo_email_revisao=promo_email_revisao+1 WHERE id=$1`,
		id, in.Ativo, in.Origem, usuario)
	if err != nil {
		return err
	}
	var registro uuid.UUID
	if err = tx.QueryRow(ctx, `INSERT INTO cliente_consentimentos (cliente_id, acao, origem, detalhe, usuario_id, ip, user_agent)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, id, acao, in.Origem, in.Detalhe, usuario, net.ParseIP(ip), agente).Scan(&registro); err != nil {
		return err
	}
	return registrarConsentimento(ctx, tx, registro, id, acao, in.Origem)
}

// registrarConsentimento grava o registro do próprio consentimento (não o do cliente), sem a prova, o endereço nem o aparelho.
func registrarConsentimento(ctx context.Context, tx pgx.Tx, registro, cliente uuid.UUID, acao, origem string) error {
	// o link da promoção e o aviso do provedor chegam sem usuário: quem registra é o sistema
	if p := authctx.Atual(ctx); p.Tipo == "" {
		p.Tipo = "sistema"
		ctx = authctx.With(ctx, p)
	}
	return audit.Log(ctx, tx, "consentimento_email", registro, acao, map[string]any{"cliente_id": cliente, "origem": origem})
}
