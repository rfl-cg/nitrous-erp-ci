package pagseguro

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
)

// s lê o campo como texto sem espaços (número, texto ou nulo).
func s(m map[string]any, k string) string {
	switch v := m[k].(type) {
	case string:
		return strings.TrimSpace(v)
	case json.Number:
		return v.String()
	case bool:
		if v {
			return "true"
		}
	}
	return ""
}

func dec(m map[string]any, k string) decimal.Decimal { return num.DecOuZero(s(m, k)).Abs() }

// data lê AAAA-MM-DD (como a API devolve) ou AAAAMMDD (como a especificação descreve), no horário de Brasília.
func data(v string) time.Time {
	if len(v) == 8 {
		return adquirentes.DataAMD(v)
	}
	if len(v) >= 10 {
		if t, ok := br.DataISOEm(v[:10], br.Local()); ok && t.Year() >= 2000 {
			return t
		}
	}
	return time.Time{}
}

func dataHora(d, h string) time.Time {
	t := data(d)
	if t.IsZero() {
		return t
	}
	if x, err := time.ParseInLocation("2006-01-02 15:04:05", d[:10]+" "+h, br.Local()); err == nil {
		return x
	}
	return t
}

// Tabela «Meio de Pagamento»: os de cartão. Pix (11), boleto (02), saldo, voucher e débito online ficam de fora.
func metodoDe(meio string) string {
	switch meio {
	case "3", "03", "12", "14", "16":
		return adquirentes.Credito
	case "8", "08", "13", "15", "17":
		return adquirentes.Debito
	}
	return ""
}

var bandeiras = map[string]string{"VISA": "Visa", "MASTERCARD": "Mastercard", "ELO": "Elo", "AMEX": "Amex", "HIPERCARD": "Hipercard", "DINERS": "Diners", "CABAL": "Cabal", "SOROCRED": "Sorocred", "JCB": "JCB"}

func nomeBandeira(v string) string {
	v = strings.ToUpper(strings.TrimSpace(v))
	if n, ok := bandeiras[v]; ok {
		return n
	}
	if v == "" {
		return ""
	}
	return texto.Capitalizar(strings.ToLower(v))
}

// nomeArranjo transforma «CREDIT_VISA» em «Visa Crédito».
func nomeArranjo(a string) string {
	a = strings.ToUpper(strings.TrimSpace(a))
	for pre, suf := range map[string]string{"CREDIT_": " Crédito", "DEBIT_": " Débito"} {
		if strings.HasPrefix(a, pre) {
			return nomeBandeira(strings.TrimPrefix(a, pre)) + suf
		}
	}
	return nomeBandeira(a)
}

func min0(d decimal.Decimal) decimal.Decimal {
	if d.IsNegative() {
		return decimal.Zero
	}
	return d
}

var errCortado = errors.New("registro do PagBank incompleto: o arquivo foi cortado ou não é da versão 3.01 do extrato")

// lerMovimento converte um registro transacional ou financeiro: a venda (evento 1), o cancelamento, o chargeback, a taxa descontada e,
// no financeiro, o saque do saldo (evento 04). Devolve a data do movimento para a data de referência do arquivo.
func lerMovimento(m map[string]any, financeiro bool) ([]adquirentes.Transacao, *adquirentes.Pagamento, time.Time, error) {
	evento := strings.TrimLeft(s(m, "tipo_evento"), "0")
	dia := data(s(m, "data_venda_ajuste"))
	if financeiro {
		if d := data(s(m, "data_movimentacao")); !d.IsZero() {
			dia = d
		}
	}
	if evento == "4" && financeiro { // saque para outro banco: o depósito que aparece no extrato do banco
		v := dec(m, "valor_parcela")
		if v.IsZero() {
			v = dec(m, "valor_total_transacao")
		}
		if dia.IsZero() || s(m, "movimento_api_codigo") == "" {
			return nil, nil, dia, errCortado
		}
		if !v.IsPositive() {
			return nil, nil, dia, nil
		}
		return nil, &adquirentes.Pagamento{Chave: s(m, "movimento_api_codigo"), Data: dia, Valor: v, Carteira: "Saque do saldo",
			Banco: s(m, "cod_banco"), Agencia: s(m, "banco_agencia"), Conta: s(m, "conta_banco")}, dia, nil
	}
	metodo := metodoDe(s(m, "meio_pagamento"))
	if metodo == "" || s(m, "tipo_transacao") != "" && strings.TrimLeft(s(m, "tipo_transacao"), "0") != "1" {
		return nil, nil, time.Time{}, nil // não é venda de cartão do próprio vendedor (Pix, boleto, split secundário, ajustes de conta)
	}
	chave := s(m, "codigo_transacao")
	switch evento {
	case "1", "5", "6", "26", "35":
	default:
		return nil, nil, time.Time{}, nil // custódia, disputa, empréstimo, saldo…: sem efeito na conciliação
	}
	if chave == "" || dia.IsZero() {
		return nil, nil, dia, errCortado
	}
	if evento != "1" {
		return eventoDe(m, evento, chave, metodo, dia, financeiro), nil, dia, nil
	}
	t, err := venda(m, chave, metodo, financeiro)
	if err != nil {
		return nil, nil, dia, err
	}
	return []adquirentes.Transacao{t}, nil, dia, nil
}

