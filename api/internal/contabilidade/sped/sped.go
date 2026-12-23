// Package sped monta o arquivo da EFD ICMS/IPI (SPED Fiscal): linhas «|REG|campo|...|», um bloco por vez, os totais de
// cada bloco (X990), a lista de registros do bloco 9 (9900) e o total do arquivo (9999).
//
// Leiaute: Guia Prático da EFD ICMS/IPI versão 3.2.2 (vigente desde janeiro de 2026; o 3.2.3 vale de janeiro de 2027), leiaute 020
// do arquivo de 2026 (COD_VER no registro 0000; 021 a partir de 2027, Nota Técnica EFD ICMS/IPI 2026.001). Fonte: Portal do SPED
// (sped.rfb.gov.br). O Nitrous só GERA o arquivo: o contador valida no PVA e transmite com o certificado dele.
//
// Formato do arquivo: texto em ISO-8859-1, uma linha por registro, campos separados e terminados por «|», fim de linha CR LF,
// decimais com vírgula e sem separador de milhar, datas ddmmaaaa.
package sped

import (
	"bytes"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// VersaoLeiaute devolve o COD_VER do registro 0000 para a data inicial da escrituração e o nome do Guia Prático de referência.
// Tabela por vigência: o leiaute muda todo ano e a regra não fica espalhada no código (docs/modulos/contabilidade.md §9).
func VersaoLeiaute(ini time.Time) (cod string, guia string) {
	switch {
	case ini.Year() >= 2027:
		return "021", "Guia Prático EFD ICMS/IPI 3.2.3 (leiaute 021, NT 2026.001)"
	case ini.Year() == 2026:
		return "020", "Guia Prático EFD ICMS/IPI 3.2.2 (leiaute 020)"
	case ini.Year() == 2025:
		return "019", "Guia Prático EFD ICMS/IPI 3.1.x (leiaute 019)"
	}
	return "018", "Guia Prático EFD ICMS/IPI (leiaute 018)"
}

// Arquivo acumula os registros por bloco.
type Arquivo struct {
	blocos map[byte][][]string
	ordem  string
}

// ordemBlocos é a ordem em que o PVA da EFD ICMS/IPI espera os blocos; ordemBlocosContrib, a do PVA da EFD Contribuições.
const (
	ordemBlocos        = "0BCDEGHK19"
	ordemBlocosContrib = "0ACDFIMP19"
)

func Novo() *Arquivo { return &Arquivo{blocos: map[byte][][]string{}, ordem: ordemBlocos} }

// NovoContrib é o arquivo da EFD Contribuições (blocos 0, A, C, D, F, I, M, P, 1 e 9).
func NovoContrib() *Arquivo {
	return &Arquivo{blocos: map[byte][][]string{}, ordem: ordemBlocosContrib}
}

// Reg acrescenta um registro (o primeiro campo é o nome do registro). O bloco é a primeira letra.
func (a *Arquivo) Reg(campos ...string) {
	b := campos[0][0]
	a.blocos[b] = append(a.blocos[b], campos)
}

// Fechar acrescenta o X990 de cada bloco com dados (e o bloco 9) e devolve as linhas na ordem do arquivo.
func (a *Arquivo) Fechar() [][]string {
	var saida [][]string
	contagem := map[string]int{}
	var ordem []string
	vistos := map[string]bool{}
	note := func(l []string) {
		if !vistos[l[0]] {
			vistos[l[0]] = true
			ordem = append(ordem, l[0])
		}
		contagem[l[0]]++
	}
	for i := 0; i < len(a.ordem); i++ {
		b := a.ordem[i]
		if b == '9' {
			continue
		}
		linhas := a.blocos[b]
		if len(linhas) == 0 {
			continue
		}
		fim := []string{string(b) + "990", strconv.Itoa(len(linhas) + 1)}
		linhas = append(append([][]string{}, linhas...), fim)
		for _, l := range linhas {
			note(l)
			saida = append(saida, l)
		}
	}
	// Bloco 9: 9001, um 9900 por registro (inclusive os próprios do bloco 9), 9990 e 9999.
	for _, r := range []string{"9001", "9900", "9990", "9999"} {
		if !vistos[r] {
			vistos[r] = true
			ordem = append(ordem, r)
		}
	}
	contagem["9001"], contagem["9900"], contagem["9990"], contagem["9999"] = 1, len(ordem), 1, 1
	bloco9 := [][]string{{"9001", "0"}}
	for _, r := range ordem {
		bloco9 = append(bloco9, []string{"9900", r, strconv.Itoa(contagem[r])})
	}
	bloco9 = append(bloco9, []string{"9990", strconv.Itoa(len(bloco9) + 2)}, []string{"9999", ""})
	saida = append(saida, bloco9...)
	saida[len(saida)-1][1] = strconv.Itoa(len(saida))
	return saida
}

// Bytes serializa as linhas: «|campo|campo|» + CR LF, em ISO-8859-1.
func Bytes(linhas [][]string) []byte {
	var b bytes.Buffer
	for _, l := range linhas {
		b.WriteByte('|')
		for _, c := range l {
			b.Write(texto.Latin1(limpar(c)))
			b.WriteByte('|')
		}
		b.WriteString("\r\n")
	}
	return b.Bytes()
}

// limpar tira do texto o que quebra o formato: o separador «|», quebras de linha e controles; espaços repetidos viram um.
func limpar(s string) string {
	var out strings.Builder
	for _, r := range s {
		switch {
		case r == '|' || r == '\r' || r == '\n' || r == '\t':
			out.WriteByte(' ')
		case r < 0x20 || r == 0x7f:
		default:
			out.WriteRune(r)
		}
	}
	return texto.Espacos(out.String())
}

// ---------- formatação dos campos ----------

// Data é ddmmaaaa (vazio para a data zero).
func Data(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("02012006")
}

// Val formata um valor monetário com 2 casas e vírgula.
func Val(d decimal.Decimal) string { return br.VirgulaDe(d, 2) }

// Qtd formata quantidade com 3 casas (o leiaute aceita até 5 em H010 e C170).
func Qtd(d decimal.Decimal) string { return br.VirgulaDe(d, 3) }

// Aliq formata alíquota com 2 casas.
func Aliq(d decimal.Decimal) string { return br.VirgulaDe(d, 2) }

// Preco formata o valor unitário (6 casas, como no H010; sem zeros à direita desnecessários além de 2).
func Preco(d decimal.Decimal) string {
	s := d.StringFixed(6)
	s = strings.TrimRight(s, "0")
	if i := strings.IndexByte(s, '.'); i >= 0 && len(s)-i-1 < 2 {
		s = d.StringFixed(2)
	}
	return br.Virgula(s)
}
