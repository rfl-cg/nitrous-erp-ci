package cnab

import (
	"fmt"
	"strings"

	"nitrous/api/internal/platform/br"
)

// Sicoob (756) em CNAB 240 (arquivo versão 081, lote 040), cobrança simples com registro.
//
// Nosso número = sequencial de 7 dígitos + dígito (8 posições; no arquivo, com zeros à esquerda até 10). O dígito é
// o módulo 11 de cooperativa (4) + código do cliente (10) + sequencial (7), com os pesos 3, 1, 9, 7 repetidos da
// esquerda para a direita. Campo livre: carteira (1) + cooperativa (4) + modalidade (2) + código do cliente (7) +
// nosso número (8) + parcela (3).
//
// Posições conferidas contra o projeto eduardokum/laravel-boleto (MIT, Copyright (c) 2016 Eduardo Gusmão; veja
// THIRD_PARTY_NOTICES.md, seção 5A), que o chama de Bancoob, e contra o retorno dele. Sem homologação com arquivo real.
type sicoob240 struct{}

func (sicoob240) Banco() Banco    { return bancoDe("756") }
func (sicoob240) Formato() string { return "cnab240" }

func (sicoob240) ValidarCedente(c Cedente) map[string]string {
	m := validarBasico(c)
	exigeDigitos(m, "convenio", "o código do cliente", c.Convenio, 1, 7)
	if strings.TrimSpace(c.Carteira) != "1" {
		m["carteira"] = "No Sicoob a carteira é 1 (cobrança simples com registro)."
	}
	if len(br.Digits(c.Agencia)) > 4 {
		m["conta_bancaria_id"] = "A cooperativa (agência) do Sicoob tem 4 dígitos."
	} else if strings.TrimSpace(c.AgenciaDV) == "" {
		m["conta_bancaria_id"] = "Informe o dígito da agência na conta bancária (Financeiro › Contas bancárias, campo agência no formato 0000-0)."
	}
	return m
}

// dvSicoob é o dígito do nosso número: pesos 3, 1, 9, 7 repetidos da esquerda para a direita; resto 0 e 1 viram 0.
func dvSicoob(cooperativa, cliente string, seq int64) int {
	base := zeros(cooperativa, 4) + zeros(cliente, 10) + fmt.Sprintf("%07d", seq)
	pesos := [4]int{3, 1, 9, 7}
	soma := 0
	for i := 0; i < len(base); i++ {
		soma += int(base[i]-'0') * pesos[i%4]
	}
	r := soma % 11
	if r < 2 {
		return 0
	}
	return 11 - r
}

func (sicoob240) NossoNumero(c Cedente, seq int64) (Nosso, error) {
	if seq <= 0 || seq > 9999999 {
		return Nosso{}, fmt.Errorf("a numeração do cliente chegou ao limite de 7 dígitos")
	}
	dv := fmt.Sprint(dvSicoob(c.Agencia, c.Convenio, seq))
	n := fmt.Sprintf("%07d", seq)
	return Nosso{Sequencial: seq, Arquivo: n + dv, DV: dv, Impresso: n + "-" + dv}, nil
}

func (sicoob240) CampoLivre(c Cedente, n Nosso) (string, error) {
	return zeros(c.Carteira, 1) + zeros(c.Agencia, 4) + zeros(c.Carteira, 2) + zeros(c.Convenio, 7) + zeros(n.Arquivo, 8) + "001", nil
}

func (sicoob240) ChaveNosso(s string) string { return chaveZeros(s) }

func (sicoob240) NomeArquivo(r Remessa) string { return nomeRemessa(r) }

// agenciaDVSicoob é o dígito da agência informado na conta bancária; ValidarCedente exige que ele exista.
func agenciaDVSicoob(r Remessa) string { return strings.TrimSpace(r.AgenciaDV) }

var perfilSicoob = perfil240{
	banco: "756", nomeBanco: "SICOOB", versaoArquivo: "081", versaoLote: "040", densidade: "00000",
	convenio:  func(c Cedente) string { return "" },
	nossoP:    func(n Nosso) string { return n.Arquivo },
	carteiraP: "1",
	arquivo: func(h *registro, r Remessa) {
		h.alfa(18, 18, tipoInscricao(r.Documento))
		h.digitos(19, 32, r.Documento)
		h.digitos(53, 57, r.Agencia)
		h.alfa(58, 58, agenciaDVSicoob(r))
		h.digitos(59, 70, r.Conta)
		h.alfa(71, 71, r.ContaDV)
		h.alfa(72, 72, "0")
	},
	titulo: func(pp *registro, r Remessa, t Titulo) {
		pp.digitos(18, 22, r.Agencia)
		pp.alfa(23, 23, agenciaDVSicoob(r))
		pp.digitos(24, 35, r.Conta)
		pp.alfa(36, 36, r.ContaDV)
		pp.digitos(38, 47, t.Nosso.Arquivo)
		pp.alfa(48, 49, "01") // parcela única
		pp.alfa(50, 51, "01") // modalidade: simples com registro
		pp.alfa(52, 52, "4")  // formulário A4 sem envelopamento
		pp.alfa(58, 58, r.Carteira)
		pp.alfa(59, 59, "0")
		pp.alfa(61, 61, "2") // o cliente emite
		pp.alfa(62, 62, "2") // o cliente distribui
	},
	ajusteP: func(pp *registro, r Remessa, t Titulo) {
		pp.digitos(101, 105, "")
		if !t.MoraPct.IsPositive() {
			pp.alfa(118, 118, "0") // isento
		}
		pp.alfa(225, 227, "")
	},
	semMensagens: true,
	pos:          posicoesT{nosso: [2]int{38, 47}, seu: [2]int{106, 130}, seuAlt: [2]int{59, 73}},
	identificar: func(cab, t linha, ret *Retorno) {
		ret.Agencia, ret.Conta = cab.texto(53, 57), cab.texto(59, 70)
		ret.Identifica = []string{"agencia", "conta"}
	},
	ocorrencias: ocorrenciasRegistrada,
}

func (sicoob240) GerarRemessa(r Remessa) ([]byte, error) { return perfilSicoob.gerar(r) }
func (sicoob240) LerRetorno(b []byte) (Retorno, error)   { return perfilSicoob.ler(b) }
