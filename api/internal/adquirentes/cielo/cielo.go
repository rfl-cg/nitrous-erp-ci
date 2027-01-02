// Package cielo é o adaptador da Cielo (CON-01b) para a conciliação de cartões: lê o Extrato Eletrônico (EDI, arquivo de posição fixa,
// versão 15) que o lojista baixa no portal da Cielo e sobe na tela, o mesmo caminho «por arquivo» da Stone.
//
// Fontes oficiais (conferidas em 03/12/2026):
//   - Manual de Integração do Extrato Eletrônico, versão 15 (registros 0, D, E e 9, tabelas I a V, chaves de convivência):
//     https://desenvolvedores.cielo.com.br/api-portal/sites/default/files/CIELO_Extrato_Eletronico_Manual_Versao_15_11_1.pdf (versão 15.11.1) e as versões
//     anteriores do mesmo manual (15.4: https://tdn.totvs.com.br/download/attachments/655440482/CIELO_Extrato_Eletronico_-_Manual_-_Versao_15.4.pdf)
//   - Manual da versão 14 (que ainda circula): https://www.cielo.com.br/docs/extrato/CIELO_Extrato_Eletronico_-_Manual_-_Versao_14.pdf
//   - Página do produto e fluxo de entrega: https://developercielo.github.io/en/tutorial/edi-extrato-eletronico
//
// A API de consentimento do EDI é exclusiva de empresas de conciliação credenciadas (credenciais por parceria com a Cielo), então o
// Nitrous não a usa: o arquivo vem da área logada do portal (Guia de Vendas e Recebíveis › Recursos › Extrato Eletrônico).
//
// O arquivo tem registros de posição fixa, identificados pelo primeiro caractere: 0 (cabeçalho, 250 posições), D (UR agenda: o
// pagamento de um conjunto de vendas, 400), E (UR analítica: a venda, a parcela ou o ajuste, 760) e 9 (totalizador). Tipos de
// arquivo (posições 48 a 49 do cabeçalho): 03 captura/previsão e 04 liquidação/pagamento; 09 (saldo em aberto) e 15 (negociação de
// recebíveis) não trazem vendas para conciliar. O vínculo entre D e E é a «Chave UR» mais o «Tipo de lançamento».
package cielo

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes"
)

// ID é o da adquirente no registro e no catálogo da Central.
const ID = "cielo"

// Adaptador implementa adquirentes.Adquirente para a Cielo.
type Adaptador struct{}

var (
	_ adquirentes.Adquirente = Adaptador{}
	_ adquirentes.ComCodigo  = Adaptador{}
)

func (Adaptador) ID() string           { return ID }
func (Adaptador) Nome() string         { return "Cielo" }
func (Adaptador) RotuloCodigo() string { return "número do estabelecimento (EC)" }

var errNaoCielo = errors.New("o arquivo não é um Extrato Eletrônico da Cielo (esperado: arquivo de texto que começa pelo registro 0 «Cielo»)")

// ur é o resumo de pagamento (registro D) de um conjunto de lançamentos.
type ur struct {
	Status   string
	Data     time.Time
	Liquido  decimal.Decimal
	Bandeira string
	Credito  bool
	Banco    string
	Agencia  string
	Conta    string
}

func (u ur) igual(o ur) bool {
	return u.Status == o.Status && u.Data.Equal(o.Data) && u.Liquido.Equal(o.Liquido) && u.Bandeira == o.Bandeira && u.Credito == o.Credito
}

