// Package getnet é o adaptador da Getnet (CON-01e) para a conciliação de cartões: lê o Extrato Eletrônico (arquivo TXT diário de 400
// posições, layout V10, o «arquivo único» com o movimento de vendas e o financeiro) que a Getnet entrega ao lojista por caixa postal
// e que ele sobe na tela, o mesmo caminho «por arquivo» da Stone, da Cielo e da Rede.
//
// Fontes oficiais da Getnet (conferidas em 03/12/2026; o PDF do manual diz que a cópia é proibida e que o conteúdo é protegido por NDA,
// por isso o código só cita posições e nomes de campo, sem copiar o texto):
//   - Manual do Extrato Eletrônico, V.10.0 (set/2020), regras dos status PF, PG, AC, RA, PR, PD, CI, CS, GV e CF, modelos analítico e
//     consolidado: https://site.getnet.com.br/wp-content/uploads/2022/04/20200928_Manul_V10_EE_v1.pdf
//   - Layout do Extrato Eletrônico V10 (registros 0, 1, 2, 3, 4, 5, 6 e 9, tabelas 1 a 3; versão v4 de 08/06):
//     https://site.getnet.com.br/wp-content/uploads/2022/04/EXTRATO-ELETRONICO-LAYOUT-V10_v4_08_06.pdf
//
// Não há API aberta ao lojista: o contrato do Extrato Eletrônico é pedido ao atendimento GTRTEF (4003 5025, gtrtef@getnet.com.br) e os
// arquivos chegam na caixa postal. Por isso o Nitrous não tem conector e o arquivo é enviado na tela.
//
// Estrutura: 0 cabeçalho; 1 resumo de vendas (RV) com o indicador de tipo de pagamento (PF previsão, PG pagamento, AC antecipação…);
// 2 comprovante de venda (CV, a venda e a parcela); 3 ajuste (cancelamento, chargeback e reversão); 4 operação de antecipação;
// 5 e 6 gravame e cessão (não entram); 9 trailer. O RV é reenviado a cada mudança de status: o número do RV (mais o do estabelecimento)
// é o Grupo da venda, e o pagamento (PG ou AC) do RV e da parcela dele vira Arquivo.Liquidacoes, que vale também quando o arquivo é
// consolidado e o pagamento não traz os CVs. Quando traz (arquivo analítico), a parcela já sai paga.
package getnet

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/platform/texto"
)

// ID é o da adquirente no registro e no catálogo da Central.
const ID = "getnet"

// Adaptador implementa adquirentes.Adquirente para a Getnet.
type Adaptador struct{}

var (
	_ adquirentes.Adquirente = Adaptador{}
	_ adquirentes.ComCodigo  = Adaptador{}
)

func (Adaptador) ID() string           { return ID }
func (Adaptador) Nome() string         { return "Getnet" }
func (Adaptador) RotuloCodigo() string { return "código do estabelecimento" }

const (
	arquivoV10 = "CEADM100" // «Arquivo e Versão» do cabeçalho (posições 24 a 31)
	layoutV10  = "V10"
)

var errNaoGetnet = errors.New("o arquivo não é um Extrato Eletrônico da Getnet (esperado: arquivo de texto de 400 posições que começa pelo cabeçalho «0» com o identificador CEADM100)")

// rvInfo é o último registro tipo 1 lido: o tipo 2 (CV) que vem depois pertence a ele.
type rvInfo struct {
	Est, Chave, Produto, Status string
	Parcela                     int
	Pagamento, Original         time.Time
	Credito                     bool
}

type deposito struct {
	Data                         time.Time
	Valor                        decimal.Decimal
	Banco, Agencia, Conta, Chave string
}

