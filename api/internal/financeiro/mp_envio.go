package financeiro

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	mailer "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Link de pagamento por e-mail: o modelo «link_pagamento» da empresa (Financeiro › Auxiliares), pelo mesmo caminho do Pix e do
// recibo (mailer.Preparar, histórico em «Envios»). Só envia o link que já existe: não cria cobrança.

// CorpoLinkPadrao é exportado para o teste que o compara com a semente das empresas novas (migration 2340).
const (
	assuntoLinkPadrao = "Link de pagamento nº [codigo]"
	CorpoLinkPadrao   = "Olá, [cliente].\n\nPague o valor de R$ [valor] (vencimento [vencimento]) pelo link abaixo:\n\n[link]\n\nAtenciosamente,\n[empresa]"
)

// EnviarLinkMP manda ao cliente o link de pagamento ativo. Exige o mesmo que enviar uma cobrança (PermEnviarPix e ver contas a
// receber).
func (s *Service) EnviarLinkMP(ctx context.Context, id uuid.UUID, in EnvioDocumentoInput) (EnvioDocumento, error) {
	if err := perms.Require(ctx, PermEnviarPix); err != nil {
		return EnvioDocumento{}, err
	}
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return EnvioDocumento{}, err
	}
	var lancID, loja uuid.UUID
	var para, assunto, corpo string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var link MPLink
		var vale bool
		if err := tx.QueryRow(ctx, `SELECT lancamento_id, expira_em > now() FROM mp_cobrancas WHERE id = $1 AND situacao <> 'criando'`, id).Scan(&lancID, &vale); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("Link de pagamento")
			}
			return err
		}
		// a conta primeiro: loja e escopo do usuário (outra empresa ou carteira alheia é «não encontrada»)
		x, err := carregar(ctx, tx, Receber, lancID, false)
		if err != nil {
			return err
		}
		if link, err = s.obterMPLink(ctx, tx, id); err != nil {
			return err
		}
		switch {
		case link.Situacao != "ativa" || !vale:
			return apperr.Conflict("Este link não é mais válido. Gere um novo link.")
		case x.CanceladoEm != nil:
			return apperr.Conflict("Este lançamento está cancelado.")
		case num.S2(x.saldo()) != link.Valor:
			return apperr.Conflict("O saldo da conta mudou depois que o link foi criado. Cancele o link e gere um novo.")
		}
		loja = x.LojaID
		if para, err = destinatarioEmail(ctx, tx, in.Para, x.PessoaID, "Informe um e-mail válido (o cliente não tem e-mail cadastrado)."); err != nil {
			return err
		}
		m, err := modeloEmail(ctx, tx, "link_pagamento", assuntoLinkPadrao, CorpoLinkPadrao)
		if err != nil {
			return err
		}
		var empresa string
		if err := tx.QueryRow(ctx, `SELECT nome FROM tenants`).Scan(&empresa); err != nil {
			return err
		}
		vars := map[string]string{"codigo": fmt.Sprint(x.Numero), "cliente": x.PessoaNome, "valor": br.Moeda(link.Valor), "vencimento": br.DataBRDe(x.Vencimento), "empresa": empresa, "link": link.Link}
		assunto, corpo = preencherModelo(m.Assunto, vars), preencherModelo(m.Corpo, vars)
		return nil
	})
	if err != nil {
		return EnvioDocumento{}, err
	}
	return s.enviarDoLancamento(ctx, lancID, loja, DocEnvioLink, para, func() (mailer.Msg, error) {
		return mailer.Msg{Assunto: assunto, Corpo: corpo}, nil
	})
}
