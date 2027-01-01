package rede

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/platform/br"
)

// EEVC (vendas no crédito), versão V2.01: registros de posição fixa, identificados pelas três primeiras posições.
// 002 cabeçalho, 004 matriz, 006 RV rotativo (à vista), 008 CV rotativo, 010 RV parcelado sem juros, 012 CV parcelado, 014 parcelas do RV,
// 034 e 035 CV do e-commerce (sem líquido), 028 trailer. Os demais (request, IATA, dólar, AVS, Serasa, SecureCode, ajustes) não entram.

const versaoEEVC = "V2.01"

type rv struct {
	Bandeira string
	Bruto    decimal.Decimal
	Desconto decimal.Decimal
	Liquido  decimal.Decimal
	Credito  time.Time // data de crédito (da 1ª parcela, no parcelado); zero = sem data («00000000» ou «01011001»)
	Parcelas bool
}

type parcRV struct {
	Numero   int
	Bruto    decimal.Decimal
	Desconto decimal.Decimal
	Liquido  decimal.Decimal
	Credito  time.Time
}

func lerEEVC(linhas []string) (*adquirentes.Arquivo, error) {
	cab := linhas[0]
	if len(cab) < 106 {
		return nil, errors.New("o cabeçalho do extrato da Rede (EEVC) está incompleto: o arquivo foi cortado")
	}
	if v := campo(cab, 102, 121); !strings.HasPrefix(strings.ToUpper(v), versaoEEVC) {
		return nil, fmt.Errorf("o extrato de vendas no crédito (EEVC) da Rede é da versão %s: o Nitrous lê a %s. Solicite à Rede ou à sua VAN o EEVC nessa versão", versaoLegivel(v), versaoEEVC)
	}
	var r leitor
	out := &adquirentes.Arquivo{Adquirente: ID, Codigo: semZeros(campo(cab, 78, 86)), Layout: "EEVC-" + versaoEEVC}
	out.DataReferencia = r.D(cab, "002", "data de emissão", 4, 11)
	if r.Err != nil {
		return nil, r.Err
	}

	rvs := map[string]rv{}
	parcs := map[string][]parcRV{}
	type cv struct {
		tipo string
		l    string
	}
	var cvs []cv
	trailer := ""
	for _, l := range linhas[1:] {
		if len(l) < 3 {
			continue
		}
		switch l[:3] {
		case "006", "010":
			if len(l) < 137 {
				return nil, fmt.Errorf("registro %s (resumo de vendas) incompleto: o arquivo foi cortado ou não é da versão %s", l[:3], versaoEEVC)
			}
			k := grupoRV(campo(l, 4, 12), campo(l, 13, 21))
			novo := rv{Bandeira: campo(l, 137, 137), Bruto: r.V(l, l[:3], "valor bruto", 54, 68), Desconto: r.V(l, l[:3], "desconto", 99, 113), Liquido: r.V(l, l[:3], "valor líquido", 114, 128),
				Credito: r.D(l, l[:3], "data de crédito", 129, 136), Parcelas: l[:3] == "010"}
			if k == "" {
				return nil, fmt.Errorf("registro %s sem número de RV", l[:3])
			}
			if antes, ok := rvs[k]; ok && (!antes.Bruto.Equal(novo.Bruto) || !antes.Liquido.Equal(novo.Liquido) || !antes.Credito.Equal(novo.Credito)) {
				return nil, errors.New("o extrato da Rede traz o mesmo resumo de vendas (RV) duas vezes com valores diferentes")
			}
			rvs[k] = novo
		case "014":
			if len(l) < 92 {
				return nil, fmt.Errorf("registro 014 (parcela do RV) incompleto: o arquivo foi cortado ou não é da versão %s", versaoEEVC)
			}
			k := grupoRV(campo(l, 4, 12), campo(l, 13, 21))
			n := adquirentes.Inteiro(campo(l, 38, 39))
			if k == "" || n < 1 {
				return nil, errors.New("registro 014 sem número de RV ou de parcela")
			}
			novo := parcRV{Numero: n, Bruto: r.V(l, "014", "valor da parcela", 40, 54), Desconto: r.V(l, "014", "desconto da parcela", 55, 69), Liquido: r.V(l, "014", "valor líquido da parcela", 70, 84), Credito: r.D(l, "014", "data de crédito", 85, 92)}
			repetida := false
			for _, p := range parcs[k] {
				if p.Numero == n {
					if !p.Bruto.Equal(novo.Bruto) || !p.Liquido.Equal(novo.Liquido) || !p.Credito.Equal(novo.Credito) {
						return nil, errors.New("o extrato da Rede traz a mesma parcela de um RV duas vezes com valores diferentes")
					}
					repetida = true
				}
			}
			if !repetida {
				parcs[k] = append(parcs[k], novo)
			}
		case "008":
			if len(l) < 218 {
				return nil, fmt.Errorf("registro 008 (venda) incompleto: o arquivo foi cortado ou não é da versão %s", versaoEEVC)
			}
			cvs = append(cvs, cv{"008", l})
		case "012":
			if len(l) < 250 {
				return nil, fmt.Errorf("registro 012 (venda parcelada) incompleto: o arquivo foi cortado ou não é da versão %s", versaoEEVC)
			}
			cvs = append(cvs, cv{"012", l})
		case "034", "035":
			if len(l) < 78 {
				return nil, fmt.Errorf("registro %s (venda do e-commerce) incompleto: o arquivo foi cortado ou não é da versão %s", l[:3], versaoEEVC)
			}
			cvs = append(cvs, cv{l[:3], l})
		case "028":
			trailer = l
		}
	}
	if r.Err != nil {
		return nil, r.Err
	}
	if len(trailer) < 13 {
		return nil, errors.New("o extrato da Rede está incompleto: falta o registro final (028)")
	}
	// Quantidade de registros (8 a 13): o manual diz que inclui cabeçalho, trailer e cabeçalho de grupo, isto é, todas as linhas.
	if campo(trailer, 8, 13) != fmt.Sprintf("%06d", len(linhas)) {
		return nil, errors.New("o extrato da Rede está incompleto: a quantidade de registros não confere com o trailer (028)")
	}

	// E-commerce (034 e 035): quantas vendas e quanto somam em cada RV, para dar os centavos que sobram do rateio à última venda.
	type soma struct {
		n     int
		bruto decimal.Decimal
	}
	ec := map[string]soma{}
	for _, c := range cvs {
		if c.tipo == "034" || c.tipo == "035" {
			g := grupoRV(campo(c.l, 4, 12), campo(c.l, 13, 21))
			x := ec[g]
			x.n++
			x.bruto = x.bruto.Add(r.V(c.l, c.tipo, "valor da venda", 30, 44))
			ec[g] = x
		}
	}
	if r.Err != nil {
		return nil, r.Err
	}
	visto := map[string]int{}                      // vendas do e-commerce já lidas, por RV
	alocadoDesc := map[string]decimal.Decimal{}    // desconto do RV (034) já rateado
	alocadoParc := map[string][2]decimal.Decimal{} // bruto e desconto da parcela do RV (035) já rateados, por RV e parcela

	indice := adquirentes.NovoIndice()
	vistas := map[string]decimal.Decimal{}
	for _, c := range cvs {
		l := c.l
		pv, rvn := campo(l, 4, 12), campo(l, 13, 21)
		grupo := grupoRV(pv, rvn)
		resumo, ok := rvs[grupo]
		if !ok {
			return nil, fmt.Errorf("a venda do registro %s não tem o resumo de vendas (RV) no arquivo: o arquivo está incompleto", c.tipo)
		}
		dataCV := campo(l, 22, 29)
		t := adquirentes.Transacao{Capturada: true, Metodo: adquirentes.Credito, Grupo: grupo, NumParcelas: 1}
		var nsu, bandeira string
		var bruto decimal.Decimal
		switch c.tipo {
		case "008", "012":
			status, hora, aut, ref := campo(l, 84, 86), "", "", ""
			if c.tipo == "008" {
				nsu, bruto, hora, aut, ref = campo(l, 87, 98), r.V(l, "008", "valor da venda", 38, 52), campo(l, 133, 138), campo(l, 127, 132), campo(l, 99, 111)
				t.Terminal, bandeira = campo(l, 219, 226), campo(l, 230, 230)
			} else {
				nsu, bruto, hora, aut, ref = campo(l, 89, 100), r.V(l, "012", "valor da venda", 38, 52), campo(l, 135, 140), campo(l, 129, 134), campo(l, 101, 113)
				t.Terminal, bandeira = campo(l, 251, 258), campo(l, 262, 262)
			}
			if !br.SoZeros(status) { // 0 = CV/NSU OK; qualquer outro é venda rejeitada
				continue
			}
			t.Cartao, t.Autorizacao, t.RefExterna = ultimos4(campo(l, 68, 83)), aut, ref
			t.CapturadaEm = adquirentes.DataHora(dataCV, hora)
			t.Chave = chaveCV(pv, dataCV, nsu)
			t.Bruto = bruto
			if c.tipo == "008" {
				liq := r.V(l, "008", "valor líquido", 204, 218)
				if liq.IsZero() && bruto.IsPositive() {
					liq = bruto.Sub(r.V(l, "008", "desconto", 112, 126))
				}
				t.Parcelas = []adquirentes.Parcela{{Numero: 1, Bruto: bruto, Liquido: liq, TaxaMDR: taxaDe(bruto, liq), Previsao: resumo.Credito}}
			} else {
				n := adquirentes.Inteiro(campo(l, 87, 88))
				if n < 1 {
					return nil, errors.New("registro 012 sem número de parcelas")
				}
				t.NumParcelas = n
				liq1, liqN := r.V(l, "012", "líquido da 1ª parcela", 221, 235), r.V(l, "012", "líquido das demais parcelas", 236, 250)
				base := bruto.Div(decimal.NewFromInt(int64(n))).Truncate(2)
				for k := 1; k <= n; k++ {
					bk, lk := base, liqN
					if k == 1 { // a 1ª parcela absorve os centavos que sobram da divisão
						bk, lk = bruto.Sub(base.Mul(decimal.NewFromInt(int64(n-1)))), liq1
					}
					p := adquirentes.Parcela{Numero: k, Bruto: bk, Liquido: lk, TaxaMDR: taxaDe(bk, lk)}
					p.Previsao = previsaoParcela(parcs[grupo], k, resumo)
					t.Parcelas = append(t.Parcelas, p)
				}
			}
		default: // 034 e 035: o e-commerce não traz o líquido; a taxa é o rateio do desconto do RV pelo valor da venda
			nsu, bruto = campo(l, 61, 72), r.V(l, c.tipo, "valor da venda", 30, 44)
			t.Cartao, t.Autorizacao = ultimos4(campo(l, 45, 60)), campo(l, 73, 78)
			t.RefExterna = campo(l, 99, 128)
			if t.RefExterna == "" {
				t.RefExterna = campo(l, 79, 98) // TID
			}
			t.CapturadaEm = adquirentes.DataDMA(dataCV)
			t.Chave = chaveCV(pv, dataCV, nsu)
			t.Bruto = bruto
			if !resumo.Bruto.IsPositive() {
				return nil, fmt.Errorf("o resumo de vendas (RV) da venda do registro %s não tem valor: o arquivo está incompleto", c.tipo)
			}
			visto[grupo]++
			ultima := visto[grupo] == ec[grupo].n && ec[grupo].bruto.Equal(resumo.Bruto) // as vendas cobrem o RV: o resto dos centavos fica com a última
			if c.tipo == "034" {
				desc := resumo.Desconto.Mul(bruto).Div(resumo.Bruto).Round(2)
				if ultima {
					desc = resumo.Desconto.Sub(alocadoDesc[grupo])
				}
				alocadoDesc[grupo] = alocadoDesc[grupo].Add(desc)
				t.Parcelas = []adquirentes.Parcela{{Numero: 1, Bruto: bruto, Liquido: bruto.Sub(desc), TaxaMDR: desc, Previsao: resumo.Credito}}
			} else {
				ps := parcs[grupo]
				if len(ps) == 0 {
					return nil, errors.New("a venda parcelada do e-commerce (035) não tem as parcelas (014) do RV no arquivo")
				}
				t.NumParcelas = len(ps)
				for _, pr := range ps {
					bk := pr.Bruto.Mul(bruto).Div(resumo.Bruto).Round(2)
					dk := pr.Desconto.Mul(bruto).Div(resumo.Bruto).Round(2)
					k := fmt.Sprintf("%s|%d", grupo, pr.Numero)
					if ultima {
						bk, dk = pr.Bruto.Sub(alocadoParc[k][0]), pr.Desconto.Sub(alocadoParc[k][1])
					}
					alocadoParc[k] = [2]decimal.Decimal{alocadoParc[k][0].Add(bk), alocadoParc[k][1].Add(dk)}
					t.Parcelas = append(t.Parcelas, adquirentes.Parcela{Numero: pr.Numero, Bruto: bk, Liquido: bk.Sub(dk), TaxaMDR: dk, Previsao: pr.Credito})
				}
			}
		}
		if r.Err != nil {
			return nil, r.Err
		}
		t.Bandeira = nomeBandeira(bandeirasCredito, bandeira)
		if t.Bandeira == "" {
			t.Bandeira = nomeBandeira(bandeirasCredito, resumo.Bandeira)
		}
		if t.Chave == "" { // venda manual (NSU zerado): sem chave, não há como juntar com cancelamento nem pagamento
			continue
		}
		if b, ok := vistas[t.Chave]; ok {
			if !b.Equal(bruto) {
				return nil, errors.New("o extrato da Rede traz duas vendas diferentes com o mesmo NSU, data e ponto de venda")
			}
			continue
		}
		vistas[t.Chave] = bruto
		indice.Juntar(t)
	}
	out.Transacoes = indice.Itens
	return out, nil
}

// previsaoParcela é a data de crédito da parcela k do RV: a do registro 014; sem ele, a do RV (só a 1ª parcela).
func previsaoParcela(ps []parcRV, k int, resumo rv) time.Time {
	for _, p := range ps {
		if p.Numero == k {
			return p.Credito
		}
	}
	if k == 1 {
		return resumo.Credito
	}
	return time.Time{}
}
