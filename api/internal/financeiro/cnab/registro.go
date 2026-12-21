package cnab

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// registro é uma linha de largura fixa. As posições seguem a numeração dos manuais dos bancos: começam em 1 e
// o fim é inclusivo. Gerar e ler usam as mesmas posições, de modo que ajustar um campo é mexer em um número só.
type registro struct {
	b   []byte
	err error
}

func novoRegistro(tam int) *registro { return &registro{b: []byte(strings.Repeat(" ", tam))} }

func (r *registro) erro(f string, a ...any) {
	if r.err == nil {
		r.err = fmt.Errorf(f, a...)
	}
}

// alfa grava texto em maiúsculas e sem acentos, cortado na largura do campo e completado com brancos à direita.
func (r *registro) alfa(ini, fim int, s string) {
	w := fim - ini + 1
	s = dobrar(s)
	if len(s) > w {
		s = s[:w]
	}
	copy(r.b[ini-1:fim], []byte(s+strings.Repeat(" ", w-len(s))))
}

// num grava um número inteiro com zeros à esquerda. Estourar a largura é erro: nunca se trunca valor.
func (r *registro) num(ini, fim int, n int64) {
	w := fim - ini + 1
	s := fmt.Sprint(n)
	if n < 0 || len(s) > w {
		r.erro("o número %d não cabe nas posições %d a %d", n, ini, fim)
		return
	}
	copy(r.b[ini-1:fim], []byte(strings.Repeat("0", w-len(s))+s))
}

// digitos grava um texto numérico com zeros à esquerda (agência, conta, convênio, CNPJ).
func (r *registro) digitos(ini, fim int, s string) {
	w := fim - ini + 1
	s = br.Digits(s)
	if len(s) > w {
		r.erro("o valor %q não cabe nas posições %d a %d", s, ini, fim)
		return
	}
	copy(r.b[ini-1:fim], []byte(strings.Repeat("0", w-len(s))+s))
}

// valor grava dinheiro em centavos, sem vírgula, com zeros à esquerda. Percentuais com 2 casas usam o mesmo formato.
func (r *registro) valor(ini, fim int, v decimal.Decimal) {
	s, err := Centavos(v, fim-ini+1)
	if err != nil {
		r.erro("posições %d a %d: %v", ini, fim, err)
		return
	}
	copy(r.b[ini-1:fim], []byte(s))
}

// data240 grava DDMMAAAA (zeros quando a data é vazia).
func (r *registro) data240(ini, fim int, t time.Time) {
	s := "00000000"
	if !t.IsZero() {
		s = t.Format("02012006")
	}
	copy(r.b[ini-1:fim], []byte(s))
}

// data400 grava DDMMAA.
func (r *registro) data400(ini, fim int, t time.Time) {
	s := "000000"
	if !t.IsZero() {
		s = t.Format("020106")
	}
	copy(r.b[ini-1:fim], []byte(s))
}

func (r *registro) String() string { return string(r.b) }

// linha é um registro recebido, lido pelas mesmas posições.
type linha string

func (l linha) pos(ini, fim int) string {
	if ini < 1 || fim > len(l) || ini > fim {
		return ""
	}
	return string(l[ini-1 : fim])
}

func (l linha) texto(ini, fim int) string { return strings.TrimSpace(l.pos(ini, fim)) }

// leitorValores lê os campos de dinheiro de uma linha do retorno. Em branco é zero; qualquer outra coisa que não seja
// número recusa o arquivo, para um valor truncado nunca virar uma baixa de zero.
type leitorValores struct {
	l   linha
	n   int
	err error
}

func (v *leitorValores) valor(ini, fim int) decimal.Decimal {
	s := v.l.pos(ini, fim)
	if strings.TrimSpace(s) == "" {
		return decimal.Zero
	}
	if !br.SoDigitos(s) {
		if v.err == nil {
			v.err = fmt.Errorf("linha %d: valor não numérico nas posições %d a %d", v.n, ini, fim)
		}
		return decimal.Zero
	}
	d, _ := decimal.NewFromString(s)
	return d.Div(decimal.NewFromInt(100))
}

func (l linha) data240(ini, fim int) time.Time {
	t, err := time.Parse("02012006", l.pos(ini, fim))
	if err != nil {
		return time.Time{}
	}
	return t
}

func (l linha) data400(ini, fim int) time.Time {
	t, err := time.Parse("020106", l.pos(ini, fim))
	if err != nil {
		return time.Time{}
	}
	return t
}

var dobra = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e", "í", "i", "ì", "i", "î", "i", "ï", "i",
	"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o", "ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c", "ñ", "n",
	"Á", "A", "À", "A", "Â", "A", "Ã", "A", "Ä", "A", "É", "E", "È", "E", "Ê", "E", "Ë", "E", "Í", "I", "Ì", "I", "Î", "I", "Ï", "I",
	"Ó", "O", "Ò", "O", "Ô", "O", "Õ", "O", "Ö", "O", "Ú", "U", "Ù", "U", "Û", "U", "Ü", "U", "Ç", "C", "Ñ", "N",
	"º", "o", "ª", "a", "°", "o")

// dobrar deixa o texto como o banco aceita: ASCII, maiúsculas, uma linha só.
func dobrar(s string) string {
	s = strings.ToUpper(dobra.Replace(s))
	var b strings.Builder
	for _, c := range s {
		switch {
		case c >= 32 && c < 127:
			b.WriteRune(c)
		default:
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// zeros devolve os algarismos de s completados com zeros à esquerda até n posições.
func zeros(s string, n int) string {
	d := br.Digits(s)
	if len(d) >= n {
		return d
	}
	return strings.Repeat("0", n-len(d)) + d
}
