package rede

import (
	"errors"
	"fmt"
	"strings"

	"nitrous/api/internal/adquirentes"
)

// EEFI (extrato financeiro), versão 3.01: o que a Rede credita e debita no dia útil seguinte. Registros lidos: 030 cabeçalho, 034 crédito
// por RV e parcela, 036 antecipação (RAV), 037 totalizador de créditos (o depósito do dia), 035 ajuste Net e 038 débito via banco (cancelamento
// e chargeback de uma venda), 052 trailer. Débitos pendentes e liquidados (044, 045), desagendamentos (049), ajustes a crédito (043),
// Serasa, AVS e SecureCode não entram: repetem ou não ligam a uma venda.

const versaoEEFI = "3.01"

func lerEEFI(linhas []string) (*adquirentes.Arquivo, error) {
	cab := linhas[0]
	if len(cab) < 109 {
		return nil, errors.New("o cabeçalho do extrato da Rede (EEFI) está incompleto: o arquivo foi cortado")
	}
	if v := campo(cab, 106, 125); !strings.HasPrefix(strings.TrimLeft(strings.ToUpper(v), "V"), versaoEEFI) {
		return nil, fmt.Errorf("o extrato financeiro (EEFI) da Rede é da versão %s: o Nitrous lê a %s. Solicite à Rede ou à sua VAN o EEFI nessa versão", versaoLegivel(v), versaoEEFI)
	}
	var r leitor
	out := &adquirentes.Arquivo{Adquirente: ID, Codigo: semZeros(campo(cab, 82, 90)), Layout: "EEFI-" + versaoEEFI}
	out.DataReferencia = r.D(cab, "030", "data de emissão", 4, 11)
	if r.Err != nil {
		return nil, r.Err
	}

	curto := func(reg string) error {
		return fmt.Errorf("registro %s incompleto: o arquivo foi cortado ou não é da versão %s", reg, versaoEEFI)
	}
	trailer := ""
	pagamentos := map[string]adquirentes.Pagamento{}
	liquidadas := map[string]adquirentes.Liquidacao{}
	indice := adquirentes.NovoIndice()
	for _, l := range linhas[1:] {
		if len(l) < 3 {
			continue
		}
		switch l[:3] {
		case "034": // crédito (ordem de crédito) de um RV ou de uma parcela dele
			if len(l) < 140 {
				return nil, curto("034")
			}
			if !creditoPago(campo(l, 130, 131)) {
				continue
			}
			pvOrig := campo(l, 132, 140)
			if semZeros(pvOrig) == "" {
				pvOrig = campo(l, 4, 12)
			}
			num, err := numeroParcela(campo(l, 125, 129), campo(l, 94, 94) == "1" || campo(l, 94, 94) == "01")
			if err != nil {
				return nil, err
			}
			data := r.D(l, "034", "data do lançamento", 24, 31)
			grupo := grupoRV(pvOrig, campo(l, 76, 84))
			if grupo == "" || data.IsZero() {
				return nil, errors.New("registro 034 sem número de RV ou sem data do lançamento")
			}
			lq := adquirentes.Liquidacao{Grupo: grupo, Numero: num, Data: data,
				PagamentoChave: chavePagamento("", campo(l, 4, 12), campo(l, 24, 31), campo(l, 48, 50), campo(l, 51, 56), campo(l, 57, 67))}
			if err := adquirentes.JuntarLiquidacao(liquidadas, lq, "Rede"); err != nil {
				return nil, err
			}
		case "036": // antecipação do RV
			if len(l) < 151 {
				return nil, curto("036")
			}
			pvOrig := campo(l, 143, 151)
			if semZeros(pvOrig) == "" {
				pvOrig = campo(l, 4, 12)
			}
			num, err := numeroParcela(campo(l, 108, 112), true)
			if err != nil {
				return nil, err
			}
			data := r.D(l, "036", "data do lançamento", 24, 31)
			grupo := grupoRV(pvOrig, campo(l, 68, 76))
			if grupo == "" || data.IsZero() {
				return nil, errors.New("registro 036 sem número de RV ou sem data do lançamento")
			}
			lq := adquirentes.Liquidacao{Grupo: grupo, Numero: num, Data: data, Antecipada: true,
				PagamentoChave: chavePagamento("rav-", campo(l, 4, 12), campo(l, 24, 31), campo(l, 48, 50), campo(l, 51, 56), campo(l, 57, 67))}
			if err := adquirentes.JuntarLiquidacao(liquidadas, lq, "Rede"); err != nil {
				return nil, err
			}
		case "037": // totalizador: o depósito do dia (normal) e o das antecipações
			if len(l) < 94 {
				return nil, curto("037")
			}
			pv, banco, ag, conta := campo(l, 4, 12), campo(l, 44, 46), campo(l, 47, 52), campo(l, 53, 63)
			normal := adquirentes.Pagamento{Data: r.D(l, "037", "data do crédito", 20, 27), Valor: r.V(l, "037", "valor do crédito", 28, 42)}
			normal.Chave, normal.Banco, normal.Agencia, normal.Conta = chavePagamento("", pv, campo(l, 20, 27), banco, ag, conta), semZeros(banco), semZeros(ag), semZeros(conta)
			antec := adquirentes.Pagamento{Data: r.D(l, "037", "data do crédito antecipado", 72, 79), Valor: r.V(l, "037", "valor antecipado", 80, 94)}
			antec.Chave, antec.Banco, antec.Agencia, antec.Conta = chavePagamento("rav-", pv, campo(l, 72, 79), banco, ag, conta), normal.Banco, normal.Agencia, normal.Conta
			if r.Err != nil {
				return nil, r.Err
			}
			for _, p := range []adquirentes.Pagamento{normal, antec} {
				if !p.Valor.IsPositive() || p.Data.IsZero() {
					continue
				}
				if antes, ok := pagamentos[p.Chave]; ok {
					if !antes.Valor.Equal(p.Valor) {
						return nil, errors.New("o extrato da Rede traz o mesmo depósito duas vezes com valores diferentes")
					}
					continue
				}
				pagamentos[p.Chave] = p
				out.Pagamentos = append(out.Pagamentos, p)
			}
		case "038": // débito via banco
			if len(l) < 233 {
				return nil, curto("038")
			}
			tipo := tipoEvento(campo(l, 100, 101))
			if tipo == "" {
				continue
			}
			valor := r.V(l, "038", "valor do débito", 32, 46)
			pedido := r.V(l, "038", "valor do cancelamento solicitado", 175, 189)
			dataEmissao := r.D(l, "038", "data da emissão", 24, 31)
			if r.Err != nil {
				return nil, r.Err
			}
			chave := chaveCV(campo(l, 205, 213), campo(l, 214, 221), campo(l, 222, 233))
			if chave == "" || !valor.IsPositive() {
				continue // sem NSU a Rede não diz de que venda é o débito
			}
			ev := adquirentes.Evento{Tipo: tipo, Chave: "od-" + semZeros(campo(l, 13, 23)) + "-" + campo(l, 100, 101), Valor: valor, Data: dataEmissao, Motivo: campo(l, 100, 101)}
			if tipo == adquirentes.EvCancelamento {
				if pedido.IsPositive() {
					ev.Valor = pedido
				}
				ev.Cobrado = valor
			}
			indice.Juntar(adquirentes.Transacao{Chave: chave, Eventos: []adquirentes.Evento{ev}})
		case "035": // ajuste Net: o débito sai dos créditos futuros
			if len(l) < 170 {
				return nil, curto("035")
			}
			if campo(l, 170, 170) != "N" { // D = desagendamento de parcela, que não é cancelamento de venda
				continue
			}
			if len(l) < 250 {
				return nil, curto("035")
			}
			tipo := tipoEvento(campo(l, 46, 47))
			if tipo == "" {
				continue
			}
			valor := r.V(l, "035", "valor do ajuste", 30, 44)
			pedido := r.V(l, "035", "valor do cancelamento solicitado", 224, 238)
			data := r.D(l, "035", "data do ajuste", 22, 29)
			if r.Err != nil {
				return nil, r.Err
			}
			chave := chaveCV(campo(l, 138, 146), campo(l, 92, 99), campo(l, 239, 250))
			if chave == "" || !valor.IsPositive() {
				continue
			}
			ev := adquirentes.Evento{Tipo: tipo, Chave: "net-" + semZeros(campo(l, 13, 21)) + "-" + campo(l, 22, 29) + "-" + campo(l, 46, 47), Valor: valor, Data: data, Cobranca: data, Motivo: campo(l, 46, 47)}
			if tipo == adquirentes.EvCancelamento {
				if pedido.IsPositive() {
					ev.Valor = pedido
				}
				ev.Cobrado = valor
			}
			indice.Juntar(adquirentes.Transacao{Chave: chave, Eventos: []adquirentes.Evento{ev}})
		case "052":
			trailer = l
		}
	}
	if r.Err != nil {
		return nil, r.Err
	}
	if len(trailer) < 13 {
		return nil, errors.New("o extrato da Rede está incompleto: falta o registro final (052)")
	}
	if campo(trailer, 8, 13) != fmt.Sprintf("%06d", len(linhas)) {
		return nil, errors.New("o extrato da Rede está incompleto: a quantidade de registros não confere com o trailer (052)")
	}
	out.Transacoes = indice.Itens
	for _, lq := range liquidadas {
		out.Liquidacoes = append(out.Liquidacoes, lq)
	}
	adquirentes.OrdenarLiquidacoes(out.Liquidacoes)
	return out, nil
}

// numeroParcela lê «XX/XX» (parcela/total); em branco só vale para crédito à vista.
func numeroParcela(s string, vista bool) (int, error) {
	n := adquirentes.Inteiro(strings.SplitN(s, "/", 2)[0])
	if n >= 1 {
		return n, nil
	}
	if s == "" && vista {
		return 1, nil
	}
	return 0, errors.New("registro de crédito parcelado sem o número da parcela")
}
