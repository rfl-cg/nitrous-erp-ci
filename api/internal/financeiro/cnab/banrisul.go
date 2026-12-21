package cnab

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// Banrisul (041) em CNAB 400, cobrança com o beneficiário emitindo o boleto (carteiras de 1 caractere).
//
// Nosso número = sequencial de 8 dígitos + dois dígitos (módulo 10 e módulo 11 pesos 2 a 7, regra do "duplo
// dígito" do banco), 10 posições no arquivo e no retorno. Campo livre: produto "2" (cobrança direta) + "1" +
// agência (4) + código do beneficiário (7) + nosso número (8) + "40" + duplo dígito do próprio campo.
// O código do beneficiário tem 13 dígitos: agência (4), código (7) e dois dígitos verificadores.
//
// Posições conferidas contra o projeto eduardokum/laravel-boleto (MIT, Copyright (c) 2016 Eduardo Gusmão; veja
// THIRD_PARTY_NOTICES.md, seção 5A) e contra um retorno de exemplo dele. Sem homologação com arquivo real.
type banrisul400 struct{}

func (banrisul400) Banco() Banco    { return bancoDe("041") }
func (banrisul400) Formato() string { return "cnab400" }

func (banrisul400) ValidarCedente(c Cedente) map[string]string {
	m := validarBasico(c)
	exigeDigitos(m, "convenio", "o código do beneficiário", c.Convenio, 13, 13)
	cart := strings.ToUpper(strings.TrimSpace(c.Carteira))
	switch {
	case len(cart) != 1:
		m["carteira"] = "No Banrisul a carteira tem 1 caractere (ex.: 1)."
	case strings.Contains("RSX", cart):
		m["carteira"] = "As carteiras R, S e X do Banrisul (Office Banking) ainda não são atendidas."
	}
	if len(br.Digits(c.Agencia)) > 4 {
		m["conta_bancaria_id"] = "A agência do Banrisul tem 4 dígitos (sem o dígito)."
	}
	return m
}

// duploDigitoBanrisul calcula os dois dígitos do Banrisul: o primeiro é o módulo 10 do campo; o segundo, o módulo 11
// (pesos 2 a 7) do campo com o primeiro. Se o resto do módulo 11 é 1, o primeiro dígito sobe um (9 vira 0) e o
// segundo é refeito; resto 0 dá 0 e os demais dão 11 - resto.
func duploDigitoBanrisul(campo string) string {
	d1 := Mod10(campo)
	r := resto11(campo+fmt.Sprint(d1), 7)
	if r == 1 {
		d1 = (d1 + 1) % 10
		r = resto11(campo+fmt.Sprint(d1), 7)
	}
	d2 := 0
	if r > 1 {
		d2 = 11 - r
	}
	return fmt.Sprint(d1) + fmt.Sprint(d2)
}

func (banrisul400) NossoNumero(c Cedente, seq int64) (Nosso, error) {
	if seq <= 0 || seq > 99999999 {
		return Nosso{}, fmt.Errorf("a numeração do beneficiário chegou ao limite de 8 dígitos")
	}
	n := fmt.Sprintf("%08d", seq)
	dv := duploDigitoBanrisul(n)
	return Nosso{Sequencial: seq, Arquivo: n + dv, DV: dv, Impresso: n + "-" + dv}, nil
}

func (banrisul400) CampoLivre(c Cedente, n Nosso) (string, error) {
	campo := "21" + zeros(c.Convenio, 13)[:11] + zeros(n.Arquivo, 10)[:8] + "40"
	return campo + duploDigitoBanrisul(campo), nil
}

func (banrisul400) ChaveNosso(s string) string { return chaveZeros(s) }

func (banrisul400) NomeArquivo(r Remessa) string { return nomeRemessa(r) }

