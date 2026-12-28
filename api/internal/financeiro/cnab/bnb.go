package cnab

import (
	"fmt"
	"strings"
	"time"

	"nitrous/api/internal/platform/br"
)

// Banco do Nordeste (004) em CNAB 400, cobrança simples com registro (carteira 21).
//
// Nosso número = sequencial de 7 dígitos + dígito módulo 11 (pesos 2 a 9; resto 0 e 1 viram 0), 8 posições no
// arquivo e no retorno. Campo livre: agência (4) + conta (7) + dígito da conta (1) + nosso número (8) + carteira
// (2) + "000". O retorno não traz a data de crédito: vale a data da ocorrência.
//
// Posições conferidas contra o projeto eduardokum/laravel-boleto (MIT, Copyright (c) 2016 Eduardo Gusmão; veja
// THIRD_PARTY_NOTICES.md, seção 5A) e contra um retorno de exemplo dele. Sem homologação com arquivo real. O motivo
// de rejeição do retorno não foi localizado: fica em branco.
type bnb400 struct{}

func (bnb400) Banco() Banco    { return bancoDe("004") }
func (bnb400) Formato() string { return "cnab400" }

func (bnb400) ValidarCedente(c Cedente) map[string]string {
	m := validarBasico(c)
	if strings.TrimSpace(c.Carteira) != "21" {
		m["carteira"] = "No Banco do Nordeste a carteira é 21 (cobrança simples com registro)."
	}
	if len(br.Digits(c.Agencia)) != 4 || len(br.Digits(c.Conta)) > 7 {
		m["conta_bancaria_id"] = "No Banco do Nordeste, a conta bancária precisa de agência com 4 dígitos e conta de até 7 dígitos mais o dígito."
	}
	return m
}

func (bnb400) NossoNumero(c Cedente, seq int64) (Nosso, error) {
	if seq <= 0 || seq > 9999999 {
		return Nosso{}, fmt.Errorf("a numeração da carteira chegou ao limite de 7 dígitos")
	}
	n := fmt.Sprintf("%07d", seq)
	dv := fmt.Sprint(mod11Zero(n, 9))
	return Nosso{Sequencial: seq, Arquivo: n + dv, DV: dv, Impresso: n + "-" + dv}, nil
}

func (bnb400) CampoLivre(c Cedente, n Nosso) (string, error) {
	return zeros(c.Agencia, 4) + zeros(c.Conta, 7) + zeros(c.ContaDV, 1) + zeros(n.Arquivo, 8) + zeros(c.Carteira, 2) + "000", nil
}

func (bnb400) ChaveNosso(s string) string { return chaveZeros(s) }

func (bnb400) NomeArquivo(r Remessa) string { return nomeRemessa(r) }

func especieBNB(e string) string {
	switch strings.ToUpper(e) {
	case "NP":
		return "02"
	case "RC":
		return "05"
	}
	return "01" // duplicata (mercantil e de serviço)
}

func (bnb400) GerarRemessa(r Remessa) ([]byte, error) {
	h, agora := cabecalho400(r, true)
	h.digitos(27, 30, r.Agencia)
	h.alfa(31, 32, "00")
	h.digitos(33, 39, r.Conta)
	h.alfa(40, 40, r.ContaDV)
	h.alfa(47, 76, r.Nome)
	h.alfa(77, 79, "004")
	h.alfa(80, 94, "B.DO NORDESTE")
	h.data400(95, 100, agora)
	return linhas400(r, h, func(t Titulo) ([]*registro, error) {
		oc, err := ocorrenciaRemessa400(t.Movimento)
		if err != nil {
			return nil, err
		}
		d := novoRegistro(400)
		d.alfa(1, 1, "1")
		d.digitos(18, 21, r.Agencia)
		d.alfa(22, 23, "00")
		d.digitos(24, 30, r.Conta)
		d.alfa(31, 31, r.ContaDV)
		if t.Movimento == Entrada {
			d.num(32, 33, t.MultaPct.Round(0).IntPart()) // só percentual inteiro
		} else {
			d.num(32, 33, 0)
		}
		d.alfa(38, 62, t.SeuNumero)
		d.digitos(63, 70, t.Nosso.Arquivo)
		d.num(71, 80, 0)
		d.num(81, 86, 0)
		d.num(87, 99, 0)
		d.alfa(108, 108, "4") // carteira 21
		d.alfa(109, 110, oc)
		d.alfa(111, 120, t.SeuNumero)
		d.data400(121, 126, t.Vencimento)
		d.valor(127, 139, t.Valor)
		d.alfa(140, 142, "004")
		d.num(143, 146, 0)
		d.alfa(148, 149, especieBNB(t.Especie))
		d.alfa(150, 150, map[bool]string{true: "A", false: "N"}[t.Aceite])
		d.data400(151, 156, t.Emissao)
		d.num(157, 160, 0)
		d.valor(161, 173, moraPorDia(t.Valor, t.MoraPct))
		d.data400(174, 179, time.Time{})
		zerosDetalhe400(d) // desconto, IOF e abatimento
		tipo, doc := sacado400(t)
		d.alfa(219, 220, tipo)
		d.digitos(221, 234, doc)
		d.alfa(235, 274, t.Pagador.Nome)
		d.alfa(275, 314, t.Pagador.Endereco)
		d.alfa(315, 326, t.Pagador.Bairro)
		if cep := br.Digits(t.Pagador.CEP); len(cep) == 8 {
			d.alfa(327, 331, cep[:5])
			d.alfa(332, 334, cep[5:])
		} else {
			d.alfa(327, 331, "00000")
			d.alfa(332, 334, "000")
		}
		d.alfa(335, 349, t.Pagador.Cidade)
		d.alfa(350, 351, t.Pagador.UF)
		d.alfa(392, 393, "99") // sem protesto
		if t.Movimento == Entrada && t.DiasProtesto > 0 {
			d.num(392, 393, int64(t.DiasProtesto))
		}
		d.alfa(394, 394, "0")
		return []*registro{d}, nil
	})
}

var ocorrenciasBNB = map[string]defOcorrencia{
	"02": {OcConfirmada, "Entrada confirmada"},
	"06": {OcLiquidada, "Liquidação normal"},
	"07": {OcLiquidada, "Pagamento por conta"},
	"08": {OcLiquidada, "Pagamento por cartório"},
	"09": {OcBaixada, "Baixa simples"},
	"10": {OcProtestada, "Devolvido, protestado"},
	"15": {OcBaixada, "Baixa automática"},
	"19": {OcProtestada, "Confirmação do recebimento da instrução de protesto"},
	"51": {OcRejeitada, "Entrada rejeitada"},
}

func (bnb400) LerRetorno(b []byte) (Retorno, error) {
	return retorno400{banco: "004", nosso: [2]int{63, 70}, motivo: [2]int{0, 0}, ocorrencias: ocorrenciasBNB, creditoNaOcorrencia: true,
		identificar: func(cab linha, ret *Retorno) {
			ret.Agencia, ret.Conta, ret.Identifica = cab.texto(27, 30), cab.texto(33, 39), []string{"agencia", "conta"}
		}}.ler(b)
}