// Ler interpreta o extrato (texto de posição fixa, opcionalmente em gzip).
func (Adaptador) Ler(nome string, conteudo []byte) (*adquirentes.Arquivo, error) {
	b, err := adquirentes.Descompactar(conteudo)
	if err != nil {
		return nil, err
	}
	linhas := dividir(string(b))
	if len(linhas) == 0 || len(linhas[0]) < 73 || linhas[0][0] != '0' || !strings.EqualFold(campo(linhas[0], 43, 47), "CIELO") {
		return nil, errNaoCielo
	}
	cab := linhas[0]
	if v := campo(cab, 71, 73); v != "015" {
		return nil, fmt.Errorf("o extrato da Cielo é da versão %s: o Nitrous lê a versão 15. No portal da Cielo, solicite o Extrato Eletrônico na versão 15", versaoOuDesconhecida(v))
	}
	tipoArq := campo(cab, 48, 49)
	if tipoArq != "03" && tipoArq != "04" {
		return nil, fmt.Errorf("este arquivo da Cielo é do tipo %s (%s), que não traz vendas para conciliar: envie o de captura/previsão (03) ou o de liquidação/pagamento (04)", tipoArq, descricaoTipo(tipoArq))
	}
	out := &adquirentes.Arquivo{Adquirente: ID, Codigo: campo(cab, 2, 11), Layout: "15-" + tipoArq, DataReferencia: dataAMD(campo(cab, 28, 35))}
	if out.DataReferencia.IsZero() {
		out.DataReferencia = dataAMD(campo(cab, 12, 19))
	}

	// 1ª passada: totalizador (integridade) e os pagamentos (D), que dão a data de cada UR às vendas (E).
	urs := map[string]ur{}
	var ordemURs []string
	qtdE, trailer := 0, ""
	for _, l := range linhas[1:] {
		switch l[0] {
		case 'D':
			if len(l) < 275 { // o último campo lido é a data de pagamento (268 a 275)
				return nil, errors.New("registro D (pagamento) incompleto: o arquivo foi cortado ou não é da versão 15")
			}
			k := chaveUR(l, 152, 150)
			novo := ur{Status: campo(l, 70, 71), Data: dataDMA(campo(l, 268, 275)), Liquido: valor(l, 100, 101, 113), Bandeira: campo(l, 54, 56), Credito: campo(l, 57, 59) == "002",
				Banco: campo(l, 114, 117), Agencia: campo(l, 118, 122), Conta: campo(l, 123, 142) + campo(l, 143, 143)}
			if antes, ok := urs[k]; !ok {
				ordemURs = append(ordemURs, k)
			} else if !antes.igual(novo) && campo(l, 303, 303) != "S" {
				// Só o reenvio de pagamento (indicativo «S» da posição 303) pode trocar uma UR já lida; o resto é arquivo adulterado ou duplicado.
				return nil, errors.New("o extrato da Cielo traz o mesmo pagamento (chave UR) duas vezes com valores diferentes")
			}
			urs[k] = novo
		case 'E':
			if len(l) < 650 {
				return nil, errors.New("registro E (venda) incompleto: o arquivo foi cortado ou não é da versão 15")
			}
			qtdE++
		case '9':
			trailer = l
		default:
			// 8 (Pix), A, B, C: sem uso aqui
		}
	}
	if trailer == "" {
		return nil, errors.New("o extrato da Cielo está incompleto: falta o registro final (9)")
	}
	// O manual diz que o total (posições 2 a 12) não inclui o cabeçalho nem o totalizador; só a quantidade de registros E (31 a 41) é
	// conferida: os registros 8, A, B e C podem variar de uma emissão para outra e não valem recusar o arquivo.
	if campo(trailer, 31, 41) != fmt.Sprintf("%011d", qtdE) {
		return nil, errors.New("o extrato da Cielo está incompleto: a quantidade de registros E não confere com o totalizador (9)")
	}

	// 2ª passada: as vendas e os ajustes (E).
	indice := adquirentes.NovoIndice()
	for _, l := range linhas[1:] {
		if l[0] != 'E' {
			continue
		}
		if t, ok := converter(l, tipoArq, urs); ok {
			indice.Juntar(t)
		}
	}
	out.Transacoes = indice.Itens

	// Pagamentos: só o arquivo de liquidação, só o que já foi pago e entrou na conta.
	if tipoArq == "04" {
		for _, k := range ordemURs {
			u := urs[k]
			if !pago(u.Status) || !u.Liquido.IsPositive() || u.Data.IsZero() {
				continue
			}
			cart := nomeBandeira(u.Bandeira)
			if cart != "" {
				if u.Credito {
					cart += " Crédito"
				} else {
					cart += " Débito"
				}
			}
			out.Pagamentos = append(out.Pagamentos, adquirentes.Pagamento{Chave: k, Data: u.Data, Valor: u.Liquido, Carteira: cart, Banco: u.Banco, Agencia: u.Agencia, Conta: u.Conta})
		}
	}
	return out, nil
}

func versaoOuDesconhecida(v string) string {
	if v == "" {
		return "desconhecida"
	}
	return strings.TrimLeft(v, "0")
}

func descricaoTipo(t string) string {
	switch t {
	case "09":
		return "saldo em aberto"
	case "15":
		return "negociação de recebíveis"
	}
	return "tipo desconhecido"
}

var dividir = adquirentes.Dividir

// chaveUR é a chave que liga o registro D ao E: «Chave UR» mais o «Tipo de lançamento».
func chaveUR(l string, posChave, posLanc int) string {
	return campo(l, posChave, posChave+99) + "-" + campo(l, posLanc, posLanc+1)
}

