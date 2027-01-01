package financeiro

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	mailer "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/pdfkit"
	"nitrous/api/internal/platform/texto"
)

// FIN-07: recibo e fatura do lançamento por e-mail. Os dados vêm de Documento (o mesmo que a tela de impressão, FIN-01); o PDF
// anexo é só a forma de levar esses dados no e-mail. Sai pelo envio da empresa (mailer.Preparar) e entra na aba «Envios».

type EnvioDocumentoInput struct {
	Para string `json:"para,omitempty" required:"false" maxLength:"200" doc:"E-mail do destinatário. Vazio: o e-mail do cliente (ou fornecedor) do lançamento"`
}

type EnvioDocumento struct {
	Enviado  bool   `json:"enviado"`
	Para     string `json:"para" sensivel:"contato"`
	SemEmail bool   `json:"sem_email" doc:"O envio de e-mail não está configurado neste ambiente"`
}

// EnviarDocumento manda o recibo (lançamento quitado) ou a fatura (só a receber) em PDF. Enviar ao cliente é uma ação: exige editar
// o lado do lançamento (quem só vê imprime). Sucesso e falha entram no histórico do lançamento.
func (s *Service) EnviarDocumento(ctx context.Context, tipo string, id uuid.UUID, modelo string, in EnvioDocumentoInput) (EnvioDocumento, error) {
	if err := exigir(ctx, tipo, "editar"); err != nil {
		return EnvioDocumento{}, err
	}
	// Documento confere a permissão de ver, o modelo, o status (recibo só de quitado, fatura só de receber) e devolve os dados da impressão
	doc, err := s.documento(ctx, tipo, id, modelo)
	if err != nil {
		return EnvioDocumento{}, err
	}
	var loja uuid.UUID
	var para string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var pessoa *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT pessoa_id, loja_id FROM lancamentos WHERE id = $1`, id).Scan(&pessoa, &loja); err != nil {
			return err
		}
		para, err = destinatarioEmail(ctx, tx, in.Para, pessoa, "Informe um e-mail válido (o cadastro não tem e-mail).")
		return err
	})
	if err != nil {
		return EnvioDocumento{}, err
	}
	return s.enviarDoLancamento(ctx, id, loja, doc.Modelo, para, func() (mailer.Msg, error) {
		pdf, err := documentoPDF(doc)
		if err != nil {
			return mailer.Msg{}, err
		}
		rotulo := rotuloDocumentoEnvio(doc.Modelo)
		return mailer.Msg{
			Assunto: fmt.Sprintf("%s nº %d - %s", rotulo, doc.Numero, doc.Empresa),
			Corpo: fmt.Sprintf("Olá, %s.\n\nSegue em anexo o(a) %s nº %d, no valor de R$ %s.\n\nAtenciosamente,\n%s",
				doc.ParteNome, strings.ToLower(rotulo), doc.Numero, br.Moeda(doc.ValorRecibo), doc.Empresa),
			Anexos: []mailer.Anexo{{Nome: fmt.Sprintf("%s-%d.pdf", doc.Modelo, doc.Numero), Tipo: "application/pdf", Dados: pdf}},
		}, nil
	})
}

// destinatarioEmail é o destino de um e-mail do lançamento: o digitado ou, sem ele, o do cadastro. `recusa` é a mensagem de quando
// nenhum dos dois serve.
func destinatarioEmail(ctx context.Context, tx pgx.Tx, digitado string, pessoa *uuid.UUID, recusa string) (string, error) {
	para := destinoDigitado(digitado)
	if para == "" && pessoa != nil {
		if err := tx.QueryRow(ctx, `SELECT coalesce(email,'') FROM pessoas WHERE id = $1`, *pessoa).Scan(&para); err != nil {
			return "", err
		}
	}
	para, ok := texto.EnderecoEmail(para)
	if !ok {
		return "", apperr.Invalid(map[string]string{"para": recusa})
	}
	return para, nil
}

// enviarDoLancamento é o envio em comum dos e-mails do lançamento (recibo, fatura, link de pagamento): teto, envio da empresa, logo
// e o registro em «Envios», com o sucesso ou a falha. O chamador já fez as recusas dele; `montar` só roda se houver como enviar.
func (s *Service) enviarDoLancamento(ctx context.Context, id, loja uuid.UUID, documento, para string, montar func() (mailer.Msg, error)) (EnvioDocumento, error) {
	// o teto conta só depois de todas as recusas, inclusive a do destinatário: pedido recusado não gasta envio (SEG-52, SEG-53)
	if err := s.limitarEnvio(ctx, id); err != nil {
		return EnvioDocumento{}, err
	}
	// configuração de e-mail resolvida antes da transação e envio fora dela (SMTP lento não segura conexão do banco)
	envio, err := mailer.Preparar(ctx, s.mail)
	if err != nil {
		return EnvioDocumento{}, err
	}
	out := EnvioDocumento{SemEmail: envio == nil || !envio.Ativo(), Para: para}
	if out.SemEmail {
		return out, nil
	}
	msg, err := montar()
	if err != nil {
		return out, err
	}
	msg.Para = para
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		msg = cadastros.EmailComLogo(ctx, tx, s.arquivos, loja, msg)
		return nil
	}); err != nil {
		return out, err
	}
	erroEnvio := envio.Enviar(ctx, msg)
	// o registro vai em transação própria: o e-mail já saiu (ou falhou) e isso não pode ser desfeito pelo registro
	bg := context.WithoutCancel(ctx)
	if err := s.db.Tx(bg, func(tx pgx.Tx) error { return registrarEnvio(bg, tx, id, documento, para, msg.Assunto, erroEnvio) }); err != nil {
		slog.ErrorContext(bg, "financeiro: não gravou o envio no histórico", "lancamento", id, "documento", documento, "erro", err)
	}
	if erroEnvio != nil {
		return out, apperr.InvalidMsg("Não foi possível enviar o e-mail: " + erroEnvio.Error())
	}
	out.Enviado = true
	return out, nil
}

func rotuloDocumentoEnvio(modelo string) string {
	if modelo == DocFatura {
		return "Fatura"
	}
	return "Recibo"
}

// documentoPDF desenha o recibo ou a fatura em uma folha A4 a partir dos mesmos dados da impressão.
func documentoPDF(d DocumentoLancamento) ([]byte, error) {
	f := pdfkit.NovaFolha(18)
	linha, par := f.Linha, f.Par
	linha("B", 11, 6, d.Empresa)
	if d.LojaCNPJ != "" {
		linha("", 9, 5, d.LojaNome+"  -  "+br.FormatDoc(d.LojaCNPJ))
	}
	f.P.Ln(4)
	linha("B", 18, 9, fmt.Sprintf("%s nº %d", rotuloDocumentoEnvio(d.Modelo), d.Numero))
	f.P.Ln(3)
	par("Cliente/Fornecedor", d.ParteNome)
	if d.ParteDocumento != "" {
		par("Documento", br.FormatDoc(d.ParteDocumento))
	}
	par("Descrição", d.Descricao)
	if d.Parcelas > 1 {
		par("Parcela", fmt.Sprintf("%d/%d", d.Parcela, d.Parcelas))
	}
	par("Vencimento", br.DataBR(d.Vencimento))
	if d.Modelo == DocRecibo {
		par("Valor recebido/pago", "R$ "+br.Moeda(d.ValorRecibo))
		par("Por extenso", d.ValorExtenso)
		par("Data da quitação", br.DataBR(d.DataQuitacao))
		f.P.Ln(3)
		linha("B", 11, 7, "Baixas")
		for _, b := range d.Baixas {
			linha("", 10, 6, fmt.Sprintf("%s  -  R$ %s  -  %s  -  %s", br.DataBR(b.Data), br.Moeda(b.Valor), b.FormaNome, b.ContaNome))
		}
	} else {
		par("Total", "R$ "+br.Moeda(d.ValorRecibo))
		par("Já pago", "R$ "+br.Moeda(d.ValorPago))
		par("Saldo", "R$ "+br.Moeda(d.Saldo))
		if len(d.ParcelasGrupo) > 1 {
			f.P.Ln(3)
			linha("B", 11, 7, "Parcelas")
			for _, x := range d.ParcelasGrupo {
				linha("", 10, 6, fmt.Sprintf("%d/%d  -  %s  -  R$ %s", x.Parcela, d.Parcelas, br.DataBR(x.Vencimento), br.Moeda(x.Valor)))
			}
		}
		if d.TextoPadrao != "" {
			f.P.Ln(3)
			linha("", 10, 5, d.TextoPadrao)
		}
	}
	if d.Observacao != "" {
		f.P.Ln(3)
		par("Observação", d.Observacao)
	}
	f.P.Ln(6)
	linha("", 8, 5, "Emitido em "+br.DataBR(d.EmitidoEm))
	return f.Bytes()
}

// destinoDigitado é o destino de um envio como veio da tela. A máscara que a tela devolve a quem não vê o contato (PERM-17) vale como
// vazio: o envio vai para o contato do cadastro.
func destinoDigitado(v string) string {
	if acesso.Mascarado(v) {
		return ""
	}
	return strings.TrimSpace(v)
}
