package cnab

import (
	"fmt"
	"strings"
	"time"

	"nitrous/api/internal/platform/br"
)

// Sicredi (748) em CNAB 240 (arquivo versão 081, lote 040), cobrança simples com registro.
//
// Nosso número = AA (ano) + B ("byte" de geração: 2 a 9 quando o beneficiário emite) + sequencial de 5 dígitos +
// dígito módulo 11 (pesos 2 a 9) sobre agência (4) + posto (2) + código do beneficiário (5) + AA + B + sequencial.
// O sequencial do Nitrous passa de 99999 trocando o byte (2 a 9: até 799.992 boletos por beneficiário). Campo livre:
// tipo de cobrança (1 com registro) + carteira (1) + nosso número (9) + agência (4) + posto (2) + código do
// beneficiário (5) + "10" + dígito módulo 11.
//
// Posições conferidas contra o projeto eduardokum/laravel-boleto (MIT, Copyright (c) 2016 Eduardo Gusmão; veja
// THIRD_PARTY_NOTICES.md, seção 5A) e contra o retorno dele. Sem homologação com arquivo real. O código do
// beneficiário e o posto não vão no arquivo de remessa; só entram no nosso número e no campo livre.
type sicredi240 struct{}

func (sicredi240) Banco() Banco    { return bancoDe("748") }
func (sicredi240) Formato() string { return "cnab240" }

func (sicredi240) ValidarCedente(c Cedente) map[string]string {
	m := validarBasico(c)
	exigeDigitos(m, "convenio", "o código do beneficiário", c.Convenio, 1, 5)
	exigeDigitos(m, "variacao", "o posto", c.Variacao, 1, 2)
	if cart := strings.ToUpper(strings.TrimSpace(c.Carteira)); cart != "1" && cart != "A" {
		m["carteira"] = "No Sicredi a carteira é 1 (cobrança simples com registro)."
	}
	if len(br.Digits(c.Agencia)) > 4 {
		m["conta_bancaria_id"] = "A agência do Sicredi tem 4 dígitos (sem o dígito)."
	}
	return m
}

// agoraSicredi é o relógio do ano do nosso número (trocado nos testes).
var agoraSicredi = time.Now

func (s sicredi240) NossoNumero(c Cedente, seq int64) (Nosso, error) {
	return nossoSicredi(c, seq, agoraSicredi().Year()%100)
}

func nossoSicredi(c Cedente, seq int64, ano int) (Nosso, error) {
	if seq <= 0 || seq > 8*99999 {
		return Nosso{}, fmt.Errorf("a numeração do beneficiário chegou ao limite de 799.992 boletos")
	}
	byteGeracao := 2 + (seq-1)/99999
	n := (seq-1)%99999 + 1
	base := fmt.Sprintf("%02d%d%05d", ano, byteGeracao, n)
	dv := fmt.Sprint(mod11Zero(zeros(c.Agencia, 4)+zeros(c.Variacao, 2)+zeros(c.Convenio, 5)+base, 9))
	return Nosso{Sequencial: seq, Arquivo: base + dv, DV: dv, Impresso: base[:2] + "/" + base[2:] + "-" + dv}, nil
}

func (sicredi240) CampoLivre(c Cedente, n Nosso) (string, error) {
	cart := "1"
	campo := "1" + cart + zeros(n.Arquivo, 9) + zeros(c.Agencia, 4) + zeros(c.Variacao, 2) + zeros(c.Convenio, 5) + "10"
	return campo + fmt.Sprint(mod11Zero(campo, 9)), nil
}

func (sicredi240) ChaveNosso(s string) string { return chaveZeros(s) }

func (sicredi240) NomeArquivo(r Remessa) string { return nomeRemessa(r) }

// baseSicredi é o desenho FEBRABAN do BB com o que o Sicredi usa igual (campos de conta e do segmento P).
func baseSicredi() perfil240 {
	return perfil240{convenio: func(c Cedente) string { return "" }, nossoP: func(n Nosso) string { return n.Arquivo }, carteiraP: "1"}
}

var perfilSicredi = perfil240{
	banco: "748", nomeBanco: "SICREDI", versaoArquivo: "081", versaoLote: "040",
	convenio:  func(c Cedente) string { return "" },
	nossoP:    func(n Nosso) string { return n.Arquivo },
	carteiraP: "1",
	arquivo: func(h *registro, r Remessa) {
		baseSicredi().arquivoPadrao(h, r)
		h.alfa(58, 58, "")
	},
	lote: func(l *registro, r Remessa) {
		baseSicredi().lotePadrao(l, r)
		l.alfa(59, 59, "")
	},
	titulo: func(pp *registro, r Remessa, t Titulo) {
		baseSicredi().tituloPadrao(pp, r, t)
		pp.alfa(23, 23, "")
	},
	ajusteP: func(pp *registro, r Remessa, t Titulo) {
		pp.digitos(101, 105, "")
		if t.MoraPct.IsPositive() {
			pp.alfa(118, 118, "1") // valor por dia
			pp.valor(127, 141, moraPorDia(t.Valor, t.MoraPct))
		}
		pp.alfa(224, 224, "1") // baixar/devolver
		pp.num(225, 227, 60)
	},
	semMensagens: true,
	identificar: func(cab, t linha, ret *Retorno) {
		ret.Agencia, ret.Conta = cab.texto(53, 57), cab.texto(59, 70)
		ret.Identifica = []string{"agencia", "conta"}
	},
	ocorrencias: ocorrenciasRegistrada,
}

func (sicredi240) GerarRemessa(r Remessa) ([]byte, error) { return perfilSicredi.gerar(r) }
func (sicredi240) LerRetorno(b []byte) (Retorno, error)   { return perfilSicredi.ler(b) }
