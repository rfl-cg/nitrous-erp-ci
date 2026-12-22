// Package stone é o adaptador da Stone (CON-01) para a conciliação de cartões: lê o arquivo de conciliação (XML, layouts 2.2, 2.4 e
// 2.5) e fala com a API de conciliação v2 (cliente.go). Fontes oficiais (conferidas em 02/12/2026):
//   - Formato do arquivo: https://conciliacao.stone.com.br/docs/formato-do-arquivo
//   - Layouts e nós: https://conciliacao.stone.com.br/reference/nossos-layouts (e o índice https://conciliacao.stone.com.br/llms.txt)
//   - Tabelas: BrandId https://conciliacao.stone.com.br/reference/brandid, AccountType .../accounttype, WalletTypeId .../wallettypeid,
//     FeeType .../feetype, EventType .../type
//   - API do lojista (chave do Portal, Basic): https://conciliacao.stone.com.br/reference/overview-da-api-cliente-stone
//   - API v2: https://conciliacao.stone.com.br/reference/novo-extrato-agenda-stone
//
// O modelo da Stone é a «agenda»: a venda aparece no dia da captura (FinancialTransactions, com a previsão de cada parcela) e de novo
// no dia em que cada parcela é paga (FinancialTransactionsAccounts, com a data real, a taxa e a antecipação); o depósito é o
// Payments. Quem grava (financeiro/cartoes.go) junta as partes pelo AcquirerTransactionKey (NSU).
package stone

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
)

// ID é o da adquirente no registro e no catálogo da Central.
const ID = "stone"

// Adaptador implementa adquirentes.Adquirente para a Stone.
type Adaptador struct{}

var _ adquirentes.Adquirente = Adaptador{}

func (Adaptador) ID() string   { return ID }
func (Adaptador) Nome() string { return "Stone" }

// RotuloCodigo é o nome do código do estabelecimento na Stone.
func (Adaptador) RotuloCodigo() string { return "StoneCode" }

var bandeiras = map[string]string{"1": "Visa", "2": "Mastercard", "3": "Amex", "4": "Cabal", "5": "UnionPay", "9": "Hipercard", "171": "Elo"}

// carteiras são os arranjos (WalletTypeId) da tabela oficial.
var carteiras = map[int]string{1: "Movimentos não transacionais", 2: "Visa Débito", 3: "Visa Crédito", 4: "Visa Antecipação", 5: "Mastercard Débito", 6: "Mastercard Crédito",
	7: "Mastercard Antecipação", 8: "Hiper Débito", 9: "Hiper Crédito", 10: "Hiper Antecipação", 11: "Elo Débito", 12: "Elo Crédito", 13: "Elo Antecipação",
	14: "American Express Débito", 15: "American Express Crédito", 16: "American Express Antecipação", 17: "Boleto", 20: "Cabal Débito", 21: "Cabal Crédito",
	22: "Cabal Antecipação", 23: "UnionPay Débito", 24: "UnionPay Crédito", 25: "UnionPay Antecipação", 26: "Visa Débito Antecipação", 27: "Master Débito Antecipação",
	28: "Elo Débito Antecipação", 29: "Cabal Débito Antecipação", 30: "UnionPay Débito Antecipação", 31: "Elo Voucher Crédito", 32: "Elo Voucher Antecipação",
	33: "Master Voucher Crédito", 34: "Master Voucher Antecipação", 35: "Visa Voucher Crédito", 36: "Visa Voucher Antecipação"}

func metodoDe(accountType, paymentMethod string) string {
	switch strings.TrimSpace(accountType) {
	case "1", "3":
		return adquirentes.Debito
	case "2", "4":
		return adquirentes.Credito
	case "5":
		return adquirentes.Voucher
	case "10":
		return adquirentes.Boleto
	}
	switch strings.ToLower(strings.TrimSpace(paymentMethod)) {
	case "pix":
		return adquirentes.Pix
	case "boleto":
		return adquirentes.Boleto
	}
	return ""
}

var dec = num.DecOuZero

func temValor(s string) bool { return strings.TrimSpace(s) != "" }

