package getnet

import (
	"fmt"
	"strings"

	"nitrous/api/internal/adquirentes"
)

// Auxiliares da leitura do Extrato Eletrônico da Getnet (layout V10, 400 posições). INI e FIM são as posições do manual (base 1,
// inclusivas). Os valores têm 12 dígitos; o manual de layout só diz «12 N» e dá as casas decimais só para a taxa mensal (4 inteiros e
// 7 decimais), então o Nitrous trata os valores como centavos (duas casas implícitas), como os demais extratos de posição fixa. Esta é
// a primeira coisa a conferir com um arquivo real (PENDENCIAS.md).

var (
	campo    = adquirentes.Campo
	semZeros = adquirentes.SemZeros
	ultimos4 = adquirentes.Ultimos4
)

type leitor = adquirentes.Leitor

// chaveCV é a chave da venda (comprovante de venda): estabelecimento, data da transação e NSU do adquirente.
func chaveCV(est, dataDMA, nsu string) string {
	if semZeros(nsu) == "" || len(dataDMA) != 8 {
		return ""
	}
	return semZeros(est) + "-" + dataDMA + "-" + semZeros(nsu)
}

// grupoRV é a chave do resumo de vendas: estabelecimento e número do RV.
func grupoRV(est, rv string) string {
	if semZeros(rv) == "" {
		return ""
	}
	return semZeros(est) + "-" + semZeros(rv)
}

// chaveDeposito identifica o depósito de um dia numa conta: centralizador, data e domicílio bancário.
func chaveDeposito(prefixo, cent, dataDMA, banco, agencia, conta string) string {
	return prefixo + semZeros(cent) + "-" + dataDMA + "-" + semZeros(banco) + "-" + semZeros(agencia) + "-" + semZeros(conta)
}

// Tabela 1 (código de produtos): modalidade e bandeira. O que não é cartão (título, convênio, cupom…) fica como «outro».
var produtos = map[string]struct{ metodo, bandeira string }{
	"SM": {adquirentes.Credito, "Mastercard"}, "SV": {adquirentes.Credito, "Visa"}, "EC": {adquirentes.Credito, "Elo"},
	"AC": {adquirentes.Credito, "Amex"}, "HC": {adquirentes.Credito, "Hipercard"}, "BM": {adquirentes.Credito, "Mastercard"},
	"BV": {adquirentes.Credito, "Visa"}, "PR": {adquirentes.Credito, ""},
	"CM": {adquirentes.Credito, "Mastercard"}, "CV": {adquirentes.Credito, "Visa"}, "CL": {adquirentes.Credito, "Elo"},
	"CA": {adquirentes.Credito, "Amex"}, "CH": {adquirentes.Credito, "Hipercard"},
	"SR": {adquirentes.Debito, "Maestro"}, "SE": {adquirentes.Debito, "Visa Electron"}, "ED": {adquirentes.Debito, "Elo"},
	"PV": {adquirentes.Debito, "Visa Electron"}, "PM": {adquirentes.Debito, "Maestro"}, "PE": {adquirentes.Debito, "Elo"},
}

func produto(cod string) (metodo, bandeira string) {
	if p, ok := produtos[strings.ToUpper(strings.TrimSpace(cod))]; ok {
		return p.metodo, p.bandeira
	}
	return adquirentes.Outro, ""
}

// Tabela 2 (tipos de ajuste): só os que o Nitrous concilia com uma venda. Aluguel de POS, recargas e demais são tarifas e serviços.
func tipoEvento(motivo string) string {
	switch adquirentes.Inteiro(motivo) {
	case 3, 12: // cancelamento, cancelamento com motivo de estorno
		return adquirentes.EvCancelamento
	case 4:
		return adquirentes.EvChargeback
	case 16:
		return adquirentes.EvChargebackReemb
	}
	return ""
}

// credito diz se o status (indicador de tipo de pagamento, seq. 20) é dinheiro que entrou na conta do lojista: PG (normal) e AC
// (antecipação). PR e RA recompõem agenda sem vendas; PD e CI são pendência; CS, GV e CF vão para um terceiro (cessão, gravame).
func liquidado(status string) bool { return status == "PG" || status == "AC" }

// moeda confere que o registro é em reais (986); vazio vale reais.
func emReais(m string) bool { return m == "" || m == "986" }

func curto(reg string) error {
	return fmt.Errorf("registro %s incompleto: o arquivo foi cortado ou não é o layout V10 de 400 posições", reg)
}
