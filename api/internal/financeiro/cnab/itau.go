package cnab

import (
	"fmt"
	"time"

	"nitrous/api/internal/platform/br"
)

// itau400 é o Itaú em CNAB 400, cobrança registrada. Nosso número = 8 dígitos; o DAC é módulo 10 sobre
// agência + conta + carteira + nosso número (só carteira + nosso número nas carteiras 126, 131, 146, 150 e 168).
// Sem homologação com arquivo real.
type itau400 struct{}

func (itau400) Banco() Banco {
	for _, b := range Catalogo() {
		if b.Codigo == "341" {
			return b
		}
	}
	return Banco{}
}
func (itau400) Formato() string { return "cnab400" }

func (itau400) ValidarCedente(c Cedente) map[string]string {
	m := validarBasico(c)
	exigeDigitos(m, "carteira", "a carteira", c.Carteira, 3, 3)
	if len(br.Digits(c.Agencia)) != 4 || len(br.Digits(c.Conta)) != 5 || len(br.Digits(c.ContaDV)) != 1 {
		m["conta_bancaria_id"] = "No Itaú, a conta bancária precisa de agência com 4 dígitos e conta com 5 dígitos mais o dígito (00000-0)."
	}
	return m
}

func carteiraSemConta(cart string) bool {
	switch cart {
	case "126", "131", "146", "150", "168":
		return true
	}
	return false
}

func (itau400) NossoNumero(c Cedente, seq int64) (Nosso, error) {
	if seq <= 0 || seq > 99999999 {
		return Nosso{}, fmt.Errorf("a numeração da carteira chegou ao limite de 8 dígitos")
	}
	n := fmt.Sprintf("%08d", seq)
	cart := zeros(c.Carteira, 3)
	base := zeros(c.Agencia, 4) + zeros(c.Conta, 5) + cart + n
	if carteiraSemConta(cart) {
		base = cart + n
	}
	dv := fmt.Sprint(Mod10(base))
	return Nosso{Sequencial: seq, Arquivo: n, DV: dv, Impresso: cart + "/" + n + "-" + dv}, nil
}

// CampoLivre: carteira (3) + nosso número (8) + DAC (1) + agência (4) + conta (5) + dígito da conta (1) + "000".
func (itau400) CampoLivre(c Cedente, n Nosso) (string, error) {
	return zeros(c.Carteira, 3) + n.Arquivo + n.DV + zeros(c.Agencia, 4) + zeros(c.Conta, 5) + zeros(c.ContaDV, 1) + "000", nil
}

func (itau400) ChaveNosso(s string) string { return chaveZeros(s) }

func (itau400) NomeArquivo(r Remessa) string { return nomeRemessa(r) }

func (itau400) GerarRemessa(r Remessa) ([]byte, error) {
	h, agora := cabecalho400(r, true)
	h.digitos(27, 30, r.Agencia)
	h.alfa(31, 32, "00")
	h.digitos(33, 37, r.Conta)
	h.alfa(38, 38, r.ContaDV)
	h.alfa(47, 76, r.Nome)
	h.alfa(77, 79, "341")
	h.alfa(80, 94, "BANCO ITAU SA")
	h.data400(95, 100, agora)
	return linhas400(r, h, func(t Titulo) ([]*registro, error) {
		oc, err := ocorrenciaRemessa400(t.Movimento)
		if err != nil {
			return nil, err
		}
		d := novoRegistro(400)
		d.alfa(1, 1, "1")
		d.alfa(2, 3, "02")
		if tipoInscricao(r.Documento) == "1" {
			d.alfa(2, 3, "01")
		}
		d.digitos(4, 17, r.Documento)
		d.digitos(18, 21, r.Agencia)
		d.alfa(22, 23, "00")
		d.digitos(24, 28, r.Conta)
		d.alfa(29, 29, r.ContaDV)
		d.num(34, 37, 0)
		d.alfa(38, 62, t.SeuNumero)
		d.digitos(63, 70, t.Nosso.Arquivo)
		d.num(71, 83, 0)
		d.digitos(84, 86, r.Carteira)
		d.alfa(108, 108, "I")
		d.alfa(109, 110, oc)
		d.alfa(111, 120, t.SeuNumero)
		d.data400(121, 126, t.Vencimento)
		d.valor(127, 139, t.Valor)
		d.alfa(140, 142, "341")
		d.num(143, 147, 0)
		d.alfa(148, 149, especie400(t.Especie, "08"))
		d.alfa(150, 150, map[bool]string{true: "A", false: "N"}[t.Aceite])
		d.data400(151, 156, t.Emissao)
		if t.Movimento == Entrada && t.DiasProtesto > 0 {
			d.alfa(157, 158, "09") // protestar: o prazo vai nas posições 392-393
		} else {
			d.alfa(157, 158, "00")
		}
		d.alfa(159, 160, "00")
		d.valor(161, 173, moraPorDia(t.Valor, t.MoraPct))
		d.data400(174, 179, time.Time{})
		zerosDetalhe400(d) // desconto, IOF e abatimento
		tipo, doc := sacado400(t)
		d.alfa(219, 220, tipo)
		d.digitos(221, 234, doc)
		d.alfa(235, 264, t.Pagador.Nome)
		d.alfa(275, 314, t.Pagador.Endereco)
		d.alfa(315, 326, t.Pagador.Bairro)
		cep := br.Digits(t.Pagador.CEP)
		if len(cep) == 8 {
			d.alfa(327, 334, cep)
		} else {
			d.alfa(327, 334, "00000000")
		}
		d.alfa(335, 349, t.Pagador.Cidade)
		d.alfa(350, 351, t.Pagador.UF)
		d.data400(386, 391, t.Vencimento.AddDate(0, 0, 1))
		d.num(392, 393, int64(t.DiasProtesto))
		if t.Movimento != Entrada || !t.MultaPct.IsPositive() {
			return []*registro{d}, nil
		}
		// a multa do Itaú não cabe no detalhe: vai no registro tipo 2, logo depois dele
		m := novoRegistro(400)
		m.alfa(1, 1, "2")
		m.alfa(2, 2, "2") // percentual
		m.data240(3, 10, t.Vencimento.AddDate(0, 0, 1))
		m.valor(11, 23, t.MultaPct)
		return []*registro{d, m}, nil
	})
}

var ocorrenciasItau = map[string]struct {
	tipo Ocorrencia
	nome string
}{
	"02": {OcConfirmada, "Entrada confirmada"},
	"03": {OcRejeitada, "Entrada rejeitada"},
	"06": {OcLiquidada, "Liquidação normal"},
	"07": {OcLiquidada, "Liquidação parcial"},
	"08": {OcLiquidada, "Liquidação em cartório"},
	"09": {OcBaixada, "Baixa simples"},
	"10": {OcBaixada, "Baixa por ter sido liquidado"},
	"19": {OcProtestada, "Confirmação do recebimento da instrução de protesto"},
}

func (itau400) LerRetorno(b []byte) (Retorno, error) {
	return retorno400{banco: "341", nosso: [2]int{63, 70}, motivo: [2]int{378, 385}, ocorrencias: ocorrenciasItau,
		identificar: func(cab linha, ret *Retorno) {
			ret.Agencia, ret.Conta, ret.Identifica = cab.texto(27, 30), cab.texto(33, 37), []string{"agencia", "conta"}
		}}.ler(b)
}
