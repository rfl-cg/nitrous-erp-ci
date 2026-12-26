// Package pagseguro é o adaptador do PagSeguro / PagBank (CON-01d) para a conciliação de cartões: lê o Extrato Eletrônico EDI
// (movimento transacional, financeiro e de cashout) que o lojista baixa pela API do PagBank e sobe na tela (JSON, também em .gz),
// o mesmo caminho «por arquivo» da Stone, da Cielo e da Rede.
//
// Fonte oficial (conferida em 03/12/2026): «Extrato Eletrônico EDI, layout de especificação do extrato eletrônico EDI da adquirente
// PagBank (Transacional, Financeiro, Cashout e Saldo)», versão da especificação 3.01.00, versão EDI 3.01, de 07/07/2026 (PDF
// ligado pela página https://developer.pagbank.com.br/docs/edi). Endpoints e paginação:
//   - https://developer.pagbank.com.br/docs/api-do-extrato-edi (v3.00 e 3.01: https://edi.api.pagbank.com.br/movement/{versão}/{transactional|financial|cashouts|balances}/AAAA-MM-DD?pageNumber=1&pageSize=1000)
//   - https://developer.pagbank.com.br/v1.0/reference/api-de-conciliacao-movimentacao-financeira (API antiga, EDI 1.05, 2.00 e 2.01, mesmos nomes de campo)
//   - cenários de teste em JSON: https://developer.pagbank.com.br/docs/cenarios-de-teste
//
// A partir de 24/03/2026 o EDI do PagBank só existe pela API (o TXT foi descontinuado), com credenciais do vendedor (número do
// estabelecimento e token). O arquivo que este adaptador lê é a resposta JSON dessa API, salva em arquivo: `{"detalhes":[...]}`,
// uma lista de respostas (páginas) ou só a lista de registros. Cada registro é classificado pelos próprios campos (transacional:
// sem `data_movimentacao`; financeiro: com ela; cashout: `tipo_registro` 4; saldo: `valor_saldo`, ignorado), então um arquivo com os
// três tipos juntos também vale. O PagBank liquida por parcela e por transação, como a Stone: a chave da venda é `codigo_transacao`.
//
// Regras do layout que o leitor segue:
//   - o recebimento é «M» (múltiplo: uma linha por parcela, `plano` = total de parcelas) ou «U» (único: uma linha só, `plano` = dias
//     para liquidar). A linha única é aberta em `quantidade_parcelas` parcelas iguais, todas na mesma data, para casar com as contas a
//     receber da venda; o mesmo vale para o «M» com `plano` 1 (taxa de parcelamento paga pelo comprador);
//   - as taxas e tarifas vêm no total da venda, repetidas em cada linha: a taxa da parcela é o bruto da parcela menos o líquido
//     (`valor_parcela`), o que inclui a tarifa de intermediação e a taxa de parcelamento do vendedor;
//   - antecipação («A», só no financeiro): `taxa_antecipacao` e `valor_liquido_antecipacao`;
//   - pagamento: o «cashout» (registro 4) é o depósito por arranjo, ligado às parcelas por `codigo_cashout`; o saque do saldo para outro
//     banco (evento 04 do financeiro) também é um depósito no extrato do banco. Cashout «Saldo Carteira» fica no saldo do PagBank e
//     não é depósito;
//   - Pix, boleto, voucher e a parte secundária do split não são cartão e não entram; `status_pagamento` não é usado (uso interno do
//     PagBank, diz a especificação).
package pagseguro

import (
	"bytes"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
)

// ID é o da adquirente no registro e no catálogo da Central.
const ID = "pagseguro"

// Adaptador implementa adquirentes.Adquirente para o PagSeguro / PagBank.
type Adaptador struct{}

var (
	_ adquirentes.Adquirente = Adaptador{}
	_ adquirentes.ComCodigo  = Adaptador{}
)

func (Adaptador) ID() string           { return ID }
func (Adaptador) Nome() string         { return "PagSeguro" }
func (Adaptador) RotuloCodigo() string { return "número do estabelecimento (PagBank)" }

var errNaoPagSeguro = errors.New("o arquivo não é um Extrato Eletrônico EDI do PagBank (esperado: a resposta JSON da API do extrato, com a lista «detalhes», do movimento transacional, financeiro ou de cashout)")

// Tipos de registro (por campos).
const (
	kTransacional = "transactional"
	kFinanceiro   = "financial"
	kCashout      = "cashouts"
)

