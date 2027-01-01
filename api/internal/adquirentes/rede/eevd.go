package rede

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes"
)

// EEVD (vendas no débito), versão V1.04: campos separados por vírgula, a primeira coluna é o tipo do registro. 00 cabeçalho, 01 resumo
// de vendas (RV), 05 comprovante de venda (CV), 08 desagendamento de venda pré-datada (cancelamento ou chargeback), 09 pré-datada liquidada,
// 04 total do arquivo. Os totais 02 e 03, o e-commerce 13, a recarga 20 e os ajustes Net 11 e 17 não entram (o EEFI traz os cancelamentos
// com o NSU).

const versaoEEVD = "V1.04"

func lerEEVD(linhas []string) (*adquirentes.Arquivo, error) {
	cab := colunas(linhas[0])
	if len(cab) < 10 {
		return nil, errors.New("o cabeçalho do extrato da Rede (EEVD) está incompleto: o arquivo foi cortado")
	}
	if !strings.HasPrefix(strings.ToUpper(cab[9]), versaoEEVD) {
		return nil, fmt.Errorf("o extrato de vendas no débito (EEVD) da Rede é da versão %s: o Nitrous lê a %s. Solicite à Rede ou à sua VAN o EEVD nessa versão", versaoLegivel(cab[9]), versaoEEVD)
	}
	var r leitor
	out := &adquirentes.Arquivo{Adquirente: ID, Codigo: semZeros(cab[1]), Layout: "EEVD-" + versaoEEVD}
	out.DataReferencia = r.Data("00", "data de emissão", cab[2])
	if r.Err != nil {
		return nil, r.Err
	}
	curto := func(reg string) error {
		return fmt.Errorf("registro %s incompleto: o arquivo foi cortado ou não é da versão %s", reg, versaoEEVD)
	}

	type rvDebito struct {
		Bandeira string
		Credito  time.Time // zero = sem data («00000000» ou «01011001»)
	}
	rvs := map[string]rvDebito{}
	type cvd struct{ c []string }
	var cvs []cvd
	trailer := []string(nil)
	indice := adquirentes.NovoIndice()
	for _, l := range linhas[1:] {
		c := colunas(l)
		switch c[0] {
		case "01":
			if len(c) < 14 {
				return nil, curto("01")
			}
			k := grupoRV(c[1], c[4])
			if k == "" {
				return nil, errors.New("registro 01 sem número de RV")
			}
			novo := rvDebito{c[13], r.Data("01", "data de crédito", c[2])}
			if antes, ok := rvs[k]; ok && (antes.Bandeira != novo.Bandeira || !antes.Credito.Equal(novo.Credito)) {
				return nil, errors.New("o extrato da Rede traz o mesmo resumo de vendas (RV) duas vezes com valores diferentes")
			}
			rvs[k] = novo
		case "05":
			if len(c) < 13 { // até a hora da transação (coluna 13)
				return nil, curto("05")
			}
			cvs = append(cvs, cvd{c})
		case "08": // desagendamento de pré-datada
			if len(c) < 10 {
				return nil, curto("08")
			}
			tipo := adquirentes.EvCancelamento
			switch c[7] {
			case "00":
			case "01":
				tipo = adquirentes.EvChargeback
			default:
				return nil, errors.New("registro 08 com motivo de cancelamento desconhecido")
			}
			cancel := r.Valor("08", "valor do cancelamento", c[6])
			data := r.Data("08", "data do crédito", c[8])
			if r.Err != nil {
				return nil, r.Err
			}
			chave := chaveCV(c[1], c[3], c[4])
			if chave == "" || !cancel.IsPositive() {
				continue
			}
			indice.Juntar(adquirentes.Transacao{Chave: chave, Eventos: []adquirentes.Evento{{Tipo: tipo, Chave: "dsg-" + c[8] + "-" + c[7] + "-" + c[6], Valor: cancel, Data: data, Motivo: c[7]}}})
		case "09": // pré-datada liquidada: a parcela única foi paga na data da liquidação
			if len(c) < 9 {
				return nil, curto("09")
			}
			liq, pago := r.Valor("09", "valor liquidado", c[3]), r.Data("09", "data da liquidação", c[2])
			desc, bruto := r.Valor("09", "desconto", c[7]), r.Valor("09", "valor bruto", c[8])
			venc := r.Data("09", "data do vencimento", c[6])
			if r.Err != nil {
				return nil, r.Err
			}
			chave := chaveCV(c[1], c[5], c[4])
			if chave == "" || pago.IsZero() || !liq.IsPositive() {
				continue
			}
			indice.Juntar(adquirentes.Transacao{Chave: chave, Parcelas: []adquirentes.Parcela{{Numero: 1, Bruto: bruto, Liquido: liq, TaxaMDR: desc, Previsao: venc, PagoEm: pago}}})
		case "04":
			trailer = c
		}
	}
	if r.Err != nil {
		return nil, r.Err
	}
	if len(trailer) < 11 {
		return nil, errors.New("o extrato da Rede está incompleto: falta o registro final (04)")
	}
	if adquirentes.Inteiro(trailer[10]) != len(linhas) || trailer[10] == "" {
		return nil, errors.New("o extrato da Rede está incompleto: a quantidade de registros não confere com o total do arquivo (04)")
	}

	vistas := map[string]decimal.Decimal{}
	for _, x := range cvs {
		c := x.c
		if c[11] != "01" { // 01 = acatada
			continue
		}
		grupo := grupoRV(c[1], c[2])
		resumo, ok := rvs[grupo]
		if !ok {
			return nil, errors.New("a venda do registro 05 não tem o resumo de vendas (RV) no arquivo: o arquivo está incompleto")
		}
		bruto, desc, liq := r.Valor("05", "valor bruto", c[4]), r.Valor("05", "desconto", c[5]), r.Valor("05", "valor líquido", c[6])
		credito := r.Data("05", "data do crédito", c[10])
		if r.Err != nil {
			return nil, r.Err
		}
		if liq.IsZero() && bruto.IsPositive() {
			liq = bruto.Sub(desc)
		}
		chave := chaveCV(c[1], c[3], c[9])
		if chave == "" {
			continue
		}
		if b, ok := vistas[chave]; ok {
			if !b.Equal(bruto) {
				return nil, errors.New("o extrato da Rede traz duas vendas diferentes com o mesmo NSU, data e ponto de venda")
			}
			continue
		}
		vistas[chave] = bruto
		if credito.IsZero() { // pré-datada: a data vem do vencimento do RV, quando houver
			credito = resumo.Credito
		}
		t := adquirentes.Transacao{Chave: chave, Capturada: true, Metodo: adquirentes.Debito, Grupo: grupo, NumParcelas: 1, Bruto: bruto,
			Cartao: ultimos4(c[7]), CapturadaEm: adquirentes.DataHora(c[3], c[12])}
		if len(c) > 13 {
			t.Terminal = c[13]
		}
		if len(c) >= 19 {
			t.Bandeira = nomeBandeira(bandeirasDebito, c[18])
		}
		if t.Bandeira == "" {
			t.Bandeira = nomeBandeira(bandeirasDebito, resumo.Bandeira)
		}
		t.Parcelas = []adquirentes.Parcela{{Numero: 1, Bruto: bruto, Liquido: liq, TaxaMDR: taxaDe(bruto, liq), Previsao: credito}}
		indice.Juntar(t)
	}
	out.Transacoes = indice.Itens
	return out, nil
}
