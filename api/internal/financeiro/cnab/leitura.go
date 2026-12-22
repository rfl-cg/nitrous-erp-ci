package cnab

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"nitrous/api/internal/platform/br"
)

// Leitura é o que se tira de um código de barras (44 dígitos) ou de uma linha digitável (47 ou 48 dígitos) de boleto
// bancário ou de arrecadação (convênio: água, luz, telefone, tributos). É o caminho inverso de CodigoBarras e
// LinhaDigitavel, e usa os mesmos dígitos verificadores (Mod10, Mod11Barras, mod11Zero) e o mesmo fator de vencimento.
type Leitura struct {
	Tipo         string           // "banco" ou "convenio"
	CodigoBarras string           // 44 dígitos, já conferidos
	Linha        string           // linha digitável com máscara (47 ou 48 dígitos)
	Banco        string           // 3 dígitos; vazio no convênio
	Segmento     string           // convênio: 1 dígito do segmento (3 = energia elétrica e gás etc.)
	Vencimento   *time.Time       // nil quando o código não traz data (fator 0000 e todo convênio)
	Valor        *decimal.Decimal // nil quando o valor é livre (zerado) ou apenas uma referência (convênio 7 e 9)
}

// SegmentoNome dá o nome do segmento da arrecadação (primeiro dígito depois do 8).
func SegmentoNome(seg string) string {
	switch seg {
	case "1":
		return "Prefeituras"
	case "2":
		return "Saneamento"
	case "3":
		return "Energia elétrica e gás"
	case "4":
		return "Telecomunicações"
	case "5":
		return "Órgãos governamentais"
	case "6":
		return "Empresas e órgãos (CNPJ)"
	case "7":
		return "Multas de trânsito"
	case "9":
		return "Uso exclusivo do banco"
	}
	return ""
}

// VencimentoDoFator faz o caminho inverso de Fator: o contador roda de 1000 a 9999 (9.000 dias) e recomeça, então um
// mesmo fator serve a várias datas. Devolve a data mais próxima de ref, que é a que um boleto em circulação tem.
// A janela de cerca de 12 anos para cada lado (metade do ciclo de 9.000 dias) é proposital: boleto com vencimento mais
// distante que isso da data de hoje não existe na prática, e a data mais próxima resolve a ambiguidade do reinício de 2025. Fator 0000 não é data: devolve nil.
func VencimentoDoFator(fator int, ref time.Time) (*time.Time, error) {
	if fator == 0 {
		return nil, nil
	}
	if fator < 1000 || fator > 9999 {
		return nil, fmt.Errorf("fator de vencimento %04d inválido", fator)
	}
	r := br.DiaCivil(ref)
	refDias := int(r.Sub(baseFator).Hours() / 24)
	// dias = fator + 9000*k, o mais perto de refDias
	k := (refDias - fator + 4500) / 9000
	if refDias-fator+4500 < 0 {
		k = 0
	}
	v := baseFator.AddDate(0, 0, fator+9000*k)
	return &v, nil
}

// LerCodigo interpreta o texto digitado, colado ou lido pela câmera (aceita pontos, espaços e traços) e confere todos
// os dígitos verificadores. ref é a data de hoje, usada para escolher o ciclo do fator de vencimento.
func LerCodigo(texto string, ref time.Time) (Leitura, error) {
	d := br.Digits(texto)
	if d == "" {
		return Leitura{}, fmt.Errorf("informe o código de barras ou a linha digitável do boleto")
	}
	convenio := d[0] == '8'
	var barras string
	var err error
	switch len(d) {
	case 44:
		barras = d
	case 47:
		if convenio {
			return Leitura{}, fmt.Errorf("a linha digitável de bancos tem 47 dígitos e não começa com 8: confira o que foi digitado")
		}
		barras, err = barrasDeLinhaBanco(d)
	case 48:
		if !convenio {
			return Leitura{}, fmt.Errorf("a linha digitável de convênio (arrecadação) começa com 8: confira o que foi digitado")
		}
		barras, err = barrasDeLinhaConvenio(d)
	default:
		return Leitura{}, fmt.Errorf("o código tem %d dígitos: use 44 (código de barras), 47 (linha digitável de banco) ou 48 (linha digitável de convênio)", len(d))
	}
	if err != nil {
		return Leitura{}, err
	}
	if convenio {
		return lerConvenio(barras)
	}
	return lerBanco(barras, ref)
}