// data lê aaaammdd; dataHora lê aaaammddHHmmss (hora de Brasília). Vazio ou inválido = zero.
func data(s string) time.Time {
	s = strings.TrimSpace(s)
	if len(s) < 8 {
		return time.Time{}
	}
	t, err := time.ParseInLocation("20060102", s[:8], br.Local())
	if err != nil {
		return time.Time{}
	}
	return t
}

func dataHora(s string) time.Time {
	s = strings.TrimSpace(s)
	if len(s) >= 14 {
		if t, err := time.ParseInLocation("20060102150405", s[:14], br.Local()); err == nil {
			return t
		}
	}
	return data(s)
}

var errNaoStone = errors.New("o arquivo não é um arquivo de conciliação da Stone (XML com o nó Conciliation)")

// Ler interpreta o arquivo de conciliação (XML, opcionalmente em gzip).
func (Adaptador) Ler(nome string, conteudo []byte) (*adquirentes.Arquivo, error) {
	b, err := adquirentes.Descompactar(conteudo)
	if err != nil {
		return nil, err
	}
	b = texto.SemBOMBytes(bytes.TrimSpace(b))
	if len(b) == 0 || b[0] != '<' {
		return nil, errNaoStone
	}
	var c conciliacao
	xd := xml.NewDecoder(bytes.NewReader(b))
	xd.CharsetReader = func(charset string, in io.Reader) (io.Reader, error) {
		if strings.Contains(strings.ToLower(charset), "8859") || strings.Contains(strings.ToLower(charset), "1252") {
			raw, err := io.ReadAll(in)
			if err != nil {
				return nil, err
			}
			return strings.NewReader(texto.DeLatin1(raw, false)), nil
		}
		return in, nil
	}
	if err := xd.Decode(&c); err != nil {
		return nil, errNaoStone
	}
	if c.Header.ReferenceDate == "" && c.Header.GenerationDateTime == "" {
		return nil, errors.New("o arquivo da Stone não tem o cabeçalho (Header)")
	}
	out := &adquirentes.Arquivo{Adquirente: ID, Codigo: c.Header.StoneCode, Layout: c.Header.LayoutVersion, DataReferencia: data(c.Header.ReferenceDate)}
	if out.Codigo == "" {
		out.Codigo = c.Header.PaymentProfileID
	}
	if out.DataReferencia.IsZero() {
		out.DataReferencia = dataHora(c.Header.GenerationDateTime)
	}
	indice := adquirentes.NovoIndice()
	juntar := indice.Juntar
	for _, t := range c.Transacoes {
		juntar(converter(t, true))
	}
	for _, t := range c.Contas {
		juntar(converter(t, false))
	}
	out.Transacoes = indice.Itens
	for _, p := range c.Pagamentos {
		valor := dec(p.TotalAmount)
		if valor.IsZero() {
			continue
		}
		chave := strings.TrimSpace(p.ID)
		if chave == "" {
			chave = fmt.Sprintf("%s-%d-%s", out.DataReferencia.Format("20060102"), p.WalletTypeID, valor.StringFixed(2))
		}
		cart := carteiras[p.WalletTypeID]
		if cart == "" && p.WalletTypeID != 0 {
			cart = "Arranjo " + strconv.Itoa(p.WalletTypeID)
		}
		out.Pagamentos = append(out.Pagamentos, adquirentes.Pagamento{Chave: chave, Data: out.DataReferencia, Valor: valor, Carteira: cart,
			Banco: p.FavoredBankAccount.Ispb, Agencia: p.FavoredBankAccount.BankBranch, Conta: p.FavoredBankAccount.BankAccountNumber})
	}
	return out, nil
}

