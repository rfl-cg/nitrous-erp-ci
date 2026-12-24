package cnab

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// Santander em CNAB 240 (arquivo versão 040, lote versão 030), cobrança simples com registro.
//
// Nosso número = 12 dígitos + dígito módulo 11 (pesos 2 a 9), 13 posições no arquivo e no retorno. Campo livre:
// "9" + código do beneficiário (7) + nosso número (13) + IOF (0) + carteira (3).
//
// As posições do header, do segmento P e do segmento T do retorno foram conferidas contra o projeto
// eduardokum/laravel-boleto (MIT, Copyright (c) 2016 Eduardo Gusmão; veja THIRD_PARTY_NOTICES.md, seção 5A) e contra um
// retorno de exemplo dele; o texto dos manuais do banco não foi consultado. Sem homologação com arquivo real.
type santander240 struct{}

func (santander240) Banco() Banco    { return bancoDe("033") }
func (santander240) Formato() string { return "cnab240" }

func (santander240) ValidarCedente(c Cedente) map[string]string {
	m := validarBasico(c)
	exigeDigitos(m, "convenio", "o código do beneficiário", c.Convenio, 1, 7)
	if cart := strings.TrimSpace(c.Carteira); cart != "101" && cart != "201" {
		m["carteira"] = "No Santander a carteira é 101 (cobrança simples com registro) ou 201 (penhor)."
	}
	if v := strings.TrimSpace(c.Variacao); v != "" {
		exigeDigitos(m, "variacao", "o código de transmissão", v, 1, 15)
	}
	if len(br.Digits(c.Agencia)) > 4 {
		m["conta_bancaria_id"] = "A agência do Santander tem 4 dígitos (sem o dígito)."
	} else if len(br.Digits(c.Conta)) > 9 {
		m["conta_bancaria_id"] = "A conta do Santander tem até 9 dígitos (sem o dígito)."
	}
	return m
}

// transmissaoSantander é o código de transmissão de 15 dígitos: o que o banco informou (guardado em Variação) ou, na
// falta dele, agência (4) + "0000" + código do beneficiário (7).
func transmissaoSantander(c Cedente) string {
	if v := br.Digits(c.Variacao); v != "" {
		return zeros(v, 15)
	}
	return zeros(c.Agencia, 4) + "0000" + zeros(c.Convenio, 7)
}

func (santander240) NossoNumero(c Cedente, seq int64) (Nosso, error) {
	if seq <= 0 || seq > 999999999999 {
		return Nosso{}, fmt.Errorf("a numeração do beneficiário chegou ao limite de 12 dígitos")
	}
	base := fmt.Sprintf("%012d", seq)
	dv := fmt.Sprint(mod11Zero(base, 9))
	return Nosso{Sequencial: seq, Arquivo: base + dv, DV: dv, Impresso: base + "-" + dv}, nil
}

func (santander240) CampoLivre(c Cedente, n Nosso) (string, error) {
	return "9" + zeros(c.Convenio, 7) + zeros(n.Arquivo, 13) + "0" + zeros(c.Carteira, 3), nil
}

func (santander240) ChaveNosso(s string) string { return chaveZeros(s) }

func (santander240) NomeArquivo(r Remessa) string { return nomeRemessa(r) }

var perfilSantander = perfil240{
	banco: "033", nomeBanco: "BANCO SANTANDER", versaoArquivo: "040", versaoLote: "030",
	convenio:  func(c Cedente) string { return "" },
	nossoP:    func(n Nosso) string { return n.Arquivo },
	carteiraP: "5",
	arquivo: func(h *registro, r Remessa) {
		h.alfa(17, 17, tipoInscricao(r.Documento))
		h.digitos(18, 32, r.Documento)
		h.digitos(33, 47, transmissaoSantander(r.Cedente))
		h.alfa(152, 157, "")
		h.alfa(167, 171, "")
	},
	lote: func(l *registro, r Remessa) {
		l.alfa(18, 18, tipoInscricao(r.Documento))
		l.digitos(19, 33, r.Documento)
		l.digitos(54, 68, transmissaoSantander(r.Cedente))
	},
	titulo: func(pp *registro, r Remessa, t Titulo) {
		pp.digitos(18, 21, r.Agencia)
		pp.alfa(22, 22, r.AgenciaDV)
		pp.digitos(23, 31, r.Conta)
		pp.alfa(32, 32, r.ContaDV)
		pp.digitos(33, 41, r.Conta)
		pp.alfa(42, 42, r.ContaDV)
		pp.digitos(45, 57, t.Nosso.Arquivo)
		if strings.TrimSpace(r.Carteira) == "201" {
			pp.alfa(58, 58, "1") // penhor
		} else {
			pp.alfa(58, 58, "5") // rápida com registro
		}
		pp.alfa(59, 59, "1") // com cadastramento
		pp.alfa(60, 60, "2") // escritural
	},
	ajusteP: func(pp *registro, r Remessa, t Titulo) {
		pp.digitos(101, 105, "")
		if t.MoraPct.IsPositive() {
			// a taxa de mora do Santander leva 5 casas decimais
			pp.num(127, 141, t.MoraPct.Mul(decimal.NewFromInt(100000)).Round(0).IntPart())
		}
		if t.DiasProtesto <= 0 {
			pp.alfa(221, 221, "0") // 3 seria "usar o perfil do beneficiário"
		}
		pp.alfa(224, 224, "3") // baixa pelo perfil do beneficiário
		pp.num(225, 227, 0)
		pp.alfa(228, 229, "00") // real
		pp.alfa(230, 240, "")
	},
	semMensagens: true,
	pos:          posicoesT{nosso: [2]int{41, 53}, seu: [2]int{101, 125}, seuAlt: [2]int{55, 69}, venc: [2]int{70, 77}, valor: [2]int{78, 92}, tarifa: [2]int{194, 208}, motivo: [2]int{209, 218}},
	identificar: func(cab, t linha, ret *Retorno) {
		ret.Identifica = []string{"agencia", "conta"}
		if t != "" {
			ret.Agencia, ret.Conta = t.texto(18, 21), t.texto(23, 31)
			return
		}
		ret.Agencia, ret.Conta = cab.texto(33, 36), cab.texto(38, 46)
	},
	ocorrencias: ocorrenciasRegistrada,
}

func (santander240) GerarRemessa(r Remessa) ([]byte, error) { return perfilSantander.gerar(r) }
func (santander240) LerRetorno(b []byte) (Retorno, error)   { return perfilSantander.ler(b) }
