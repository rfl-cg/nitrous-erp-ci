package cnab

import (
	"fmt"
	"strings"

	"nitrous/api/internal/platform/br"
)

// Caixa Econômica Federal em CNAB 240, cobrança registrada SIGCB com o beneficiário emitindo o boleto.
//
// Nosso número = "14" (registrada, emissão do beneficiário) + sequencial de 15 dígitos, com dígito módulo 11
// (pesos 2 a 9) impresso depois do hífen; no arquivo vão os 17 dígitos e, no retorno, os 17 mais o dígito. Campo
// livre: código do beneficiário (6 + DV, ou 7 dígitos) + nosso número em três partes, separadas pelas duas
// constantes (1 registrada, 4 emissão do beneficiário) + dígito módulo 11 do campo.
//
// Posições conferidas contra o projeto eduardokum/laravel-boleto (MIT, Copyright (c) 2016 Eduardo Gusmão; veja
// THIRD_PARTY_NOTICES.md, seção 5A) e contra um retorno de exemplo dele. Sem homologação com arquivo real.
type caixa240 struct{}

func (caixa240) Banco() Banco    { return bancoDe("104") }
func (caixa240) Formato() string { return "cnab240" }

func (caixa240) ValidarCedente(c Cedente) map[string]string {
	m := validarBasico(c)
	exigeDigitos(m, "convenio", "o código do beneficiário", c.Convenio, 6, 7)
	if cart := strings.ToUpper(strings.TrimSpace(c.Carteira)); cart != "RG" && cart != "1" {
		m["carteira"] = "Na Caixa a carteira é RG (cobrança registrada)."
	}
	if len(br.Digits(c.Agencia)) > 5 {
		m["conta_bancaria_id"] = "A agência da Caixa tem até 5 dígitos (sem o dígito)."
	} else if strings.TrimSpace(c.AgenciaDV) == "" {
		m["conta_bancaria_id"] = "Informe o dígito da agência na conta bancária (Financeiro › Contas bancárias, campo agência no formato 0000-0)."
	}
	return m
}

func (caixa240) NossoNumero(c Cedente, seq int64) (Nosso, error) {
	if seq <= 0 || seq > 999999999999999 {
		return Nosso{}, fmt.Errorf("a numeração do beneficiário chegou ao limite de 15 dígitos")
	}
	n := fmt.Sprintf("14%015d", seq)
	dv := fmt.Sprint(mod11Zero(n, 9))
	return Nosso{Sequencial: seq, Arquivo: n, DV: dv, Impresso: n + "-" + dv}, nil
}

// codigoBeneficiarioCaixa devolve o código com 7 posições: os de 6 dígitos ganham o dígito módulo 11.
func codigoBeneficiarioCaixa(c Cedente) string {
	if len(br.Digits(c.Convenio)) == 7 {
		return zeros(c.Convenio, 7)
	}
	b := zeros(c.Convenio, 6)
	return b + fmt.Sprint(mod11Zero(b, 9))
}

func (caixa240) CampoLivre(c Cedente, n Nosso) (string, error) {
	nosso := zeros(n.Arquivo, 17)
	campo := codigoBeneficiarioCaixa(c) + nosso[2:5] + nosso[0:1] + nosso[5:8] + nosso[1:2] + nosso[8:17]
	return campo + fmt.Sprint(mod11Zero(campo, 9)), nil
}

// ChaveNosso: o retorno traz os 17 dígitos mais o dígito verificador (18); a remessa e o boleto, só os 17.
func (caixa240) ChaveNosso(s string) string {
	d := br.Digits(s)
	if len(d) == 18 {
		if d[0] == '0' {
			d = d[1:]
		} else {
			//texto:ok só dígitos ASCII (Digitos)
			d = d[:17]
		}
	}
	return chaveZeros(d)
}

func (caixa240) NomeArquivo(r Remessa) string { return nomeRemessa(r) }

// agenciaDVCaixa é o dígito da agência informado na conta bancária; ValidarCedente exige que ele exista.
func agenciaDVCaixa(r Remessa) string { return strings.TrimSpace(r.AgenciaDV) }

func caixaSete(c Cedente) bool { return len(br.Digits(c.Convenio)) == 7 }

