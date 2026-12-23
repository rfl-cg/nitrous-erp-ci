package cnab

import (
	"fmt"
	"strings"
	"time"

	"nitrous/api/internal/platform/br"
)

// bradesco400 é o Bradesco em CNAB 400, cobrança registrada. Nosso número = 11 dígitos com dígito módulo 11
// (base 7) sobre carteira + nosso número; "P" quando o resto é 1. Sem homologação com arquivo real.
type bradesco400 struct{}

func (bradesco400) Banco() Banco {
	for _, b := range Catalogo() {
		if b.Codigo == "237" {
			return b
		}
	}
	return Banco{}
}
func (bradesco400) Formato() string { return "cnab400" }

func (bradesco400) ValidarCedente(c Cedente) map[string]string {
	m := validarBasico(c)
	exigeDigitos(m, "carteira", "a carteira", c.Carteira, 2, 2)
	exigeDigitos(m, "convenio", "o código da empresa no Bradesco", c.Convenio, 1, 20)
	if len(br.Digits(c.Agencia)) > 4 {
		m["conta_bancaria_id"] = "A agência do Bradesco tem 4 dígitos (sem o dígito)."
	} else if len(br.Digits(c.Conta)) > 7 {
		m["conta_bancaria_id"] = "A conta do Bradesco tem até 7 dígitos (sem o dígito)."
	}
	return m
}

func (bradesco400) NossoNumero(c Cedente, seq int64) (Nosso, error) {
	if seq <= 0 || seq > 99999999999 {
		return Nosso{}, fmt.Errorf("a numeração da carteira chegou ao limite de 11 dígitos")
	}
	n := fmt.Sprintf("%011d", seq)
	cart := zeros(c.Carteira, 2)
	dv := ""
	switch r := resto11(cart+n, 7); r {
	case 0:
		dv = "0"
	case 1:
		dv = "P"
	default:
		dv = fmt.Sprint(11 - r)
	}
	return Nosso{Sequencial: seq, Arquivo: n, DV: dv, Impresso: cart + "/" + n + "-" + dv}, nil
}

// CampoLivre: agência (4) + carteira (2) + nosso número (11) + conta (7) + "0".
func (bradesco400) CampoLivre(c Cedente, n Nosso) (string, error) {
	return zeros(c.Agencia, 4) + zeros(c.Carteira, 2) + n.Arquivo + zeros(c.Conta, 7) + "0", nil
}

func (bradesco400) ChaveNosso(s string) string { return chaveZeros(s) }

func (bradesco400) NomeArquivo(r Remessa) string { return nomeRemessa(r) }

func (b bradesco400) GerarRemessa(r Remessa) ([]byte, error) {
	h, agora := cabecalho400(r, true)
	h.digitos(27, 46, r.Convenio)
	h.alfa(47, 76, r.Nome)
	h.alfa(77, 79, "237")
	h.alfa(80, 94, "BRADESCO")
	h.data400(95, 100, agora)
	h.alfa(109, 110, "MX")
	h.num(111, 117, int64(r.Numero))
	return linhas400(r, h, func(t Titulo) ([]*registro, error) {
		oc, err := ocorrenciaRemessa400(t.Movimento)
		if err != nil {
			return nil, err
		}
		d := novoRegistro(400)
		d.alfa(1, 1, "1")
		d.num(2, 6, 0) // agência de débito
		d.alfa(7, 7, "0")
		d.num(8, 12, 0) // razão da conta
		d.num(13, 19, 0)
		d.alfa(20, 20, "0")
		// identificação da empresa no banco: 0 + carteira (3) + agência (5) + conta (7) + dígito (1)
		d.alfa(21, 21, "0")
		d.digitos(22, 24, zeros(r.Carteira, 3))
		d.digitos(25, 29, r.Agencia)
		d.digitos(30, 36, r.Conta)
		d.alfa(37, 37, r.ContaDV)
		d.alfa(38, 62, t.SeuNumero)
		d.num(63, 65, 0)
		if t.MultaPct.IsPositive() {
			d.alfa(66, 66, "2")
			d.valor(67, 70, t.MultaPct)
		} else {
			d.alfa(66, 66, "0")
			d.num(67, 70, 0)
		}
		d.digitos(71, 81, t.Nosso.Arquivo)
		d.alfa(82, 82, t.Nosso.DV)
		d.num(83, 92, 0)
		d.alfa(93, 93, "2") // o cliente emite a papeleta
		d.alfa(94, 94, "N")
		d.alfa(109, 110, oc)
		d.alfa(111, 120, t.SeuNumero)
		d.data400(121, 126, t.Vencimento)
		d.valor(127, 139, t.Valor)
		d.num(140, 142, 0)
		d.num(143, 147, 0)
		d.alfa(148, 149, especie400(t.Especie, "12"))
		d.alfa(150, 150, map[bool]string{true: "A", false: "N"}[t.Aceite])
		d.data400(151, 156, t.Emissao)
		if t.Movimento == Entrada && t.DiasProtesto > 0 {
			d.alfa(157, 158, "06") // protestar: os dias vão na segunda instrução
			d.num(159, 160, int64(t.DiasProtesto))
		} else {
			d.alfa(157, 158, "00")
			d.alfa(159, 160, "00")
		}
		d.valor(161, 173, moraPorDia(t.Valor, t.MoraPct))
		d.data400(174, 179, time.Time{})
		zerosDetalhe400(d) // desconto, IOF e abatimento
		tipo, doc := sacado400(t)
		d.alfa(219, 220, tipo)
		d.digitos(221, 234, doc)
		d.alfa(235, 274, t.Pagador.Nome)
		d.alfa(275, 314, t.Pagador.Endereco)
		d.alfa(315, 326, t.Instrucao1)
		cep := br.Digits(t.Pagador.CEP)
		if len(cep) == 8 {
			d.alfa(327, 331, cep[:5])
			d.alfa(332, 334, cep[5:])
		} else {
			d.alfa(327, 331, "00000")
			d.alfa(332, 334, "000")
		}
		d.alfa(335, 394, strings.TrimSpace(t.Instrucao2))
		return []*registro{d}, nil
	})
}

var ocorrenciasBradesco = map[string]struct {
	tipo Ocorrencia
	nome string
}{
	"02": {OcConfirmada, "Entrada confirmada"},
	"03": {OcRejeitada, "Entrada rejeitada"},
	"06": {OcLiquidada, "Liquidação normal"},
	"09": {OcBaixada, "Baixado automaticamente"},
	"10": {OcBaixada, "Baixado conforme instruções da agência"},
	"15": {OcLiquidada, "Liquidação em cartório"},
	"17": {OcLiquidada, "Liquidação após baixa ou não registrado"},
	"19": {OcProtestada, "Confirmação do recebimento da instrução de protesto"},
	"23": {OcProtestada, "Encaminhado a protesto"},
}

func (bradesco400) LerRetorno(b []byte) (Retorno, error) {
	return retorno400{banco: "237", nosso: [2]int{71, 81}, motivo: [2]int{319, 328}, ocorrencias: ocorrenciasBradesco,
		identificar: func(cab linha, ret *Retorno) {
			ret.Convenio, ret.Identifica = cab.texto(27, 46), []string{"convenio"} // código da empresa no Bradesco
		}}.ler(b)
}
