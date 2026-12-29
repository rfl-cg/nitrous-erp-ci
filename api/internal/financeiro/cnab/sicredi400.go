package cnab

import (
	"time"

	"github.com/shopspring/decimal"
)

// Sicredi (748) em CNAB 400, cobrança simples com registro. O nosso número, o campo livre e a configuração são os
// do CNAB 240 (a numeração é a mesma nos dois formatos); muda só o arquivo.
//
// Header: código do beneficiário (27-31) e CNPJ (32-45); data em AAAAMMDD (95-102); versão "2.00" (391-394).
// Detalhe: nosso número em 48-56; tipo de cobrança, carteira e impressão "A" (simples, normal); emissão pelo
// beneficiário ("B", byte 2 a 9). Retorno: nosso número em 48-62, motivo em 319-328 e data de crédito em 329-336
// (AAAAMMDD).
//
// Posições conferidas contra o projeto eduardokum/laravel-boleto (MIT, Copyright (c) 2016 Eduardo Gusmão; veja
// THIRD_PARTY_NOTICES.md, seção 5A) e contra um retorno de exemplo dele; os manuais do banco não foram consultados.
// Sem homologação com arquivo real.
type sicredi400 struct{ sicredi240 }

func (sicredi400) Formato() string { return "cnab400" }

func especieSicredi400(e string) string {
	switch e {
	case "DS":
		return "J"
	case "NP":
		return "C"
	case "RC":
		return "G"
	}
	return "A"
}

func (sicredi400) GerarRemessa(r Remessa) ([]byte, error) {
	h, agora := cabecalho400(r, true)
	h.digitos(27, 31, r.Convenio)
	h.digitos(32, 45, r.Documento)
	h.alfa(77, 79, "748")
	h.alfa(80, 94, "SICREDI")
	h.alfa(95, 102, agora.Format("20060102"))
	h.num(111, 117, int64(r.Numero))
	h.alfa(391, 394, "2.00")
	arq, err := linhas400T(r, h, func(t Titulo) ([]*registro, error) {
		oc, err := ocorrenciaRemessa400(t.Movimento)
		if err != nil {
			return nil, err
		}
		d := novoRegistro(400)
		d.alfa(1, 1, "1")
		d.alfa(2, 4, "AAA") // cobrança simples, carteira simples, impressão normal
		d.alfa(17, 19, "AAA")
		d.digitos(48, 56, t.Nosso.Arquivo)
		d.alfa(63, 70, agora.Format("20060102"))
		d.alfa(72, 72, "N")
		d.alfa(74, 74, "B") // o beneficiário emite o boleto
		d.num(83, 92, 0)
		if t.Movimento == Entrada {
			d.valor(93, 96, t.MultaPct)
		} else {
			d.num(93, 96, 0)
		}
		d.alfa(109, 110, oc)
		d.alfa(111, 120, t.SeuNumero)
		d.data400(121, 126, t.Vencimento)
		d.valor(127, 139, t.Valor)
		d.alfa(149, 149, especieSicredi400(t.Especie))
		d.alfa(150, 150, map[bool]string{true: "A", false: "N"}[t.Aceite])
		d.data400(151, 156, t.Emissao)
		d.alfa(157, 160, "0000")
		if t.Movimento == Entrada && t.DiasProtesto > 0 {
			d.alfa(157, 158, "06")
			d.num(159, 160, int64(t.DiasProtesto))
		}
		d.valor(161, 173, moraPorDia(t.Valor, t.MoraPct))
		d.data400(174, 179, time.Time{})
		d.valor(180, 192, decimal.Zero)
		d.valor(193, 205, decimal.Zero)
		d.valor(206, 218, decimal.Zero)
		if tipo, doc := sacado400(t); tipo == "02" {
			d.alfa(219, 220, "20")
			d.digitos(221, 234, doc)
		} else {
			d.alfa(219, 220, "10")
			d.digitos(221, 234, doc)
		}
		d.alfa(235, 274, t.Pagador.Nome)
		d.alfa(275, 314, t.Pagador.Endereco)
		d.alfa(315, 319, "00000")
		d.alfa(320, 325, "000000")
		d.digitos(327, 334, t.Pagador.CEP)
		d.alfa(335, 339, "00000")
		return []*registro{d}, nil
	}, func(tr *registro) {
		tr.alfa(2, 2, "1")
		tr.alfa(3, 5, "748")
		tr.digitos(6, 10, r.Convenio)
	})
	return arq, err
}

var ocorrenciasSicredi400 = map[string]defOcorrencia{
	"02": {OcConfirmada, "Entrada confirmada"},
	"03": {OcRejeitada, "Entrada rejeitada"},
	"24": {OcRejeitada, "Entrada rejeitada por CEP irregular"},
	"06": {OcLiquidada, "Liquidação normal"},
	"15": {OcLiquidada, "Liquidação em cartório"},
	"17": {OcLiquidada, "Liquidação após baixa"},
	"09": {OcBaixada, "Baixado automaticamente via arquivo"},
	"10": {OcBaixada, "Baixado conforme instruções da cooperativa"},
	"19": {OcProtestada, "Confirmação do recebimento da instrução de protesto"},
	"23": {OcProtestada, "Entrada de título em cartório"},
}

func (sicredi400) LerRetorno(b []byte) (Retorno, error) {
	return retorno400{banco: "748", nosso: [2]int{48, 62}, motivo: [2]int{319, 328}, ocorrencias: ocorrenciasSicredi400,
		credito: func(l linha) time.Time {
			t, err := time.Parse("20060102", l.pos(329, 336))
			if err != nil {
				return time.Time{}
			}
			return t
		},
		identificar: func(cab linha, ret *Retorno) {
			ret.Convenio, ret.Identifica = cab.texto(27, 31), []string{"convenio"}
			if t, err := time.Parse("20060102", cab.pos(95, 102)); err == nil {
				ret.Data = t
			}
		}}.ler(b)
}
