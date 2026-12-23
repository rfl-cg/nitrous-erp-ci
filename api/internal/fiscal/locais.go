package fiscal

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"nitrous/api/internal/platform/br"
)

// X-39 (NT 2026.007 v1.11): locais de retirada (grupo retirada) e de entrega (grupo entrega) com CNPJ/CPF e IE próprios.
// O leiaute 4.00 (TLocal) já tem os grupos; a NT passa a validar o CNPJ e a IE deles no CCC (cadastro centralizado de contribuintes).
// Nada muda para quem não informa os locais: o ponteiro vazio não gera o grupo.

// LocalNota é um local de retirada ou de entrega distinto do emitente (retirada) ou do destinatário (entrega).
type LocalNota struct {
	Documento string // CPF (11) ou CNPJ (14, numérico ou alfanumérico), sem pontuação
	Nome      string // xNome, opcional
	IE        string // vazio = não informa; "ISENTO" ou 2 a 14 dígitos
	Email     string
	Endereco  Endereco
}

var reIELocal = regexp.MustCompile(`^(\d{2,14}|ISENTO)$`)

// DocumentoLocalValido diz se o documento do local é um CPF ou um CNPJ com os dígitos verificadores corretos.
func DocumentoLocalValido(doc string) bool {
	switch len(doc) {
	case 11:
		return br.ValidCPF(doc)
	case 14:
		return br.ValidCNPJ(doc)
	}
	return false
}

// local confere um local; `rotulo` é «Local de retirada» ou «Local de entrega».
func (v *validador) local(rotulo string, l LocalNota) {
	if !DocumentoLocalValido(l.Documento) {
		v.add("%s: informe um CPF ou CNPJ válido (com os dígitos verificadores).", rotulo)
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(l.Nome)); l.Nome != "" && (n < 2 || n > 60) {
		v.add("%s: o nome deve ter de 2 a 60 caracteres.", rotulo)
	}
	if l.IE != "" {
		switch {
		case !reIELocal.MatchString(l.IE):
			v.add("%s: a inscrição estadual deve ter de 2 a 14 números ou ser ISENTO.", rotulo)
		case l.IE != "ISENTO" && br.SoZeros(l.IE):
			v.add("%s: a inscrição estadual não pode ser um número todo zerado.", rotulo)
		}
	}
	e := l.Endereco
	campo := func(nome, valor string, min, max int, obrigatorio bool) {
		valor = strings.TrimSpace(valor)
		if valor == "" {
			if obrigatorio {
				v.add("%s: informe %s.", rotulo, nome)
			}
			return
		}
		if n := utf8.RuneCountInString(valor); n < min || n > max {
			v.add("%s: %s deve ter de %d a %d caracteres.", rotulo, nome, min, max)
		}
	}
	campo("o logradouro", e.Logradouro, 2, 60, true)
	campo("o número", e.Numero, 1, 60, true)
	campo("o complemento", e.Complemento, 1, 60, false)
	campo("o bairro", e.Bairro, 2, 60, true)
	campo("o município", e.Municipio, 2, 60, true)
	if !br.DigitosExatos(e.CodigoMunicipio, 7) {
		v.add("%s: o código IBGE do município deve ter 7 números.", rotulo)
	}
	if !br.UFValida(e.UF) {
		v.add("%s: informe o estado (UF) do local.", rotulo)
	}
	if e.CEP != "" && !br.DigitosExatos(e.CEP, 8) {
		v.add("%s: o CEP deve ter 8 números.", rotulo)
	}
}

func mesmoEnderecoLocal(a, b Endereco) bool {
	n := func(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }
	return n(a.Logradouro) == n(b.Logradouro) && n(a.Numero) == n(b.Numero) && n(a.Bairro) == n(b.Bairro) && n(a.CodigoMunicipio) == n(b.CodigoMunicipio) && n(a.UF) == n(b.UF)
}

// locais roda a validação local barata antes de assinar: só NF-e (o grupo não é gerado na NFC-e), documento e IE bem formados,
// e endereço completo.
func (v *validador) locais(n Nota) {
	if n.Retirada == nil && n.Entrega == nil {
		return
	}
	if n.Modelo != 55 {
		v.add("Os locais de retirada e de entrega só valem na NF-e (modelo 55).")
		return
	}
	if r := n.Retirada; r != nil {
		v.local("Local de retirada", *r)
	}
	if e := n.Entrega; e != nil {
		v.local("Local de entrega", *e)
	}
}

// IgualA diz se o local repete o documento e o endereço de quem já está na nota (emitente na retirada, destinatário na entrega).
// A NT manda informar o grupo só quando o local é diferente: o motor então não o gera (padrão «igual e não gerado»), sem barrar a nota.
func (l *LocalNota) IgualA(documento string, e Endereco) bool {
	return l != nil && l.Documento == documento && mesmoEnderecoLocal(l.Endereco, e)
}

// OrientacaoLocalCCC traduz em ação o cStat do CCC sobre os locais de retirada e de entrega (NT 2026.007 v1.11, validações dos
// grupos de retirada e de entrega). Os códigos são os da NT e valem até a confirmação em homologação (X-08). Devolve "" para outro cStat.
// A regra 5AF17-30 (§3.1 da NT) não é validada aqui: só chega como retorno do autorizador, e o motivo oficial é preservado.
func OrientacaoLocalCCC(cstat int) string {
	var causa string
	switch cstat {
	case 942, 171:
		causa = "ausente"
	case 165, 173:
		causa = "bloqueado"
	case 167, 175:
		causa = "inativa"
	case 168, 169, 176, 177:
		causa = "ie"
	case 183, 184, 185, 186:
		causa = "cnpj"
	default:
		return ""
	}
	rotulo := "local de entrega"
	switch cstat {
	case 942, 165, 167, 168, 169, 183, 184:
		rotulo = "local de retirada"
	}
	switch causa {
	case "ausente":
		return fmt.Sprintf("A inscrição estadual do %s não consta no cadastro de contribuintes (CCC) da UF do local. Confira o número da IE e a UF do endereço; se o local não tiver IE, deixe o campo em branco.", rotulo)
	case "bloqueado":
		return fmt.Sprintf("O CNPJ do %s está bloqueado no cadastro de contribuintes (CCC). Regularize a situação na SEFAZ da UF do local ou use outro local.", rotulo)
	case "inativa":
		return fmt.Sprintf("A inscrição estadual do %s está inativa (não habilitada) no cadastro de contribuintes (CCC). Confirme a situação com a SEFAZ da UF do local ou informe a IE ativa.", rotulo)
	case "ie":
		return fmt.Sprintf("A IE do %s precisa estar ativa, ou o CNPJ está bloqueado ou vedado no cadastro da SEFAZ. Confira em «Conferir cadastro (CCC)» e informe a IE ativa do local.", rotulo)
	}
	return fmt.Sprintf("O CNPJ do %s não está cadastrado ou ativo no cadastro de contribuintes (CCC). Confira o CNPJ do local; o CNPJ alfanumérico só é aceito em homologação.", rotulo)
}