func lerBanco(barras string, ref time.Time) (Leitura, error) {
	if !ValidarBarras(barras) {
		return Leitura{}, fmt.Errorf("o dígito verificador do código de barras não confere: confira os números")
	}
	l := Leitura{Tipo: "banco", CodigoBarras: barras, Banco: barras[:3]}
	if barras[3] != '9' {
		return Leitura{}, fmt.Errorf("moeda %q não é real: só boletos em reais são aceitos", barras[3:4])
	}
	fator := int(barras[5]-'0')*1000 + int(barras[6]-'0')*100 + int(barras[7]-'0')*10 + int(barras[8]-'0')
	v, err := VencimentoDoFator(fator, ref)
	if err != nil {
		return Leitura{}, err
	}
	l.Vencimento = v
	l.Valor = valorCentavos(barras[9:19])
	l.Linha, _ = LinhaDigitavel(barras)
	return l, nil
}

func lerConvenio(barras string) (Leitura, error) {
	id := barras[2]
	if id < '6' || id > '9' {
		return Leitura{}, fmt.Errorf("identificador de valor %q inválido no código de convênio", string(id))
	}
	dv := dvConvenio(id, barras[:3]+barras[4:])
	if dv != int(barras[3]-'0') {
		return Leitura{}, fmt.Errorf("o dígito verificador do código de barras não confere: confira os números")
	}
	l := Leitura{Tipo: "convenio", CodigoBarras: barras, Segmento: barras[1:2]}
	if id == '6' || id == '8' { // 7 e 9 trazem quantidade de moeda de referência, não reais
		l.Valor = valorCentavos(barras[4:15])
	}
	l.Linha = linhaConvenio(barras)
	return l, nil
}

// dvConvenio: identificador 6 e 7 usam módulo 10; 8 e 9, módulo 11 (resto 0 e 1 viram 0).
func dvConvenio(id byte, s string) int {
	if id == '6' || id == '7' {
		return Mod10(s)
	}
	return mod11Zero(s, 9)
}

func linhaConvenio(barras string) string {
	id := barras[2]
	partes := make([]string, 4)
	for i := 0; i < 4; i++ {
		b := barras[i*11 : i*11+11]
		partes[i] = b + fmt.Sprint(dvConvenio(id, b))
	}
	return strings.Join(partes, " ")
}

func barrasDeLinhaConvenio(d string) (string, error) {
	if len(d) != 48 || d[0] != '8' || d[2] < '6' || d[2] > '9' {
		return "", fmt.Errorf("linha digitável de convênio inválida")
	}
	var b strings.Builder
	for i := 0; i < 4; i++ {
		campo := d[i*12 : i*12+12]
		if dvConvenio(d[2], campo[:11]) != int(campo[11]-'0') {
			return "", fmt.Errorf("o dígito verificador do campo %d da linha digitável não confere: confira os números", i+1)
		}
		b.WriteString(campo[:11])
	}
	return b.String(), nil
}

// barrasDeLinhaBanco remonta os 44 dígitos a partir dos 47 da linha digitável, conferindo o módulo 10 dos três primeiros campos.
func barrasDeLinhaBanco(d string) (string, error) {
	a, b, c := d[0:10], d[10:21], d[21:32]
	for i, campo := range []string{a, b, c} {
		if Mod10(campo[:len(campo)-1]) != int(campo[len(campo)-1]-'0') {
			return "", fmt.Errorf("o dígito verificador do campo %d da linha digitável não confere: confira os números", i+1)
		}
	}
	// campo 4 = dígito geral; campo 5 = fator(4) + valor(10)
	return a[0:4] + d[32:33] + d[33:47] + a[4:9] + b[0:10] + c[0:10], nil
}

func valorCentavos(s string) *decimal.Decimal {
	v, err := decimal.NewFromString(s)
	if err != nil || v.IsZero() {
		return nil
	}
	v = v.Div(decimal.NewFromInt(100))
	return &v
}