// Ler interpreta o extrato (texto de 400 posições, opcionalmente em gzip).
func (Adaptador) Ler(nome string, conteudo []byte) (*adquirentes.Arquivo, error) {
	b, err := adquirentes.Descompactar(conteudo)
	if err != nil {
		return nil, err
	}
	linhas := adquirentes.Dividir(adquirentes.ParaLatin1(texto.SemBOM(string(b))))
	if len(linhas) == 0 || linhas[0][0] != '0' || len(linhas[0]) < 31 {
		return nil, errNaoGetnet
	}
	cab := linhas[0]
	if id := campo(cab, 24, 31); id != arquivoV10 {
		if strings.HasPrefix(strings.ToUpper(id), "CEADM") {
			return nil, fmt.Errorf("o extrato da Getnet é da versão %s: o Nitrous lê o layout V10 (CEADM100). Solicite à Getnet (GTRTEF) o Extrato Eletrônico na versão 10", versaoLegivel(id))
		}
		return nil, errNaoGetnet
	}
	var r leitor
	out := &adquirentes.Arquivo{Adquirente: ID, Codigo: semZeros(campo(cab, 32, 46)), Layout: layoutV10}
	out.DataReferencia = r.D(cab, "0", "data do movimento", 16, 23)
	if r.Err == nil && out.DataReferencia.IsZero() {
		out.DataReferencia = r.D(cab, "0", "data de criação", 2, 9)
	}
	if r.Err != nil {
		return nil, r.Err
	}
	trailer := linhas[len(linhas)-1]
	if trailer[0] != '9' || len(trailer) < 10 {
		return nil, errors.New("o extrato da Getnet está incompleto: falta o registro final (9)")
	}
	// O manual diz «incluindo header e trailer»; aceita também sem um deles ou sem os dois (primeira regra a confirmar com arquivo real).
	if q := adquirentes.Inteiro(campo(trailer, 2, 10)); q < len(linhas)-2 || q > len(linhas) {
		return nil, errors.New("o extrato da Getnet está incompleto: a quantidade de registros não confere com o trailer (9)")
	}

	type cv struct {
		l  string
		rv rvInfo
	}
	var (
		atual       rvInfo
		cvs         []cv
		rvProduto   = map[string]string{}
		vistos      = map[string]bool{}
		liquidacoes = map[string]adquirentes.Liquidacao{}
		pg          = map[string]*deposito{} // depósito normal do dia na conta, somado dos RVs pagos (PG)
		ac          = map[string]*deposito{} // depósito da antecipação, por operação
		indice      = adquirentes.NovoIndice()
		eventos     = map[string]bool{}
		ordemPG     []string
		ordemAC     []string
	)
	for _, l := range linhas[1 : len(linhas)-1] {
		switch l[0] {
		case '1':
			if len(l) < 286 {
				return nil, curto("1")
			}
			if !emReais(campo(l, 282, 284)) {
				atual = rvInfo{}
				continue
			}
			est, rvn := campo(l, 2, 16), campo(l, 22, 30)
			status := campo(l, 169, 170)
			atual = rvInfo{Est: est, Chave: grupoRV(est, rvn), Produto: campo(l, 17, 18), Status: status, Parcela: adquirentes.Inteiro(campo(l, 171, 172)),
				Pagamento: r.D(l, "1", "data do pagamento do RV", 39, 46), Original: r.D(l, "1", "data de vencimento original", 205, 212)}
			if atual.Chave == "" {
				return nil, errors.New("registro 1 sem número de RV")
			}
			if _, ok := rvProduto[atual.Chave]; !ok {
				rvProduto[atual.Chave] = atual.Produto
			}
			if !liquidado(status) {
				continue
			}
			sinal := campo(l, 286, 286)
			atual.Credito = sinal != "-"
			parcela := atual.Parcela
			if parcela < 1 && adquirentes.Inteiro(campo(l, 173, 174)) <= 1 {
				parcela = 1 // à vista
			}
			credito := r.V(l, "1", "valor do crédito", 145, 156)
			liq := r.V(l, "1", "valor líquido", 97, 108)
			encargo := r.V(l, "1", "valor de encargos", 157, 168)
			brutoRV := r.V(l, "1", "valor bruto", 85, 96)
			if r.Err != nil {
				return nil, r.Err
			}
			if atual.Pagamento.IsZero() {
				return nil, fmt.Errorf("registro 1 (%s) sem data de pagamento do RV", status)
			}
			cent := campo(l, 175, 189)
			if semZeros(cent) == "" {
				cent = est
			}
			conta := campo(l, 56, 66)
			if tc := campo(l, 287, 288); tc != "" && tc != "CC" {
				conta = campo(l, 289, 308)
			}
			banco, agencia := campo(l, 47, 49), campo(l, 50, 55)
			dia := campo(l, 39, 46)
			valor := credito
			if !valor.IsPositive() {
				valor = liq
			}
			if sinal == "-" {
				valor = valor.Neg()
			}
			dup := fmt.Sprintf("%s|%d|%s|%s|%s", atual.Chave, parcela, status, dia, sinal)
			novo := !vistos[dup]
			vistos[dup] = true
			switch status {
			case "PG":
				k := chaveDeposito("pg-", cent, dia, banco, agencia, conta)
				if novo {
					d := pg[k]
					if d == nil {
						d = &deposito{Data: atual.Pagamento, Banco: semZeros(banco), Agencia: semZeros(agencia), Conta: semZeros(conta), Chave: k}
						pg[k] = d
						ordemPG = append(ordemPG, k)
					}
					d.Valor = d.Valor.Add(valor)
				}
				if sinal != "-" {
					if err := adquirentes.JuntarLiquidacao(liquidacoes, adquirentes.Liquidacao{Grupo: atual.Chave, Numero: parcela, Data: atual.Pagamento, PagamentoChave: k}, "Getnet"); err != nil {
						return nil, err
					}
				}
			case "AC":
				op := semZeros(campo(l, 190, 204))
				k := "ac-" + semZeros(est) + "-" + op
				if op == "" {
					k = chaveDeposito("ac-", cent, dia, banco, agencia, conta)
				}
				if novo {
					d := ac[k]
					if d == nil {
						d = &deposito{Data: atual.Pagamento, Banco: semZeros(banco), Agencia: semZeros(agencia), Conta: semZeros(conta), Chave: k}
						ac[k] = d
						ordemAC = append(ordemAC, k)
					}
					d.Valor = d.Valor.Add(valor.Sub(encargo))
				}
				if sinal != "-" {
					lq := adquirentes.Liquidacao{Grupo: atual.Chave, Numero: parcela, Data: atual.Pagamento, PagamentoChave: k, Antecipada: true, Encargos: encargo, BrutoRV: brutoRV}
					if err := adquirentes.JuntarLiquidacao(liquidacoes, lq, "Getnet"); err != nil {
						return nil, err
					}
				}
			}
		case '2':
			if len(l) < 187 {
				return nil, curto("2")
			}
			cvs = append(cvs, cv{l, atual})
		case '3':
			if len(l) < 166 {
				return nil, curto("3")
			}
			tipo := tipoEvento(campo(l, 76, 77))
			if tipo == "" || !emReais(campo(l, 152, 154)) {
				continue
			}
			sinal := campo(l, 63, 63)
			if (tipo == adquirentes.EvChargebackReemb) != (sinal == "+") {
				continue // cancelamento e chargeback são débitos; a reversão é crédito
			}
			valor := r.V(l, "3", "valor do ajuste", 64, 75)
			dataRV, carta := r.D(l, "3", "data do RV", 26, 33), r.D(l, "3", "data da carta", 78, 85)
			cobranca := r.D(l, "3", "data do pagamento do ajuste", 34, 41)
			if r.Err != nil {
				return nil, r.Err
			}
			chave := chaveCV(campo(l, 2, 16), campo(l, 126, 133), campo(l, 114, 125))
			if chave == "" || !valor.IsPositive() {
				continue // sem NSU a Getnet não diz de que venda é o ajuste
			}
			ident := semZeros(campo(l, 42, 61))
			if ident == "" {
				ident = semZeros(campo(l, 17, 25)) + "-" + semZeros(campo(l, 114, 125))
			}
			ev := adquirentes.Evento{Tipo: tipo, Chave: "aj-" + ident + "-" + campo(l, 76, 77), Valor: valor, Data: dataRV, Cobranca: cobranca, Motivo: campo(l, 76, 77)}
			if ev.Data.IsZero() {
				ev.Data = carta
			}
			if tipo == adquirentes.EvCancelamento {
				ev.Cobrado = valor // o ajuste é o débito que a Getnet desconta do repasse
			}
			if k := chave + "|" + ev.Tipo + "|" + ev.Chave; !eventos[k] { // o ajuste reaparece com o status PG
				eventos[k] = true
				indice.Juntar(adquirentes.Transacao{Chave: chave, Eventos: []adquirentes.Evento{ev}})
			}
		case '4':
			if len(l) < 134 {
				return nil, curto("4")
			}
			op := semZeros(campo(l, 33, 47))
			if op == "" {
				continue
			}
			k := "ac-" + semZeros(campo(l, 2, 16)) + "-" + op
			conta := campo(l, 119, 129)
			if tc := campo(l, 135, 136); tc != "" && tc != "CC" {
				conta = campo(l, 137, 156)
			}
			d := &deposito{Data: r.D(l, "4", "data do crédito da antecipação", 25, 32), Valor: r.V(l, "4", "valor líquido da antecipação", 72, 83),
				Banco: semZeros(campo(l, 110, 112)), Agencia: semZeros(campo(l, 113, 118)), Conta: semZeros(conta), Chave: k}
			if r.Err != nil {
				return nil, r.Err
			}
			if _, ok := ac[k]; !ok {
				ordemAC = append(ordemAC, k)
			}
			ac[k] = d // o tipo 4 é a verdade da operação (valor líquido que a Getnet depositou)
		}
	}
	if r.Err != nil {
		return nil, r.Err
	}

	// Vendas (tipo 2): o RV que vem antes diz o produto e o status; PF é previsão, PG e AC são pagamento.
	for _, c := range cvs {
		l, rv := c.l, c.rv
		if rv.Chave == "" || (rv.Status != "PF" && !liquidado(rv.Status)) || !rv.Credito && rv.Status != "PF" {
			continue // sem RV válido, pendência, cessão, gravame, rejeição ou débito
		}
		if st := campo(l, 144, 144); st != "" && st != "C" || campo(l, 172, 172) == "-" || !emReais(campo(l, 168, 170)) {
			continue // transação cancelada (X) ou débito
		}
		est, dataCV, nsu := campo(l, 2, 16), campo(l, 38, 45), campo(l, 26, 37)
		chave := chaveCV(est, dataCV, nsu)
		if chave == "" {
			continue // venda manual sem NSU
		}
		cvRV := grupoRV(est, campo(l, 17, 25))
		if cvRV == "" {
			cvRV = rv.Chave
		}
		prod := rv.Produto
		if p := rvProduto[cvRV]; prod == "" && p != "" {
			prod = p
		}
		metodo, bandeira := produto(prod)
		total := adquirentes.Inteiro(campo(l, 107, 108))
		numero := adquirentes.Inteiro(campo(l, 109, 110))
		if total < 1 {
			total = 1
		}
		if numero < 1 {
			if total > 1 {
				return nil, errors.New("registro 2 de venda parcelada sem o número da parcela")
			}
			numero = 1
		}
		bruto := r.V(l, "2", "valor da parcela", 111, 122)
		if !bruto.IsPositive() {
			bruto = r.V(l, "2", "valor da transação", 71, 82)
		}
		mdr := r.V(l, "2", "comissão (MDR)", 176, 187)
		dataPag := r.D(l, "2", "data do pagamento", 123, 130)
		capt := adquirentes.DataHora(dataCV, campo(l, 46, 51))
		if r.Err != nil {
			return nil, r.Err
		}
		taxa := decimal.Min(mdr, bruto)
		p := adquirentes.Parcela{Numero: numero, Bruto: bruto, Liquido: bruto.Sub(taxa), TaxaMDR: taxa, Previsao: dataPag}
		if rv.Status != "PF" {
			p.PagoEm = dataPag
			if p.PagoEm.IsZero() {
				p.PagoEm = rv.Pagamento
			}
			p.Previsao = p.PagoEm
			if rv.Status == "AC" {
				p.Antecipada, p.OriginalEm = true, rv.Original
			}
			p.PagamentoChave = chaveLiquidacao(liquidacoes, cvRV, numero)
		}
		if p.Previsao.IsZero() {
			p.Previsao = rv.Pagamento
		}
		t := adquirentes.Transacao{Chave: chave, Capturada: true, CapturadaEm: capt, Metodo: metodo, Bandeira: bandeira, Autorizacao: campo(l, 131, 140),
			Cartao: ultimos4(campo(l, 52, 70)), NumParcelas: total, Terminal: campo(l, 160, 167), Grupo: cvRV, RefExterna: refExterna(l), Parcelas: []adquirentes.Parcela{p}}
		indice.Juntar(t)
	}
	for i, t := range indice.Itens {
		indice.Itens[i].Bruto = brutoDaVenda(t)
	}
	out.Transacoes = indice.Itens

	for _, k := range ordemPG {
		if d := pg[k]; d.Valor.IsPositive() {
			out.Pagamentos = append(out.Pagamentos, adquirentes.Pagamento{Chave: d.Chave, Data: d.Data, Valor: d.Valor, Carteira: "Getnet", Banco: d.Banco, Agencia: d.Agencia, Conta: d.Conta})
		}
	}
	for _, k := range ordemAC {
		if d := ac[k]; d.Valor.IsPositive() && !d.Data.IsZero() {
			out.Pagamentos = append(out.Pagamentos, adquirentes.Pagamento{Chave: d.Chave, Data: d.Data, Valor: d.Valor, Carteira: "Getnet antecipação", Banco: d.Banco, Agencia: d.Agencia, Conta: d.Conta})
		}
	}
	for _, lq := range liquidacoes {
		out.Liquidacoes = append(out.Liquidacoes, lq)
	}
	adquirentes.OrdenarLiquidacoes(out.Liquidacoes)
	return out, nil
}

