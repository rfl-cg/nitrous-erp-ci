package notas

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
)

// Volumes transportados (transp/vol, MOC 7.0 Anexo I, X26-X32): o que a nota guarda é o que vai no XML e no DANFE. O grupo não
// tem regra de validação própria no MOC; o formato é o do esquema (qVol inteiro, pesos com 3 casas, textos de até 60).

// reMilharInteiro é um inteiro escrito com o ponto de milhar («1.000»).
var reMilharInteiro = regexp.MustCompile(`^\d{1,3}(\.\d{3})+(,0*)?$`)

// quantidadeVolumes lê qVol: inteiro («1,00» vale 1, «1.000» vale mil), sem sinal, até 15 dígitos.
func quantidadeVolumes(s string) (string, bool) {
	if reMilharInteiro.MatchString(s) {
		s = strings.ReplaceAll(s, ".", "")
	}
	d, ok := num.Texto(s)
	if !ok || d.IsNegative() || !d.IsInteger() || len(d.StringFixed(0)) > 15 {
		return "", false
	}
	return d.StringFixed(0), true
}

// pesoVolume lê pesoL e pesoB: quilos, até 12 dígitos inteiros e 3 casas.
func pesoVolume(s string) (string, bool) {
	d, ok := num.Texto(s)
	if !ok || d.IsNegative() || !d.Round(3).Equal(d) || len(d.Truncate(0).String()) > 12 {
		return "", false
	}
	return d.StringFixed(3), true
}

// arrumarVolume deixa os campos como vão no XML. O que não passa fica como veio e é avisado em `problema`, com o nome do campo.
func arrumarVolume(v NotaVolume, problema func(campo, msg string)) NotaVolume {
	ler := func(campo string, valor *string, converter func(string) (string, bool), msg string) {
		if *valor = strings.TrimSpace(*valor); *valor == "" {
			return
		}
		if x, ok := converter(*valor); ok {
			*valor = x
		} else {
			problema(campo, msg)
		}
	}
	ler("quantidade", &v.Quantidade, quantidadeVolumes, "A quantidade de volumes é um número inteiro, sem casas decimais (ex.: 2).")
	ler("peso_liquido", &v.PesoLiquido, pesoVolume, "Informe o peso líquido em quilos, com até 3 casas (ex.: 12,5).")
	ler("peso_bruto", &v.PesoBruto, pesoVolume, "Informe o peso bruto em quilos, com até 3 casas (ex.: 12,5).")
	for _, t := range []struct {
		campo, nome string
		valor       *string
	}{{"especie", "A espécie dos volumes", &v.Especie}, {"marca", "A marca dos volumes", &v.Marca}, {"numeracao", "A numeração dos volumes", &v.Numeracao}} {
		*t.valor = texto.Espacos(*t.valor)
		switch noXML := texto.PontuacaoSimples(*t.valor); { // no XML, aspas curvas, travessão e reticências vão simples
		case strings.ContainsFunc(noXML, texto.ForaDoLeiaute):
			problema(t.campo, t.nome+" tem um caractere que a NF-e não aceita (emoji, «№» e semelhantes). Use letras, números e pontuação comum.")
		case utf8.RuneCountInString(noXML) > texto.MaxRotulo:
			problema(t.campo, fmt.Sprintf("%s tem até %d caracteres.", t.nome, texto.MaxRotulo))
		}
	}
	return v
}

// pesosDosItens marca em *_itens o peso que o sistema soma dos itens: o campo vazio, ou devolvido igual à marca, é somado de
// novo; o que a pessoa digitou fica. Sem a marca (nota gravada antes), o valor vale como digitado.
func (v *NotaVolume) pesosDosItens(liquido, bruto decimal.Decimal) {
	for _, p := range []struct {
		valor, marca *string
		soma         decimal.Decimal
	}{{&v.PesoLiquido, &v.PesoLiquidoItens, liquido}, {&v.PesoBruto, &v.PesoBrutoItens, bruto}} {
		anterior := ""
		if *p.marca != "" {
			anterior, _ = pesoVolume(strings.TrimSpace(*p.marca))
		}
		*p.marca = ""
		if *p.valor != "" && *p.valor != anterior {
			continue
		}
		*p.valor = ""
		if p.soma.IsPositive() {
			*p.valor = p.soma.StringFixed(3)
			*p.marca = *p.valor
		}
	}
}

// volumeAproveitavel tira o que não passa na conferência: é para quem monta a entrada a partir de nota gravada (duplicar), onde
// ninguém digitou o valor e não há onde corrigi-lo.
func volumeAproveitavel(v NotaVolume) NotaVolume {
	ruins := map[string]bool{}
	v = arrumarVolume(v, func(campo, _ string) { ruins[campo] = true })
	for campo, valor := range map[string]*string{"quantidade": &v.Quantidade, "peso_liquido": &v.PesoLiquido, "peso_bruto": &v.PesoBruto} {
		if ruins[campo] {
			*valor = ""
		}
	}
	for _, t := range []*string{&v.Especie, &v.Marca, &v.Numeracao} {
		*t = limpa(strings.Map(func(r rune) rune {
			if strings.ContainsFunc(texto.PontuacaoSimples(string(r)), texto.ForaDoLeiaute) {
				return -1
			}
			return r
		}, *t), texto.MaxRotulo)
	}
	return v
}

// volumeParaMotor devolve o grupo vol, com a pontuação tipográfica já simples; nil quando nenhum campo foi preenchido (o XML
// fica sem o grupo). O que não passa na conferência fica fora: quem barra a emissão é exigirVolumeValido.
func volumeParaMotor(v NotaVolume) *fiscal.VolumeNFe {
	v = volumeAproveitavel(v)
	simples := func(s string) string { return limpa(texto.PontuacaoSimples(s), texto.MaxRotulo) }
	out := fiscal.VolumeNFe{Quantidade: v.Quantidade, Especie: simples(v.Especie), Marca: simples(v.Marca), Numeracao: simples(v.Numeracao), PesoLiquido: v.PesoLiquido, PesoBruto: v.PesoBruto}
	if out == (fiscal.VolumeNFe{}) {
		return nil
	}
	return &out
}

// exigirVolumeValido barra a emissão do rascunho gravado antes com um volume que o XML não aceita (ex.: «1,5» volumes). Como a
// chave dos grupos do nota-55, não vale na nova tentativa de envio incerto, que manda o documento já assinado.
func (p *problemas) exigirVolumeValido(n NotaFiscal) {
	arrumarVolume(n.Transporte.Volume, func(campo, msg string) { p.addCampo("transporte.volume."+campo, msg) })
}

// rePesoGravado é o peso como fica gravado e vai no XML: ponto e 3 casas.
var rePesoGravado = regexp.MustCompile(`^\d+\.\d{3}$`)

// pesoImpresso é o peso como o DANFE o imprime, com vírgula; texto antigo, fora do formato gravado, sai como veio.
func pesoImpresso(s string) string {
	if rePesoGravado.MatchString(s) {
		return br.Virgula(s)
	}
	return s
}