func eventoDe(m map[string]any, evento, chave, metodo string, dia time.Time, financeiro bool) []adquirentes.Transacao {
	valor := dec(m, "valor_total_transacao")
	if valor.IsZero() {
		valor = dec(m, "valor_original_transacao")
	}
	ev := adquirentes.Evento{Data: dia, Valor: valor}
	if financeiro {
		ev.Cobranca = data(s(m, "data_movimentacao"))
	}
	// A chave não leva o código do lançamento da API (o mesmo fato pode vir nos dois extratos e vale uma vez só), mas leva a hora do
	// evento e a UR: dois cancelamentos parciais do mesmo valor no mesmo dia são fatos diferentes.
	id := fmt.Sprintf("%s-%s-%s-%s-%s", evento, dia.Format("20060102"), s(m, "hora_venda_ajuste"), s(m, "codigo_ur"), valor.StringFixed(2))
	switch evento {
	case "6":
		ev.Tipo = adquirentes.EvCancelamento
	case "5":
		ev.Tipo = adquirentes.EvChargeback
	case "35":
		ev.Tipo = adquirentes.EvChargebackReemb
	case "26": // taxa descontada por cancelamento: não cancela nada, só é cobrada do repasse
		ev.Tipo, ev.Valor = adquirentes.EvCancelamento, decimal.Zero
		ev.Cobrado = dec(m, "valor_parcela")
		if ev.Cobrado.IsZero() {
			ev.Cobrado = dec(m, "taxa_intermediacao")
		}
	}
	ev.Chave = id
	return []adquirentes.Transacao{{Chave: chave, Metodo: metodo, Eventos: []adquirentes.Evento{ev}}}
}

// venda converte uma linha de venda (transacional) ou de pagamento (financeiro) de um cartão.
func venda(m map[string]any, chave, metodo string, financeiro bool) (adquirentes.Transacao, error) {
	qtd := adquirentes.Inteiro(s(m, "quantidade_parcelas"))
	if qtd < 1 {
		qtd = 1 // débito à vista vem com 00
	}
	if qtd > 99 {
		return adquirentes.Transacao{}, errCortado
	}
	original := dec(m, "valor_original_transacao")
	if original.IsZero() {
		original = dec(m, "valor_total_transacao")
	}
	if !original.IsPositive() {
		return adquirentes.Transacao{}, errCortado
	}
	t := adquirentes.Transacao{Chave: chave, RefExterna: s(m, "codigo_venda"), Capturada: true, Metodo: metodo, Bandeira: nomeBandeira(s(m, "instituicao_financeira")),
		Autorizacao: s(m, "codigo_autorizacao"), Cartao: adquirentes.Ultimos4(s(m, "cartao_holder")), NumParcelas: qtd, Bruto: original, Terminal: s(m, "numero_serie_leitor"),
		CapturadaEm: dataHora(s(m, "data_inicial_transacao"), s(m, "hora_inicial_transacao"))}
	prazo, plano := s(m, "pagamento_prazo"), adquirentes.Inteiro(s(m, "plano"))
	previsao := data(s(m, "data_prevista_pagamento"))
	var pago time.Time
	if financeiro {
		if pago = data(s(m, "data_movimentacao")); pago.IsZero() {
			return t, errCortado
		}
		if previsao.IsZero() {
			previsao = pago
		}
	} else if previsao.IsZero() {
		return t, errCortado
	}
	antecipada := prazo == "A"
	liquido := dec(m, "valor_parcela")
	antec := decimal.Zero
	if antecipada {
		antec = dec(m, "taxa_antecipacao")
		if v := dec(m, "valor_liquido_antecipacao"); v.IsPositive() {
			liquido = v
		} else {
			liquido = min0(liquido.Sub(antec))
		}
	}
	if !liquido.IsPositive() {
		return t, errCortado
	}
	porLinha := (prazo == "M" || antecipada) && plano == qtd && qtd > 1
	n, primeira := qtd, 1
	if porLinha {
		primeira = adquirentes.Inteiro(s(m, "parcela"))
		if primeira < 1 || primeira > qtd {
			return t, errCortado
		}
	}
	brutos, liquidos, antecs := num.RatearIgual(original, qtd), num.RatearIgual(liquido, 1), num.RatearIgual(antec, 1)
	if !porLinha {
		liquidos, antecs = num.RatearIgual(liquido, n), num.RatearIgual(antec, n)
	}
	mk := func(numero int, bruto, liq, ant decimal.Decimal) adquirentes.Parcela {
		p := adquirentes.Parcela{Numero: numero, Bruto: bruto, Liquido: liq, TaxaAntecipacao: ant, Previsao: previsao, PagoEm: pago, Antecipada: antecipada}
		p.TaxaMDR = min0(bruto.Sub(liq).Sub(ant))
		if antecipada {
			p.OriginalEm = previsao
		}
		return p
	}
	if porLinha {
		t.Parcelas = []adquirentes.Parcela{mk(primeira, brutos[primeira-1], liquidos[0], antecs[0])}
	} else {
		for i := 0; i < n; i++ {
			t.Parcelas = append(t.Parcelas, mk(i+1, brutos[i], liquidos[i], antecs[i]))
		}
	}
	if financeiro {
		cash := s(m, "codigo_cashout")
		for i := range t.Parcelas {
			t.Parcelas[i].PagamentoChave = cash
		}
	}
	return t, nil
}
