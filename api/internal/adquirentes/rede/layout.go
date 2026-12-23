package rede

import (
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes"
)

// Leitura do Extrato Eletrônico da Rede (EEVC, EEVD e EEFI). INI e FIM são as posições dos manuais (base 1, inclusivas); no EEVD os
// campos são separados por vírgula e valem as colunas. Os valores são 9(13)V99: 15 dígitos, duas casas implícitas, sem sinal.

var campo = adquirentes.Campo

// leitor é o leitor comum dos adaptadores (adquirentes.Leitor); aqui só os atalhos.
type leitor = adquirentes.Leitor

var semZeros = adquirentes.SemZeros

// grupoRV é a chave do resumo de vendas: ponto de venda e número do RV.
func grupoRV(pv, rv string) string {
	if semZeros(rv) == "" {
		return ""
	}
	return semZeros(pv) + "-" + semZeros(rv)
}

// chaveCV é a chave da venda (comprovante de venda): ponto de venda, data e NSU. Venda manual (NSU zerado) não tem chave.
func chaveCV(pv, dataDMA, nsu string) string {
	if semZeros(nsu) == "" || len(dataDMA) != 8 {
		return ""
	}
	return semZeros(pv) + "-" + dataDMA + "-" + semZeros(nsu)
}

// chavePagamento identifica o depósito de um dia numa conta: ponto de venda creditado, data e domicílio bancário.
func chavePagamento(prefixo, pv, dataDMA, banco, agencia, conta string) string {
	return prefixo + semZeros(pv) + "-" + dataDMA + "-" + semZeros(banco) + "-" + semZeros(agencia) + "-" + semZeros(conta)
}

var ultimos4 = adquirentes.Ultimos4

// taxaDe é o que a Rede reteve: bruto menos líquido, nunca negativo.
func taxaDe(bruto, liquido decimal.Decimal) decimal.Decimal {
	t := bruto.Sub(liquido)
	if t.IsNegative() {
		return decimal.Zero
	}
	return t
}

// Tabela I do EEVC: bandeira do crédito.
var bandeirasCredito = map[string]string{"1": "Mastercard", "2": "Diners", "3": "Visa", "4": "Cabal", "5": "Hipercard", "6": "Sorocred", "7": "CUP", "8": "Credsystem",
	"9": "Sicredi", "A": "Avista", "B": "Banescard", "E": "Elo", "J": "JCB", "X": "Amex", "Z": "Credz"}

// Bandeira do débito (EEVD): os códigos 1 e 3 são Maestro e Visa Electron, não os do crédito.
var bandeirasDebito = map[string]string{"1": "Maestro", "3": "Visa Electron", "4": "Cabal", "9": "Sicredi", "A": "Avista", "B": "Banescard", "E": "Elo", "X": "Amex"}

func nomeBandeira(tab map[string]string, cod string) string {
	cod = strings.ToUpper(strings.TrimSpace(cod))
	if n, ok := tab[cod]; ok {
		return n
	}
	if cod == "" || cod == "0" {
		return ""
	}
	return "Bandeira " + cod
}

// Tabela II do EEFI: status do crédito em que o dinheiro foi (ou está sendo) creditado. Pendente, suspenso, penhorado e retido não.
func creditoPago(status string) bool {
	switch status {
	case "00", "06", "07", "08": // CV OK, baixada, trânsito em fita, baixa automática
		return true
	}
	return false
}

// Tabela III (ajustes) do EEFI e do EEVD: só os motivos que o Nitrous concilia com uma venda. Os demais são tarifas e serviços.
// Motivos ambíguos na tabela (9, «CANCEL/CHBK MAESTRO») ficam de fora.
func tipoEvento(motivo string) string {
	switch adquirentes.Inteiro(motivo) {
	case 8, 18, 21, 32: // cancelamento de vendas (Hipercard, geral, Maestro, débito)
		return adquirentes.EvCancelamento
	case 10, 15, 22, 23, 39: // cancelamento por disputa, chargeback de chip, contestação de venda
		return adquirentes.EvChargeback
	case 52: // reversão de débito de chargeback
		return adquirentes.EvChargebackReemb
	}
	return ""
}