// converter transforma um nó Transaction. Na seção de contas (liquidação) o nó só traz o NSU, as parcelas pagas e eventos.
func converter(t transacao, captura bool) adquirentes.Transacao {
	r := adquirentes.Transacao{Chave: strings.TrimSpace(t.AcquirerTransactionKey), RefExterna: strings.TrimSpace(t.ExternalOrderID)}
	if r.RefExterna == "" {
		r.RefExterna = strings.TrimSpace(t.InitiatorTransactionKey)
	}
	r.Capturada = captura && (t.Events.Captures > 0 || temValor(t.CapturedAmount))
	r.CapturadaEm = dataHora(t.CaptureLocalDateTime)
	r.Metodo = metodoDe(t.AccountType, t.PaymentMethod)
	r.Bandeira = bandeiras[strings.TrimSpace(t.BrandID)]
	if r.Bandeira == "" && strings.TrimSpace(t.BrandID) != "" {
		r.Bandeira = "Bandeira " + strings.TrimSpace(t.BrandID)
	}
	r.Autorizacao = strings.TrimSpace(t.IssuerAuthorizationCode)
	r.Cartao = strings.TrimSpace(t.CardNumber)
	r.NumParcelas = t.NumberOfInstallments
	r.Bruto, r.Cancelado = dec(t.CapturedAmount), dec(t.CanceledAmount)
	r.Terminal = strings.TrimSpace(t.Poi.SerialNumber)
	for _, p := range t.Parcelas {
		x := adquirentes.Parcela{Numero: p.InstallmentNumber, Bruto: dec(p.GrossAmount), Liquido: dec(p.NetAmount), Previsao: data(p.PrevisionPaymentDate), PagoEm: data(p.PaymentDate)}
		if x.Numero <= 0 {
			x.Numero = 1
		}
		x.PagamentoChave = strings.TrimSpace(p.PaymentKey)
		if x.PagamentoChave == "" {
			x.PagamentoChave = strings.TrimSpace(p.PaymentID)
		}
		if o := p.AdvancedReceivableOriginalPaymentDate; temValor(o) {
			x.OriginalEm, x.Antecipada = data(o), true
		}
		x.TaxaAntecipacao = dec(p.AdvanceRateAmount)
		if x.TaxaAntecipacao.IsPositive() {
			x.Antecipada = true
		}
		switch {
		case temValor(p.SaleFee): // FeeType 2: taxa única (antecipação + MDR)
			x.TaxaMDR, x.TaxaUnica, x.TaxaAntecipacao = dec(p.SaleFee), true, decimal.Zero
		case temValor(p.MdrAmount):
			x.TaxaMDR = dec(p.MdrAmount)
		default:
			if d := x.Bruto.Sub(x.Liquido).Sub(x.TaxaAntecipacao); d.IsPositive() && !x.Liquido.IsZero() {
				x.TaxaMDR = d
			}
		}
		r.Parcelas = append(r.Parcelas, x)
	}
	for _, c := range t.Cancelamentos {
		ev := adquirentes.Evento{Tipo: adquirentes.EvCancelamento, Chave: strings.TrimSpace(c.OperationKey), Parcela: c.InstallmentNumber, Valor: dec(c.ReturnedAmount),
			Data: dataHora(c.CancellationDateTime), Motivo: strings.TrimSpace(c.CancellationReason), Cobrado: dec(c.Billing.ChargedAmount)}
		ev.Cobranca = data(c.Billing.PrevisionChargeDate)
		if ev.Cobranca.IsZero() {
			ev.Cobranca = data(c.Billing.ChargeDate)
		}
		if ev.Chave == "" {
			ev.Chave = fmt.Sprintf("canc-%s-%d-%s", ev.Data.Format("20060102150405"), ev.Parcela, ev.Valor.StringFixed(2))
		}
		r.Eventos = append(r.Eventos, ev)
	}
	for _, c := range t.Chargebacks {
		r.Eventos = append(r.Eventos, eventoChargeback(adquirentes.EvChargeback, "cb", c))
	}
	for _, c := range t.Reembolsos {
		r.Eventos = append(r.Eventos, eventoChargeback(adquirentes.EvChargebackReemb, "cbr", c))
	}
	return r
}

func eventoChargeback(tipo, pre string, c chargeback) adquirentes.Evento {
	return adquirentes.Evento{Tipo: tipo, Chave: fmt.Sprintf("%s-%d-%d", pre, c.Cycle, c.InstallmentNumber), Parcela: c.InstallmentNumber, Valor: dec(c.Amount),
		Data: data(c.Date), Cobranca: data(c.ChargeDate), Motivo: strings.TrimSpace(c.ReasonCode)}
}
