// Package sped confere cada linha da EFD ICMS/IPI (SPED Fiscal) contra o leiaute oficial e traz um gerador MÍNIMO de perfil B:
// blocos B, D, G, H e K sem movimento, C100/C170/C190 e E110/E111 a partir de totais já calculados, sem E116 nem a apuração
// completa da EFD (créditos e débitos por CFOP/CST, ajustes, ST, DIFAL). Serve de base e de teste de esquema, não de escrituração real.
//
// X-57 (d). Fontes: Nota Técnica EFD ICMS IPI 2026.001 v1.0 (leiaute 021, válido de 01/01/2027 a 31/12/2027), Ato COTEPE/ICMS
// 69/2026 (https://www.legisweb.com.br/legislacao/?id=497144) e Guia Prático 3.2.3, publicados no Portal SPED
// (https://www.gov.br/sped/pt-br/assuntos/escrituracoes-digitais/efd-icms-ipi).
//
// Versões: o período de 2026 usa o leiaute 020; o de 2027, o 021. O 021 só difere do 020 pelo Anexo I da NT:
//   - o CNPJ (0000, 0100, 0150, C115, C175, 1320) e as chaves de documento eletrônico (C100 CHV_NFE etc.) são alfanuméricos (C)
//     "a partir do leiaute 020", então os dois leiautes já os tratam como C;
//   - novo campo IND_BENEFICIO (N 001) em C197, C597, D197, D737, E111, E220 e 1921;
//   - novo campo COD_PROD (C 60) em C180.
//
// Os demais pontos que o Rafael listou (COD_SIT 09/10 no C100; mudanças em E110, E210, E310 e 1920) não constam no Anexo I da NT
// 2026.001; ficam fora até o Guia Prático ou outra NT trazê-los.
package sped

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"nitrous/api/internal/platform/br"
)

// Campo é um campo de registro do leiaute: Tipo 'C' (alfanumérico) ou 'N' (numérico), Tam máximo (0 = livre),
// Exato quando o tamanho é fixo (asterisco no manual) e Dec as casas decimais de um N.
type Campo struct {
	Nome  string
	Tipo  byte
	Tam   int
	Exato bool
	Dec   int
}

// inclusoes021 são os campos que o leiaute 021 acrescenta ao 020 (Anexo I, Seção II da NT 2026.001).
var inclusoes021 = map[string]string{
	"C197": "IND_BENEFICIO", "C597": "IND_BENEFICIO", "D197": "IND_BENEFICIO", "D737": "IND_BENEFICIO",
	"E111": "IND_BENEFICIO", "E220": "IND_BENEFICIO", "1921": "IND_BENEFICIO", "C180": "COD_PROD",
}

// Versao devolve o COD_VER do leiaute vigente na data inicial do período: 2026 = 020, 2027 = 021.
func Versao(dtIni time.Time) (string, error) {
	switch dtIni.Year() {
	case 2026:
		return "020", nil
	case 2027:
		return "021", nil
	}
	return "", fmt.Errorf("sem leiaute da EFD ICMS/IPI cadastrado para %d (hoje: 2026 = 020, 2027 = 021)", dtIni.Year())
}

// Registro devolve os campos de um registro no leiaute indicado.
func Registro(versao, reg string) ([]Campo, bool) {
	base, ok := layout021[reg]
	if !ok || (versao != "020" && versao != "021") {
		return nil, false
	}
	if versao == "021" {
		return base, true
	}
	out := make([]Campo, 0, len(base))
	for _, c := range base {
		if c.Nome != inclusoes021[reg] {
			out = append(out, c)
		}
	}
	return out, true
}

// ValidarLinha confere uma linha do arquivo (sem CRLF) contra o leiaute: delimitadores, quantidade de campos, tipos e tamanhos.
func ValidarLinha(versao, linha string) error {
	if !strings.HasPrefix(linha, "|") || !strings.HasSuffix(linha, "|") {
		return fmt.Errorf("a linha deve começar e terminar com |: %q", linha)
	}
	partes := strings.Split(linha[1:len(linha)-1], "|")
	campos, ok := Registro(versao, partes[0])
	if !ok {
		return fmt.Errorf("registro %q fora do leiaute %s", partes[0], versao)
	}
	if len(partes) != len(campos) {
		return fmt.Errorf("%s: %d campos, o leiaute %s tem %d", partes[0], len(partes), versao, len(campos))
	}
	for i, c := range campos {
		v := partes[i]
		if v == "" {
			continue
		}
		if c.Nome == "REG" && v != partes[0] {
			return fmt.Errorf("%s: REG inválido", partes[0])
		}
		switch c.Tipo {
		case 'N':
			if err := validarNumero(v, c); err != nil {
				return fmt.Errorf("%s.%s: %w", partes[0], c.Nome, err)
			}
		case 'C':
			if strings.ContainsAny(v, "|\r\n") {
				return fmt.Errorf("%s.%s: caractere proibido", partes[0], c.Nome)
			}
			if c.Tam > 0 && utf8.RuneCountInString(v) > c.Tam || c.Tam == 0 && utf8.RuneCountInString(v) > 255 && c.Nome != "TXT_COMPL" && c.Nome != "DESCR_ITEM" && c.Nome != "DESCR_COMPL_AJ" {
				return fmt.Errorf("%s.%s: tamanho %d acima de %d", partes[0], c.Nome, utf8.RuneCountInString(v), max(c.Tam, 255))
			}
			if c.Exato && utf8.RuneCountInString(v) != c.Tam {
				return fmt.Errorf("%s.%s: deve ter exatamente %d caracteres", partes[0], c.Nome, c.Tam)
			}
		}
	}
	return nil
}

func validarNumero(v string, c Campo) error {
	inteiro, frac, temVirgula := strings.Cut(v, ",")
	if !br.SoDigitos(inteiro) || (temVirgula && frac != "" && !br.SoDigitos(frac)) { // «1,» passa como antes (Dec e tamanho conferem abaixo)
		return fmt.Errorf("%q não é numérico (use vírgula decimal, sem sinais nem separador de milhar)", v)
	}
	if temVirgula && c.Dec == 0 {
		return fmt.Errorf("%q: campo sem casas decimais", v)
	}
	if len(frac) > c.Dec && temVirgula {
		return fmt.Errorf("%q: mais de %d casas decimais", v, c.Dec)
	}
	if c.Tam > 0 && c.Dec == 0 && (len(inteiro) > c.Tam || (c.Exato && len(inteiro) != c.Tam)) {
		return fmt.Errorf("%q: tamanho %d diferente do leiaute (%d)", v, len(inteiro), c.Tam)
	}
	if c.Tam > 0 && c.Dec > 0 && len(inteiro) > c.Tam {
		return fmt.Errorf("%q: tamanho acima de %d", v, c.Tam)
	}
	return nil
}