// versaoLegivel mostra a versão do cabeçalho na mensagem só quando parece uma versão (sem devolver conteúdo arbitrário do arquivo).
func versaoLegivel(v string) string {
	v = strings.ToUpper(strings.TrimSpace(v))
	if v == "" || len(v) > 12 || strings.Trim(v, "CEADM0123456789") != "" {
		return "desconhecida"
	}
	return strings.TrimPrefix(v, "CEADM")
}

func chaveLiquidacao(m map[string]adquirentes.Liquidacao, grupo string, numero int) string {
	return m[fmt.Sprintf("%s|%d", grupo, numero)].PagamentoChave
}

// refExterna é o código do pedido que o lojista mandou, quando o CV é de e-commerce ou recorrência (metadados 01, 02 e 03).
func refExterna(l string) string {
	switch campo(l, 188, 189) {
	case "01", "03": // recorrência: ORDER_ID nas posições 190 a 225
		return campo(l, 190, 225)
	case "02": // e-commerce: TID (190 a 231) e ORDER_ID (232 a 267)
		return campo(l, 232, 267)
	}
	return ""
}

// brutoDaVenda soma as parcelas lidas; se o arquivo trouxe só parte do plano, estima o resto pela média (o que já foi gravado antes não
// é trocado pela estimativa).
func brutoDaVenda(t adquirentes.Transacao) decimal.Decimal {
	soma := decimal.Zero
	for _, p := range t.Parcelas {
		soma = soma.Add(p.Bruto)
	}
	if n := len(t.Parcelas); n > 0 && n < t.NumParcelas {
		return soma.Div(decimal.NewFromInt(int64(n))).Mul(decimal.NewFromInt(int64(t.NumParcelas))).Round(2)
	}
	return soma
}
