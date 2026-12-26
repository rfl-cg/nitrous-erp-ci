package financeiro

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	mailer "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/pix"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
)

// Pix com QR estático (F-08): o BR Code leva a chave Pix de uma conta bancária da empresa e o valor. Não há
// gateway: o dinheiro cai direto na conta e quem recebe confere e dá a baixa.

type PixInput struct {
	LancamentoID *uuid.UUID `json:"lancamento_id" doc:"Conta a receber em aberto: o QR é gerado com o saldo dela."`
	ContaID      *uuid.UUID `json:"conta_id,omitempty" required:"false" doc:"Conta que recebe. Vazio: a conta do lançamento; se ela não tiver chave Pix, a primeira conta da loja que tenha."`
	// SemHistorico não grava "pix_gerado" no histórico do lançamento: a ferramenta MCP é só leitura, e o envio por
	// e-mail grava o "pix_gerado" só depois que o e-mail sai.
	SemHistorico bool `json:"-"`
}

type PixCobranca struct {
	CopiaECola     string     `json:"copia_e_cola" doc:"BR Code (Pix copia e cola): o mesmo texto contido no QR Code"`
	Valor          string     `json:"valor" doc:"Valor embutido no QR"`
	ContaID        uuid.UUID  `json:"conta_id"`
	ContaNome      string     `json:"conta_nome"`
	ChaveTipo      string     `json:"chave_tipo" enum:"cpf,cnpj,email,telefone,aleatoria"`
	ChaveMascarada string     `json:"chave_mascarada"`
	Beneficiario   string     `json:"beneficiario" doc:"Nome do recebedor como aparece para o pagador"`
	Cidade         string     `json:"cidade"`
	TxID           string     `json:"txid"`
	LancamentoID   *uuid.UUID `json:"lancamento_id"`
}

// contaPix é uma conta com chave Pix pronta para receber.
type contaPix struct {
	id         uuid.UUID
	nome, tipo string
	chave      string
}

func (s *Service) ComEmail(m mailer.Sender) *Service {
	s.mail = m
	return s
}

// ComArquivos dá o armazenamento de onde vem a logomarca dos e-mails.
func (s *Service) ComArquivos(st storage.Storage) *Service {
	s.arquivos = st
	return s
}

// contaParaPix escolhe a conta que atende a loja: a pedida (precisa ter chave), a preferida (da forma ou do lançamento)
// e, na falta de chave nelas, a primeira conta ativa da loja que tenha.
func contaParaPix(ctx context.Context, tx pgx.Tx, f apperr.Fields, loja uuid.UUID, pedida *uuid.UUID, preferida uuid.UUID) (contaPix, error) {
	const base = `SELECT c.id, c.nome, coalesce(c.pix_tipo,''), c.pix_chave FROM contas_bancarias c
		WHERE c.ativo AND c.pix_chave <> '' AND c.pix_tipo IS NOT NULL
		AND EXISTS (SELECT 1 FROM conta_bancaria_lojas x WHERE x.conta_id = c.id AND x.loja_id = $1)`
	var c contaPix
	busca := func(extra string, args ...any) error {
		return tx.QueryRow(ctx, base+extra, append([]any{loja}, args...)...).Scan(&c.id, &c.nome, &c.tipo, &c.chave)
	}
	if pedida != nil {
		if err := confere(ctx, tx, f, "conta_id", "contas", *pedida); err != nil {
			return c, err
		}
		if f.Err() != nil {
			return c, f.Err()
		}
		err := busca(` AND c.id = $2`, *pedida)
		if err == pgx.ErrNoRows {
			return c, apperr.Invalid(map[string]string{"conta_id": "Esta conta não tem chave Pix, está inativa ou não atende esta loja."})
		}
		return c, err
	}
	if preferida != uuid.Nil {
		err := busca(` AND c.id = $2`, preferida)
		if err == nil || err != pgx.ErrNoRows {
			return c, err
		}
	}
	err := busca(` ORDER BY c.nome LIMIT 1`)
	if err == pgx.ErrNoRows {
		return c, apperr.Invalid(map[string]string{"conta_id": "Nenhuma conta bancária desta loja tem chave Pix. Cadastre em Financeiro › Contas, plano e categorias › Contas bancárias."})
	}
	return c, err
}

// GerarPix devolve o QR (copia e cola) para receber o saldo de uma conta a receber.
func (s *Service) GerarPix(ctx context.Context, in PixInput) (PixCobranca, error) {
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return PixCobranca{}, err
	}
	var out PixCobranca
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, _, err = s.gerarPix(ctx, tx, in)
		return err
	})
	return out, err
}

type destinoPix struct {
	pessoaID                          *uuid.UUID
	pessoaNome, codigo, valor, vencim string
}

