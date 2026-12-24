package ibscbs

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/shopspring/decimal"
)

// Vars são as variáveis de uma expressão do tratamento tributário (baseCalculo, aliquotaEfetiva, ...).
type Vars map[string]decimal.Decimal

// Avaliar calcula uma expressão aritmética da tabela rtc_tratamento_tributario (as mesmas expressões do Java/JEXL da
// Receita): números, variáveis, + - * /, parênteses e menos unário. A conta é exata; só a divisão tem escala finita.
// Variável que a expressão usa e não foi informada é erro (o JEXL da Receita roda em modo estrito).
func Avaliar(expr string, v Vars) (decimal.Decimal, error) {
	p := &parser{s: strings.TrimSpace(expr), v: v}
	if p.s == "" {
		return decimal.Zero, fmt.Errorf("expressão vazia")
	}
	r, err := p.soma()
	if err != nil {
		return decimal.Zero, fmt.Errorf("expressão %q: %w", expr, err)
	}
	p.espaco()
	if p.i != len(p.s) {
		return decimal.Zero, fmt.Errorf("expressão %q: sobra %q", expr, p.s[p.i:])
	}
	return r, nil
}

type parser struct {
	s string
	i int
	v Vars
}

func (p *parser) espaco() {
	for p.i < len(p.s) && p.s[p.i] == ' ' {
		p.i++
	}
}

func (p *parser) soma() (decimal.Decimal, error) {
	a, err := p.produto()
	if err != nil {
		return a, err
	}
	for {
		p.espaco()
		if p.i >= len(p.s) || (p.s[p.i] != '+' && p.s[p.i] != '-') {
			return a, nil
		}
		op := p.s[p.i]
		p.i++
		b, err := p.produto()
		if err != nil {
			return a, err
		}
		if op == '+' {
			a = a.Add(b)
		} else {
			a = a.Sub(b)
		}
	}
}

func (p *parser) produto() (decimal.Decimal, error) {
	a, err := p.unario()
	if err != nil {
		return a, err
	}
	for {
		p.espaco()
		if p.i >= len(p.s) || (p.s[p.i] != '*' && p.s[p.i] != '/') {
			return a, nil
		}
		op := p.s[p.i]
		p.i++
		b, err := p.unario()
		if err != nil {
			return a, err
		}
		if op == '*' {
			a = a.Mul(b)
		} else {
			if b.IsZero() {
				return a, fmt.Errorf("divisão por zero")
			}
			a = dividir(a, b)
		}
	}
}

func (p *parser) unario() (decimal.Decimal, error) {
	p.espaco()
	if p.i < len(p.s) && p.s[p.i] == '-' {
		p.i++
		a, err := p.unario()
		return a.Neg(), err
	}
	return p.atomo()
}

func (p *parser) atomo() (decimal.Decimal, error) {
	p.espaco()
	if p.i >= len(p.s) {
		return decimal.Zero, fmt.Errorf("fim inesperado")
	}
	c := rune(p.s[p.i])
	switch {
	case c == '(':
		p.i++
		a, err := p.soma()
		if err != nil {
			return a, err
		}
		p.espaco()
		if p.i >= len(p.s) || p.s[p.i] != ')' {
			return a, fmt.Errorf("falta ')'")
		}
		p.i++
		return a, nil
	case unicode.IsDigit(c) || c == '.':
		j := p.i
		for j < len(p.s) && (unicode.IsDigit(rune(p.s[j])) || p.s[j] == '.') {
			j++
		}
		d, err := decimal.NewFromString(p.s[p.i:j])
		p.i = j
		return d, err
	case unicode.IsLetter(c) || c == '_':
		j := p.i
		for j < len(p.s) && (unicode.IsLetter(rune(p.s[j])) || unicode.IsDigit(rune(p.s[j])) || p.s[j] == '_') {
			j++
		}
		nome := p.s[p.i:j]
		p.i = j
		d, ok := p.v[nome]
		if !ok {
			return decimal.Zero, fmt.Errorf("variável %q não informada", nome)
		}
		return d, nil
	}
	return decimal.Zero, fmt.Errorf("caractere inesperado %q", string(c))
}
