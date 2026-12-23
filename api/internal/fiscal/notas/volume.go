package notas

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"nitrous/api/internal/fiscal"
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
		if *t.valor = texto.Espacos(*t.valor); utf8.RuneCountInString(*t.valor) > texto.MaxRotulo {
			problema(t.campo, fmt.Sprintf("%s tem até %d caracteres.", t.nome, texto.MaxRotulo))
		}
	}
	return v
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
	v.Especie, v.Marca, v.Numeracao = limpa(v.Especie, texto.MaxRotulo), limpa(v.Marca, texto.MaxRotulo), limpa(v.Numeracao, texto.MaxRotulo)
	return v
}

// volumeParaMotor devolve o grupo vol; nil quando nenhum campo foi preenchido (o XML fica sem o grupo). O que não passa na
// conferência fica fora: quem barra a emissão é exigirVolumeValido.
func volumeParaMotor(v NotaVolume) *fiscal.VolumeNFe {
	if v = volumeAproveitavel(v); v == (NotaVolume{}) {
		return nil
	}
	return &fiscal.VolumeNFe{Quantidade: v.Quantidade, Especie: v.Especie, Marca: v.Marca, Numeracao: v.Numeracao, PesoLiquido: v.PesoLiquido, PesoBruto: v.PesoBruto}
}

// exigirVolumeValido barra a emissão do rascunho gravado antes com um volume que o XML não aceita (ex.: «1,5» volumes). Como a
// chave dos grupos do nota-55, não vale na nova tentativa de envio incerto, que manda o documento já assinado.
func (p *problemas) exigirVolumeValido(n NotaFiscal) {
	arrumarVolume(n.Transporte.Volume, func(campo, msg string) { p.addCampo("transporte.volume."+campo, msg) })
}

// pesoImpresso é o peso como o DANFE o imprime.
func pesoImpresso(s string) string { return s }