func (banrisul400) GerarRemessa(r Remessa) ([]byte, error) {
	h, agora := cabecalho400(r, false)
	h.digitos(27, 39, r.Convenio)
	h.alfa(47, 76, r.Nome)
	h.alfa(77, 79, "041")
	h.alfa(80, 87, "BANRISUL")
	h.data400(95, 100, agora)
	var total decimal.Decimal
	return linhas400T(r, h, func(t Titulo) ([]*registro, error) {
		oc, err := ocorrenciaRemessa400(t.Movimento)
		if err != nil {
			return nil, err
		}
		total = total.Add(t.Valor)
		d := novoRegistro(400)
		d.alfa(1, 1, "1")
		d.digitos(18, 30, r.Convenio)
		d.alfa(38, 62, t.SeuNumero)
		d.digitos(63, 72, t.Nosso.Arquivo)
		d.alfa(108, 108, r.Carteira)
		d.alfa(109, 110, oc)
		d.alfa(111, 120, t.SeuNumero)
		d.data400(121, 126, t.Vencimento)
		d.valor(127, 139, t.Valor)
		d.alfa(140, 142, "041")
		d.alfa(148, 149, "08") // cobrança credenciada
		d.alfa(150, 150, map[bool]string{true: "A", false: "N"}[t.Aceite])
		d.data400(151, 156, t.Emissao)
		d.alfa(157, 158, "00")
		d.alfa(159, 160, "00")
		if t.Movimento == Entrada && t.DiasProtesto > 0 {
			d.alfa(157, 158, "09") // protestar: os dias vão nas posições 370-371
			d.num(370, 371, int64(t.DiasProtesto))
		}
		if t.Movimento == Entrada && t.MultaPct.IsPositive() {
			d.alfa(159, 160, "18") // multa de XX% após o vencimento (posições 322-324)
			d.num(322, 324, t.MultaPct.Mul(decimal.NewFromInt(10)).Round(0).IntPart())
		}
		d.alfa(161, 161, "0")
		d.valor(162, 173, moraPorDia(t.Valor, t.MoraPct))
		tipo, doc := sacado400(t)
		d.alfa(219, 220, tipo)
		d.digitos(221, 234, doc)
		d.alfa(235, 269, t.Pagador.Nome)
		d.alfa(275, 314, t.Pagador.Endereco)
		d.alfa(325, 326, "00")
		d.digitos(327, 334, t.Pagador.CEP)
		d.alfa(335, 349, t.Pagador.Cidade)
		d.alfa(350, 351, t.Pagador.UF)
		return []*registro{d}, nil
	}, func(tr *registro) { tr.valor(28, 40, total) })
}

var ocorrenciasBanrisul = map[string]defOcorrencia{
	"02": {OcConfirmada, "Confirmação de entrada"},
	"03": {OcRejeitada, "Entrada rejeitada"},
	"04": {OcBaixada, "Baixa de título liquidado por edital"},
	"06": {OcLiquidada, "Liquidação normal"},
	"08": {OcLiquidada, "Baixa por pagamento, liquidação pelo saldo"},
	"09": {OcBaixada, "Devolução automática"},
	"10": {OcBaixada, "Baixado conforme instruções"},
	"15": {OcLiquidada, "Pagamento em cartório"},
	"19": {OcProtestada, "Confirmação de instrução de protesto"},
	"23": {OcProtestada, "Confirmação da entrada em cartório"},
	"25": {OcBaixada, "Devolução, liquidado anteriormente"},
	"31": {OcLiquidada, "Título em trânsito pago em cartório"},
	"40": {OcBaixada, "Baixa de títulos protestados"},
}

func (banrisul400) LerRetorno(b []byte) (Retorno, error) {
	return retorno400{banco: "041", nosso: [2]int{63, 72}, motivo: [2]int{383, 392}, ocorrencias: ocorrenciasBanrisul,
		identificar: func(cab linha, ret *Retorno) {
			ret.Convenio, ret.Identifica = cab.texto(27, 39), []string{"convenio"}
		}}.ler(b)
}