// Ler interpreta o extrato (JSON, opcionalmente em gzip).
func (Adaptador) Ler(nome string, conteudo []byte) (*adquirentes.Arquivo, error) {
	b, err := adquirentes.Descompactar(conteudo)
	if err != nil {
		return nil, err
	}
	regs, err := registros(b)
	if err != nil {
		return nil, err
	}
	out := &adquirentes.Arquivo{Adquirente: ID}
	indice := adquirentes.NovoIndice()
	tipos := map[string]bool{}
	cashouts := map[string]*adquirentes.Pagamento{}
	var ordemCash []string
	var datas []time.Time
	vistos := map[string]string{}
	for _, m := range regs {
		if k := s(m, "movimento_api_codigo"); k != "" { // a mesma linha em duas páginas é ignorada; a mesma chave com outro conteúdo, não
			raw, _ := json.Marshal(m)
			if antes, ok := vistos[k]; ok {
				if antes != string(raw) {
					return nil, errors.New("o extrato do PagBank traz o mesmo lançamento (movimento_api_codigo) duas vezes com valores diferentes")
				}
				continue
			}
			vistos[k] = string(raw)
		}
		if out.Codigo == "" {
			out.Codigo = s(m, "estabelecimento")
		}
		switch tipo(m) {
		case "":
			continue // saldo e o que não é movimento
		case kCashout:
			tipos[kCashout] = true
			d, err := lerCashout(m, cashouts, &ordemCash)
			if err != nil {
				return nil, err
			}
			datas = append(datas, d)
		default:
			k := tipo(m)
			ts, pg, d, err := lerMovimento(m, k == kFinanceiro)
			if err != nil {
				return nil, err
			}
			tipos[k] = true
			for _, t := range ts {
				indice.Juntar(t)
			}
			if pg != nil {
				out.Pagamentos = append(out.Pagamentos, *pg)
			}
			datas = append(datas, d)
		}
	}
	if len(tipos) == 0 {
		return nil, errors.New("o extrato do PagBank não traz nenhum movimento: confira se o dia estava com «VALIDADO: TRUE» na resposta da API e se o arquivo tem registros em «detalhes»")
	}
	out.Transacoes = indice.Itens
	for _, k := range ordemCash {
		out.Pagamentos = append(out.Pagamentos, *cashouts[k])
	}
	for _, d := range datas {
		if d.After(out.DataReferencia) {
			out.DataReferencia = d
		}
	}
	if out.DataReferencia.IsZero() {
		return nil, errors.New("o extrato do PagBank não traz a data dos movimentos")
	}
	var nomes []string
	for k := range tipos {
		nomes = append(nomes, k)
	}
	sort.Strings(nomes)
	out.Layout = "EDI-" + strings.Join(nomes, "+")
	return out, nil
}

// registros devolve os registros do JSON: {"detalhes":[...]}, uma lista de respostas ou uma lista de registros.
func registros(b []byte) ([]map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(texto.SemBOMBytes(b)))
	dec.UseNumber()
	var raiz any
	if err := dec.Decode(&raiz); err != nil {
		return nil, errNaoPagSeguro
	}
	var out []map[string]any
	var colher func(v any, nivel int) bool
	colher = func(v any, nivel int) bool {
		switch x := v.(type) {
		case map[string]any:
			if d, ok := x["detalhes"]; ok {
				l, ok := d.([]any)
				if !ok {
					return false
				}
				for _, it := range l {
					m, ok := it.(map[string]any)
					if !ok {
						return false
					}
					out = append(out, m)
				}
				return true
			}
			if _, ok := x["tipo_registro"]; ok || x["codigo_transacao"] != nil {
				out = append(out, x)
				return true
			}
			return false
		case []any:
			if nivel > 0 {
				return false
			}
			for _, it := range x {
				if !colher(it, nivel+1) {
					return false
				}
			}
			return true
		}
		return false
	}
	if !colher(raiz, 0) {
		return nil, errNaoPagSeguro
	}
	if len(out) == 0 {
		return nil, errors.New("o extrato do PagBank não traz nenhum movimento: o dia pode estar sem vendas ou ainda não estar validado (cabeçalho VALIDADO: FALSE)")
	}
	return out, nil
}

// tipo classifica o registro pelos campos; vazio para saldo e para o que não é movimento.
func tipo(m map[string]any) string {
	switch {
	case s(m, "tipo_registro") == "4" || s(m, "data_cashout") != "":
		return kCashout
	case s(m, "valor_saldo") != "" || s(m, "tipo_registro") == "" && s(m, "codigo_transacao") == "":
		return ""
	case s(m, "data_movimentacao") != "":
		return kFinanceiro
	}
	return kTransacional
}

// lerCashout soma, por código de cashout, o que o PagBank pagou (o depósito por arranjo de um dia).
func lerCashout(m map[string]any, acc map[string]*adquirentes.Pagamento, ordem *[]string) (time.Time, error) {
	data := data(s(m, "data_cashout"))
	cod := s(m, "codigo_cashout")
	if cod == "" || data.IsZero() {
		return time.Time{}, errors.New("registro de cashout do PagBank sem código ou sem data: o arquivo foi cortado ou não é da versão 3.01")
	}
	if s(m, "tipo_cashout") == "Saldo Carteira" { // fica no saldo do PagBank: não é depósito
		return data, nil
	}
	v := num.DecOuZero(s(m, "valor_cashout")).Abs()
	if p, ok := acc[cod]; ok {
		p.Valor = p.Valor.Add(v)
		if a := nomeArranjo(s(m, "arranjo_pagamento")); a != p.Carteira {
			p.Carteira = "Vários arranjos"
		}
		return data, nil
	}
	banco := s(m, "cod_banco")
	if banco == "" && s(m, "tipo_cashout") == "PagBank" {
		banco = "290"
	}
	acc[cod] = &adquirentes.Pagamento{Chave: cod, Data: data, Valor: v, Carteira: nomeArranjo(s(m, "arranjo_pagamento")), Banco: banco, Agencia: s(m, "banco_agencia"), Conta: s(m, "conta_banco")}
	*ordem = append(*ordem, cod)
	return data, nil
}