func (s *Service) gerarPix(ctx context.Context, tx pgx.Tx, in PixInput) (PixCobranca, destinoPix, error) {
	f := apperr.Fields{}
	var d destinoPix
	var valor decimal.Decimal
	var preferida uuid.UUID
	var loja uuid.UUID
	var txid, descricao string
	if in.LancamentoID != nil {
		x, err := carregar(ctx, tx, Receber, *in.LancamentoID, false)
		if err != nil {
			return PixCobranca{}, d, err
		}
		if x.CanceladoEm != nil {
			return PixCobranca{}, d, apperr.Conflict("Este lançamento está cancelado.")
		}
		if valor = x.saldo(); !valor.IsPositive() {
			return PixCobranca{}, d, apperr.Conflict("Este lançamento não tem saldo em aberto.")
		}
		if err := naMaquininhaImpede(ctx, tx, x.ID, "gerar o Pix"); err != nil {
			return PixCobranca{}, d, err
		}
		preferida, loja = x.ContaID, x.LojaID
		txid = fmt.Sprintf("REC%d", x.Numero)
		if x.Parcelas > 1 {
			txid += fmt.Sprintf("P%d", x.Parcela)
		}
		descricao = "Conta " + fmt.Sprint(x.Numero)
		d = destinoPix{x.PessoaID, x.PessoaNome, fmt.Sprint(x.Numero), num.S2(valor), br.DataBRDe(x.Vencimento)}
	} else {
		return PixCobranca{}, d, apperr.Invalid(map[string]string{"lancamento_id": "Informe a conta a receber."})
	}
	if err := f.Err(); err != nil {
		return PixCobranca{}, d, err
	}
	conta, err := contaParaPix(ctx, tx, f, loja, in.ContaID, preferida)
	if err != nil {
		return PixCobranca{}, d, err
	}
	var nome, cidade string
	if err := tx.QueryRow(ctx, `SELECT coalesce(nullif(l.razao_social,''), l.nome), coalesce(fl.cidade,'') FROM lojas l
		LEFT JOIN fiscal_lojas fl ON fl.loja_id = l.id WHERE l.id = $1`, loja).Scan(&nome, &cidade); err != nil {
		return PixCobranca{}, d, err
	}
	if strings.TrimSpace(cidade) == "" {
		cidade = "BRASIL" // o campo é obrigatório no BR Code; a cidade da loja vem do cadastro fiscal
	}
	chave, ok := pix.NormalizarChave(conta.tipo, conta.chave)
	if !ok {
		return PixCobranca{}, d, apperr.Invalid(map[string]string{"conta_id": "A chave Pix da conta " + conta.nome + " é inválida. Corrija em Contas bancárias."})
	}
	code, err := pix.BRCode(pix.Cobranca{Chave: chave, Valor: valor, Nome: nome, Cidade: cidade, TxID: txid, Descricao: descricao})
	if err != nil {
		return PixCobranca{}, d, apperr.InvalidMsg(err.Error())
	}
	out := PixCobranca{CopiaECola: code, Valor: num.S2(valor), ContaID: conta.id, ContaNome: conta.nome, ChaveTipo: conta.tipo,
		ChaveMascarada: pix.MascararChave(conta.tipo, chave), Beneficiario: pix.ASCII(nome), Cidade: pix.ASCII(cidade), TxID: pix.TxID(txid), LancamentoID: in.LancamentoID}
	if in.LancamentoID != nil && !in.SemHistorico {
		if err := audit.Log(ctx, tx, "lancamento", *in.LancamentoID, "pix_gerado", map[string]any{"valor": out.Valor, "conta": conta.nome}); err != nil {
			return out, d, err
		}
	}
	return out, d, nil
}

// ---------- Envio por e-mail ----------

const (
	assuntoPixPadrao = "Pix para pagamento nº [codigo] - vencimento [vencimento]"
	corpoPixPadrao   = "Olá, [cliente].\n\nPara pagar R$ [valor] (vencimento [vencimento]) por Pix, abra o app do seu banco, escolha Pix copia e cola e cole o código abaixo:\n\n[pix]\n\nAtenciosamente,\n[empresa]"
)

type EnvioPix struct {
	Enviado  bool   `json:"enviado"`
	Para     string `json:"para" sensivel:"contato"`
	SemEmail bool   `json:"sem_email" doc:"O envio de e-mail não está configurado neste ambiente"`
}

type EnvioPixInput struct {
	Para string `json:"para,omitempty" required:"false" maxLength:"200" doc:"E-mail do destinatário. Vazio: o e-mail do cliente do lançamento"`
	// MP-04d: como no boleto
	ConfirmarLinkAtivo bool `json:"confirmar_link_pagamento_ativo,omitempty" required:"false" doc:"Enviar mesmo com link de pagamento ativo para a conta (nada é cancelado). Apenas por uma pessoa, na tela"`
}

func preencherModelo(t string, vars map[string]string) string {
	return texto.PreencherTags(t, vars)
}

// PermEnviarPix é o que o envio do Pix por e-mail exige (SEG-44): quem cobra ou edita contas a receber. Só «ver» não basta, porque o
// envio manda e-mail de verdade ao cliente. O MCP usa a mesma constante no pedido de aprovação (mcpserver/escritas.go).
const PermEnviarPix = "financeiro.receber.cobrar|financeiro.receber.editar"