// converter transforma um registro E (venda, parcela ou ajuste). Devolve false para o que o Nitrous não concilia (ajustes de saldo,
// cessão, gravame, venda rejeitada, valores já antecipados…).
func converter(l, tipoArq string, urs map[string]ur) (adquirentes.Transacao, bool) {
	lanc := campo(l, 28, 29)
	if campo(l, 164, 164) == "S" { // transação rejeitada
		return adquirentes.Transacao{}, false
	}
	chave := campo(l, 130, 151)
	if chave == "" {
		chave = campo(l, 496, 510)
	}
	u, temUR := urs[chaveUR(l, 30, 28)]
	pagoEm := time.Time{}
	if tipoArq == "04" && temUR && pago(u.Status) {
		pagoEm = u.Data
	}
	switch lanc {
	case lancCancela, lancChargeback, lancRevCharge:
		original := campo(l, 605, 626)
		if original == "" || chave == "" {
			return adquirentes.Transacao{}, false
		}
		tipo := adquirentes.EvCancelamento
		switch lanc {
		case lancChargeback:
			tipo = adquirentes.EvChargeback
		case lancRevCharge:
			tipo = adquirentes.EvChargebackReemb
		}
		ev := adquirentes.Evento{Tipo: tipo, Chave: chave, Valor: valor(l, 261, 262, 274).Abs(), Data: dataDMA(campo(l, 582, 589)), Motivo: campo(l, 152, 155)}
		if ev.Data.IsZero() {
			ev.Data = dataDMA(campo(l, 574, 581))
		}
		if temUR {
			ev.Cobranca = u.Data
		}
		if tipo == adquirentes.EvCancelamento {
			ev.Cobrado = valor(l, 275, 276, 288).Abs() // o que a Cielo desconta do repasse
		}
		return adquirentes.Transacao{Chave: original, Eventos: []adquirentes.Evento{ev}}, true
	case lancDebito, lancCredito, lancParcelado, lancAntecipado:
	default:
		return adquirentes.Transacao{}, false // 04/05 ajustes, 07 reversão de cancelamento, 10 a 40 operações, 99 já antecipado
	}

	original := campo(l, 552, 553) // tipo de lançamento original (a venda, quando o lançamento é uma antecipação)
	antecipada := lanc == lancAntecipado
	venda := lanc
	if antecipada {
		venda = original
	}
	numero, plano := inteiro(campo(l, 18, 19)), inteiro(campo(l, 20, 21))
	switch {
	case venda == lancParcelado:
		if numero <= 0 {
			// A antecipação não diz de qual parcela é: gravar como parcela 1 estragaria a parcela certa. Fica de fora.
			return adquirentes.Transacao{}, false
		}
	case venda == lancDebito || venda == lancCredito:
		numero, plano = 1, 1
	default:
		return adquirentes.Transacao{}, false
	}
	if plano < numero {
		plano = numero
	}
	if chave == "" {
		return adquirentes.Transacao{}, false
	}
	t := adquirentes.Transacao{Chave: chave, RefExterna: campo(l, 212, 231), Capturada: true, NumParcelas: plano,
		Metodo: metodoDe(venda, campo(l, 554, 556), campo(l, 156, 158)), Autorizacao: campo(l, 22, 27), Terminal: campo(l, 544, 551),
		Bruto: valor(l, 247, 248, 260).Abs(), CapturadaEm: dataHora(campo(l, 574, 581), campo(l, 471, 476))}
	if c := campo(l, 172, 175); c != "" {
		t.Cartao = c
	}
	t.Bandeira = nomeBandeira(campo(l, 493, 495))
	if t.Bandeira == "" {
		t.Bandeira = nomeBandeira(campo(l, 12, 14))
	}
	bruto, liquido := valor(l, 261, 262, 274).Abs(), valor(l, 275, 276, 288).Abs()
	taxa := valor(l, 429, 430, 442).Abs()
	if taxa.IsZero() {
		taxa = bruto.Sub(liquido)
		if taxa.IsNegative() {
			taxa = decimal.Zero
		}
	}
	mdr, rapido := valor(l, 331, 332, 344).Abs(), valor(l, 345, 346, 358).Abs()
	p := adquirentes.Parcela{Numero: numero, Bruto: bruto, Liquido: liquido, Previsao: dataDMA(campo(l, 630, 637)), PagoEm: pagoEm, Antecipada: antecipada}
	switch {
	case antecipada: // o que passa do MDR é o custo da antecipação
		p.TaxaMDR = decimal.Min(mdr, taxa)
		p.TaxaAntecipacao = taxa.Sub(p.TaxaMDR)
	default:
		p.TaxaAntecipacao = decimal.Min(rapido, taxa) // «Receba Rápido» é antecipação contratada
		p.TaxaMDR = taxa.Sub(p.TaxaAntecipacao)
		p.Antecipada = p.TaxaAntecipacao.IsPositive()
	}
	if p.Antecipada {
		p.OriginalEm = dataDMA(campo(l, 630, 637))
	}
	if tipoArq == "03" && temUR && !u.Data.IsZero() {
		p.Previsao = u.Data // a previsão mais recente da agenda
	}
	if p.Previsao.IsZero() {
		p.Previsao = u.Data
	}
	if !pagoEm.IsZero() {
		p.PagamentoChave = chaveUR(l, 30, 28)
	}
	t.Parcelas = []adquirentes.Parcela{p}
	return t, true
}

var inteiro = adquirentes.Inteiro