var perfilCaixa = perfil240{
	banco: "104", nomeBanco: "CAIXA ECONOMICA FEDERAL", versaoArquivo: "101", versaoLote: "060", densidade: "00000",
	convenio:  func(c Cedente) string { return "" },
	nossoP:    func(n Nosso) string { return n.Arquivo },
	carteiraP: "1",
	arquivo: func(h *registro, r Remessa) {
		h.alfa(18, 18, tipoInscricao(r.Documento))
		h.digitos(19, 32, r.Documento)
		h.digitos(33, 52, "")
		h.digitos(53, 57, r.Agencia)
		h.alfa(58, 58, agenciaDVCaixa(r))
		if caixaSete(r.Cedente) {
			h.digitos(59, 65, r.Convenio)
			h.digitos(66, 72, "")
			h.alfa(164, 166, "107")
		} else {
			h.digitos(59, 64, r.Convenio)
			h.digitos(65, 72, "")
		}
		h.alfa(192, 211, "REMESSA-PRODUCAO")
	},
	lote: func(l *registro, r Remessa) {
		l.alfa(12, 13, "00")
		l.alfa(18, 18, tipoInscricao(r.Documento))
		l.digitos(19, 33, r.Documento)
		if caixaSete(r.Cedente) {
			l.alfa(14, 16, "067")
			l.digitos(34, 40, r.Convenio)
			l.digitos(41, 53, "")
		} else {
			l.digitos(34, 39, r.Convenio)
			l.digitos(40, 53, "")
		}
		l.digitos(54, 58, r.Agencia)
		l.alfa(59, 59, agenciaDVCaixa(r))
		if caixaSete(r.Cedente) {
			l.digitos(60, 65, "")
		} else {
			l.digitos(60, 65, r.Convenio)
		}
		l.digitos(66, 72, "")
		l.alfa(73, 73, "0")
	},
	titulo: func(pp *registro, r Remessa, t Titulo) {
		pp.digitos(18, 22, r.Agencia)
		pp.alfa(23, 23, agenciaDVCaixa(r))
		if caixaSete(r.Cedente) {
			pp.digitos(24, 30, r.Convenio)
			pp.digitos(31, 37, "")
		} else {
			pp.digitos(24, 29, r.Convenio)
			pp.digitos(30, 37, "")
		}
		pp.digitos(38, 39, "")
		pp.digitos(40, 57, t.Nosso.Arquivo)
		pp.alfa(58, 58, "1") // cobrança simples
		pp.alfa(59, 59, "1") // registrada
		pp.alfa(60, 60, "2") // escritural
		pp.alfa(61, 61, "2") // o cliente emite
		pp.alfa(62, 62, "0") // postagem pelo beneficiário
	},
	ajusteP: func(pp *registro, r Remessa, t Titulo) {
		pp.alfa(63, 73, t.SeuNumero) // 11 posições; o número inteiro segue no campo "uso da empresa"
		pp.alfa(74, 77, "")
		pp.digitos(101, 105, "")
		pp.alfa(106, 106, "0")
		if t.DiasProtesto > 0 {
			pp.alfa(224, 224, "2") // com protesto, a baixa não é pedida
			pp.num(225, 227, 0)
		} else {
			pp.alfa(224, 224, "1") // baixar/devolver
			pp.num(225, 227, 60)   // 60 dias depois do vencimento
		}
		pp.alfa(240, 240, "")
	},
	semMensagens: true,
	pos:          posicoesT{nosso: [2]int{39, 56}, seu: [2]int{106, 130}, seuAlt: [2]int{59, 69}},
	identificar: func(cab, t linha, ret *Retorno) {
		ret.Agencia, ret.Convenio, ret.ConvenioAlt = cab.texto(53, 57), cab.texto(59, 65), cab.texto(59, 64)
		ret.Identifica = []string{"agencia", "convenio"}
	},
	ocorrencias: map[string]defOcorrencia{
		"02": {OcConfirmada, "Entrada confirmada"},
		"03": {OcRejeitada, "Entrada rejeitada"},
		"06": {OcLiquidada, "Liquidação"},
		"46": {OcLiquidada, "Liquidação on-line"},
		"09": {OcBaixada, "Baixa"},
		"19": {OcProtestada, "Confirmação do recebimento da instrução de protesto"},
		"23": {OcProtestada, "Remessa a cartório"},
		"25": {OcProtestada, "Protestado e baixado"},
	},
}

func (caixa240) GerarRemessa(r Remessa) ([]byte, error) { return perfilCaixa.gerar(r) }
func (caixa240) LerRetorno(b []byte) (Retorno, error)   { return perfilCaixa.ler(b) }
