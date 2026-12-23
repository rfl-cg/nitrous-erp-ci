package financeiro

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	mailer "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Link de pagamento por e-mail: o modelo «link_pagamento» da empresa (Financeiro › Auxiliares), pelo mesmo caminho do Pix e do
// recibo (mailer.Preparar, histórico em «Envios»). Só envia o link que já existe: não cria cobrança.

const (
	assuntoLinkPadrao = "Link de pagamento nº [codigo]"
	corpoLinkPadrao   = "Olá, [cliente]!\n\nPague o valor de R$ [valor] (vencimento [vencimento]) pelo link abaixo:\n\n[link]\n\nObrigado,\n[empresa]"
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
	var out EnvioDocumento
	var lancID, loja uuid.UUID
	var assunto, corpo string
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
			return apperr.Conflict("Este link não vale mais. Gere um link novo.")
		case x.CanceladoEm != nil:
			return apperr.Conflict("Este lançamento está cancelado.")
		case num.S2(x.saldo()) != link.Valor:
			return apperr.Conflict("O saldo da conta mudou depois que o link foi criado. Cancele o link e gere um novo.")
		}
		loja = x.LojaID
		para := destinoDigitado(in.Para)
		if para == "" && x.PessoaID != nil {
			if err := tx.QueryRow(ctx, `SELECT coalesce(email,'') FROM pessoas WHERE id = $1`, *x.PessoaID).Scan(&para); err != nil {
				return err
			}
		}
		para, ok := texto.EnderecoEmail(para)
		if !ok {
			return apperr.Invalid(map[string]string{"para": "Informe um e-mail válido (o cliente não tem e-mail cadastrado)."})
		}
		out.Para = para
		m, err := modeloEmail(ctx, tx, "link_pagamento", assuntoLinkPadrao, corpoLinkPadrao)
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
	// o teto conta só depois das recusas: pedido recusado não gasta envio (SEG-52, SEG-53)
	if err := s.limitarEnvio(ctx, lancID); err != nil {
		return EnvioDocumento{}, err
	}
	// configuração de e-mail resolvida antes da transação e envio fora dela (SMTP lento não segura conexão do banco)
	envio, err := mailer.Preparar(ctx, s.mail)
	if err != nil {
		return EnvioDocumento{}, err
	}
	if out.SemEmail = envio == nil || !envio.Ativo(); out.SemEmail {
		return out, nil
	}
	var msg mailer.Msg
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		msg = cadastros.EmailComLogo(ctx, tx, s.arquivos, loja, mailer.Msg{Para: out.Para, Assunto: assunto, Corpo: corpo})
		return nil
	}); err != nil {
		return out, err
	}
	erroEnvio := envio.Enviar(ctx, msg)
	// o registro vai em transação própria: o e-mail já saiu (ou falhou) e isso não pode ser desfeito pelo registro
	bg := context.WithoutCancel(ctx)
	if err := s.db.Tx(bg, func(tx pgx.Tx) error {
		return registrarEnvio(bg, tx, lancID, DocEnvioLink, out.Para, msg.Assunto, erroEnvio)
	}); err != nil {
		slog.ErrorContext(bg, "financeiro: não gravou o envio do link de pagamento no histórico", "lancamento", lancID, "erro", err)
	}
	if erroEnvio != nil {
		return out, apperr.InvalidMsg("Não foi possível enviar o e-mail: " + erroEnvio.Error())
	}
	out.Enviado = true
	return out, nil
}