// EnviarPix manda ao cliente o modelo de e-mail "pix", com o copia e cola do saldo do lançamento.
func (s *Service) EnviarPix(ctx context.Context, id uuid.UUID, in EnvioPixInput) (EnvioPix, error) {
	if err := perms.Require(ctx, PermEnviarPix); err != nil {
		return EnvioPix{}, err
	}
	// o envio lê a conta a receber e o cliente: «ver» continua exigido além de cobrar/editar
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return EnvioPix{}, err
	}
	if err := s.limitarEnvio(ctx, id); err != nil {
		return EnvioPix{}, err
	}
	// configuração de e-mail resolvida antes da transação e envio fora dela (SMTP lento não segura conexão do banco)
	envio, err := mailer.Preparar(ctx, s.mail)
	if err != nil {
		return EnvioPix{}, err
	}
	out := EnvioPix{SemEmail: envio == nil || !envio.Ativo()}
	var msg mailer.Msg
	var gerado map[string]any
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// com envio, o "pix_gerado" só vai ao histórico junto com o "pix_enviado", depois que o e-mail sai
		c, d, err := s.gerarPix(ctx, tx, PixInput{LancamentoID: &id, SemHistorico: !out.SemEmail})
		if err != nil {
			return err
		}
		para := destinoDigitado(in.Para)
		if para == "" && d.pessoaID != nil {
			if err := tx.QueryRow(ctx, `SELECT coalesce(email,'') FROM pessoas WHERE id = $1`, *d.pessoaID).Scan(&para); err != nil {
				return err
			}
		}
		para, ok := texto.EnderecoEmail(para)
		if !ok {
			return apperr.Invalid(map[string]string{"para": "Informe um e-mail válido (o cliente não tem e-mail cadastrado)."})
		}
		out.Para = para
		if out.SemEmail {
			return nil
		}
		if err := conferirLinkAtivo(ctx, tx, id, in.ConfirmarLinkAtivo, "o Pix"); err != nil {
			return err
		}
		m, err := modeloPix(ctx, tx)
		if err != nil {
			return err
		}
		var empresa string
		if err := tx.QueryRow(ctx, `SELECT nome FROM tenants`).Scan(&empresa); err != nil {
			return err
		}
		gerado = map[string]any{"valor": c.Valor, "conta": c.ContaNome}
		vars := map[string]string{"codigo": d.codigo, "cliente": d.pessoaNome, "valor": br.Moeda(d.valor), "vencimento": d.vencim, "empresa": empresa, "pix": c.CopiaECola}
		var lojaEmail uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT loja_id FROM lancamentos WHERE id=$1`, id).Scan(&lojaEmail); err != nil {
			return err
		}
		msg = cadastros.EmailComLogo(ctx, tx, s.arquivos, lojaEmail, mailer.Msg{Para: para, Assunto: preencherModelo(m.Assunto, vars), Corpo: preencherModelo(m.Corpo, vars)})
		return nil
	})
	if err != nil || out.SemEmail {
		return out, err
	}
	erroEnvio := envio.Enviar(ctx, msg)
	bg := context.WithoutCancel(ctx)
	if erroEnvio != nil {
		// a falha também entra no histórico de envios do lançamento
		if err := s.db.Tx(bg, func(tx pgx.Tx) error {
			return registrarEnvio(bg, tx, id, DocEnvioPix, out.Para, msg.Assunto, erroEnvio)
		}); err != nil {
			slog.ErrorContext(bg, "financeiro: não gravou a falha do envio do Pix no histórico", "lancamento", id, "erro", err)
		}
		return out, apperr.InvalidMsg("Não foi possível enviar o e-mail: " + erroEnvio.Error())
	}
	out.Enviado = true
	// o envio entra no histórico em transação própria: se falhar, o e-mail já saiu e a auditoria abaixo não é desfeita
	if err := s.db.Tx(bg, func(tx pgx.Tx) error { return registrarEnvio(bg, tx, id, DocEnvioPix, out.Para, msg.Assunto, nil) }); err != nil {
		slog.ErrorContext(bg, "financeiro: não gravou o envio do Pix no histórico", "lancamento", id, "erro", err)
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := audit.Log(ctx, tx, "lancamento", id, "pix_gerado", gerado); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "lancamento", id, "pix_enviado", map[string]any{"para": out.Para})
	})
	return out, err
}

// modeloPix é o modelo de e-mail "pix" da empresa (ou o padrão, enquanto ela não editar).
func modeloPix(ctx context.Context, tx pgx.Tx) (FinModeloEmail, error) {
	return modeloEmail(ctx, tx, "pix", assuntoPixPadrao, corpoPixPadrao)
}

// modeloEmail lê o modelo de e-mail da empresa (Pix, boleto...) ou devolve o padrão enquanto ela não editar.
func modeloEmail(ctx context.Context, tx pgx.Tx, modelo, assuntoPadrao, corpoPadrao string) (FinModeloEmail, error) {
	m := FinModeloEmail{Modelo: modelo, Assunto: assuntoPadrao, Corpo: corpoPadrao}
	lido, achou, err := modelosEmail.Ler(ctx, tx, modelo)
	if achou {
		m.Assunto, m.Corpo = lido.Assunto, lido.Corpo
	}
	return m, err
}
