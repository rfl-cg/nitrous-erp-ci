package cnab

import (
	"fmt"
	"strings"

	"nitrous/api/internal/platform/br"
)

// bb240 é o Banco do Brasil em CNAB 240, convênio de 7 dígitos. Nosso número = convênio(7) + sequencial(10),
// sem dígito verificador. Sem homologação com arquivo real: veja Catalogo.
type bb240 struct{}

var bb240perfil = perfil240{
	banco: "001", nomeBanco: "BANCO DO BRASIL S.A.", versaoArquivo: "083", versaoLote: "042", carteiraP: "1",
	// convênio(9) + "0014" (cobrança) + carteira(2) + variação(3) + 2 brancos
	convenio: func(c Cedente) string {
		var v = br.Digits(c.Variacao)
		if v == "" {
			v = "019"
		}
		return zeros(c.Convenio, 9) + "0014" + zeros(c.Carteira, 2) + zeros(v, 3) + "  "
	},
	nossoP: func(n Nosso) string { return n.Arquivo },
	// no header do retorno, o convênio vem nas 9 primeiras posições do campo (33-41)
	convenioRetorno: func(campo string) string {
		if len(campo) < 9 {
			return campo
		}
		return campo[:9]
	},
}

func (bb240) Banco() Banco {
	for _, b := range Catalogo() {
		if b.Codigo == "001" {
			return b
		}
	}
	return Banco{}
}
func (bb240) Formato() string { return "cnab240" }

func (bb240) ValidarCedente(c Cedente) map[string]string {
	m := validarBasico(c)
	exigeDigitos(m, "convenio", "o convênio", c.Convenio, 7, 7)
	exigeDigitos(m, "carteira", "a carteira", c.Carteira, 2, 2)
	if v := strings.TrimSpace(c.Variacao); v != "" {
		exigeDigitos(m, "variacao", "a variação da carteira", v, 1, 3)
	}
	return m
}

func (bb240) NossoNumero(c Cedente, seq int64) (Nosso, error) {
	if seq <= 0 || seq > 9999999999 {
		return Nosso{}, fmt.Errorf("a numeração do convênio chegou ao limite de 10 dígitos")
	}
	n := fmt.Sprintf("%s%010d", br.Digits(c.Convenio), seq)
	return Nosso{Sequencial: seq, Arquivo: n, Impresso: n}, nil
}

// CampoLivre do convênio de 7 dígitos: 000000 + nosso número (17) + carteira (2).
func (bb240) CampoLivre(c Cedente, n Nosso) (string, error) {
	return "000000" + n.Arquivo + zeros(c.Carteira, 2), nil
}

func (bb240) ChaveNosso(s string) string { return chaveZeros(s) }

func (bb240) GerarRemessa(r Remessa) ([]byte, error) { return bb240perfil.gerar(r) }
func (bb240) LerRetorno(b []byte) (Retorno, error)   { return bb240perfil.ler(b) }
func (bb240) NomeArquivo(r Remessa) string           { return nomeRemessa(r) }

func nomeRemessa(r Remessa) string {
	d := r.Geracao
	return fmt.Sprintf("CB%s%02d.REM", d.Format("020106"), r.Numero%100)
}

// validarBasico confere o que todo banco exige do cedente: nome, documento, agência e conta com dígito.
func validarBasico(c Cedente) map[string]string {
	m := map[string]string{}
	if strings.TrimSpace(c.Nome) == "" {
		m["loja"] = "A loja precisa de razão social (Configurações › Lojas)."
	}
	switch d := br.Doc(c.Documento); {
	case len(d) != 11 && len(d) != 14:
		m["loja"] = "A loja precisa de CNPJ (Configurações › Lojas)."
	case !br.SoDigitos(d): // os arquivos só têm campo numérico para o documento
		m["loja"] = "O CNPJ da loja tem letras, e o boleto ainda não aceita este formato."
	}
	if d := br.Digits(c.Agencia); d == "" || len(d) > 5 {
		m["conta_bancaria_id"] = "A conta bancária precisa de agência (até 5 dígitos, sem o dígito)."
	} else if br.Digits(c.Conta) == "" || len(br.Digits(c.Conta)) > 12 {
		m["conta_bancaria_id"] = "A conta bancária precisa do número da conta com o dígito (0000000-0)."
	} else if strings.TrimSpace(c.ContaDV) == "" {
		m["conta_bancaria_id"] = "Informe a conta com o dígito verificador (0000000-0)."
	}
	return m
}
