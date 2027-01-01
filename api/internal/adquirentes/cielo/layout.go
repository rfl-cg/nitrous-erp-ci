package cielo

import (
	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/platform/br"
)

// Leitura de posição fixa do Extrato Eletrônico da Cielo (versão 15). INI e FIM são as posições do manual (base 1, inclusivas).
// Fonte: Cielo EDI, Manual de Integração – Versão 15 (registros 0, D, E e 9 e as tabelas I a V), ver o pacote cielo.

var campo = adquirentes.Campo

// valor lê o campo de sinal (posição sinal) e 13 dígitos com duas casas sem separador (ex.: «+0000000012345» = 123,45). Devolve o
// valor com o sinal; quem só quer a grandeza usa Abs.
func valor(l string, sinal, ini, fim int) decimal.Decimal {
	d := campo(l, ini, fim)
	if !br.SoDigitos(d) {
		return decimal.Zero
	}
	v, err := decimal.NewFromString(d)
	if err != nil {
		return decimal.Zero
	}
	v = v.Shift(-2)
	if campo(l, sinal, sinal) == "-" {
		v = v.Neg()
	}
	return v
}

// Datas e horas: as leituras são as comuns do pacote adquirentes (DDMMAAAA nos registros D e E, AAAAMMDD no cabeçalho).
var (
	dataAMD  = adquirentes.DataAMD
	dataDMA  = adquirentes.DataDMA
	dataHora = adquirentes.DataHora
)

// Tabela III: códigos de bandeira.
var bandeiras = map[string]string{"001": "Visa", "002": "Mastercard", "003": "Amex", "006": "Sorocred", "007": "Elo", "009": "Diners", "011": "Agiplan", "015": "Banescard",
	"023": "Cabal", "029": "Credsystem", "035": "Explanada", "040": "Hipercard", "060": "JCB", "064": "Credz", "072": "Hiper", "075": "Ourocard", "888": "Pix"}

func nomeBandeira(cod string) string {
	if n, ok := bandeiras[cod]; ok {
		return n
	}
	if br.SoZeros(cod) {
		return ""
	}
	return "Bandeira " + cod
}

// Tabela II: tipos de lançamento que o Nitrous concilia.
const (
	lancDebito     = "01"
	lancCredito    = "02"
	lancParcelado  = "03"
	lancCancela    = "06"
	lancRevCancela = "07"
	lancChargeback = "08"
	lancRevCharge  = "09"
	lancAntecipado = "98" // «Créditos de antecipação»
)

// Tabela IV: status de pagamento em que o dinheiro já caiu.
func pago(status string) bool {
	switch status {
	case "04", "05", "11": // pago, pago sem confirmação, pagamento manual
		return true
	}
	return false
}

// Tabela V: produtos de voucher (alimentação, refeição…); o resto segue o tipo de transação.
var voucher = map[string]bool{"045": true, "046": true, "058": true, "059": true, "065": true, "066": true, "069": true, "202": true, "203": true, "204": true, "205": true, "206": true, "207": true}

// metodoDe usa o tipo de transação da venda (001 débito, 002 crédito, 003 parcelado) e, sem ele, o tipo de lançamento.
func metodoDe(lanc, tipoTransacao, produto string) string {
	if voucher[produto] {
		return adquirentes.Voucher
	}
	switch tipoTransacao {
	case "001":
		return adquirentes.Debito
	case "002", "003":
		return adquirentes.Credito
	}
	switch lanc {
	case lancDebito:
		return adquirentes.Debito
	case lancCredito, lancParcelado:
		return adquirentes.Credito
	}
	return ""
}
