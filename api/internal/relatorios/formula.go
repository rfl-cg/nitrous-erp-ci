package relatorios

import (
	"errors"
	"fmt"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/texto"
)

// Fórmulas dos relatórios personalizados (R-14): um avaliador próprio, só de números. Não há código, nome de função do
// sistema, texto nem acesso a nada: a expressão vira uma árvore (números, [coluna], + - * /, parênteses e algumas funções
// fixas) e a árvore roda sobre os valores da linha. Divisão por zero e coluna vazia dão «sem valor» (célula vazia), nunca erro.

const (
	formulaMaxTamanho = 300
	formulaMaxNos     = 120
	formulaMaxProf    = 24
)

type noFormula struct {
	op   byte // 'n' número, 'r' referência, 'f' função, 'u' menos unário, + - * /
	num  decimal.Decimal
	ref  string
	fn   string
	args []*noFormula
}

// Formula é uma expressão já lida e validada.
type Formula struct {
	raiz *noFormula
	refs []string
}

// Refs são as colunas que a expressão usa (sem repetir, na ordem em que aparecem).
func (f *Formula) Refs() []string { return f.refs }

var funcoesFormula = map[string][2]int{"abs": {1, 1}, "round": {1, 2}, "min": {2, 8}, "max": {2, 8}, "media": {2, 8}}

type leitorFormula struct {
	s    string
	i    int
	nos  int
	fn   int // profundidade de chamadas de função: dentro delas a vírgula separa argumentos
	refs []string
}

// LerFormula valida e compila a expressão. O erro é uma frase para o usuário.
func LerFormula(expr string) (*Formula, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil, errors.New("Informe a fórmula.")
	}
	if len([]rune(expr)) > formulaMaxTamanho {
		return nil, fmt.Errorf("A fórmula excede %d caracteres.", formulaMaxTamanho)
	}
	l := &leitorFormula{s: expr}
	n, err := l.soma(0)
	if err != nil {
		return nil, err
	}
	l.espaco()
	if l.i < len(l.s) {
		return nil, fmt.Errorf("«%s» não foi reconhecido na fórmula.", abreviar(l.s[l.i:]))
	}
	return &Formula{raiz: n, refs: l.refs}, nil
}

// abreviar mostra até 12 runas do trecho e o «…».
func abreviar(s string) string { return texto.Reticencias(s, 13) }

func (l *leitorFormula) espaco() {
	for l.i < len(l.s) && (l.s[l.i] == ' ' || l.s[l.i] == '\t') {
		l.i++
	}
}

func (l *leitorFormula) no(n *noFormula) (*noFormula, error) {
	l.nos++
	if l.nos > formulaMaxNos {
		return nil, errors.New("A fórmula é complexa demais.")
	}
	return n, nil
}

func (l *leitorFormula) soma(prof int) (*noFormula, error) {
	if prof > formulaMaxProf {
		return nil, errors.New("A fórmula excede o limite de parênteses.")
	}
	a, err := l.produto(prof)
	if err != nil {
		return nil, err
	}
	for {
		l.espaco()
		if l.i >= len(l.s) || (l.s[l.i] != '+' && l.s[l.i] != '-') {
			return a, nil
		}
		op := l.s[l.i]
		l.i++
		b, err := l.produto(prof)
		if err != nil {
			return nil, err
		}
		if a, err = l.no(&noFormula{op: op, args: []*noFormula{a, b}}); err != nil {
			return nil, err
		}
	}
}

func (l *leitorFormula) produto(prof int) (*noFormula, error) {
	a, err := l.unario(prof)
	if err != nil {
		return nil, err
	}
	for {
		l.espaco()
		if l.i >= len(l.s) || (l.s[l.i] != '*' && l.s[l.i] != '/') {
			return a, nil
		}
		op := l.s[l.i]
		l.i++
		b, err := l.unario(prof)
		if err != nil {
			return nil, err
		}
		if a, err = l.no(&noFormula{op: op, args: []*noFormula{a, b}}); err != nil {
			return nil, err
		}
	}
}

func (l *leitorFormula) unario(prof int) (*noFormula, error) {
	l.espaco()
	if l.i < len(l.s) && l.s[l.i] == '-' {
		l.i++
		a, err := l.unario(prof + 1)
		if err != nil {
			return nil, err
		}
		return l.no(&noFormula{op: 'u', args: []*noFormula{a}})
	}
	if l.i < len(l.s) && l.s[l.i] == '+' {
		l.i++
		return l.unario(prof + 1)
	}
	return l.primario(prof)
}

func (l *leitorFormula) primario(prof int) (*noFormula, error) {
	l.espaco()
	if l.i >= len(l.s) {
		return nil, errors.New("A fórmula está incompleta.")
	}
	c := l.s[l.i]
	switch {
	case c == '(':
		l.i++
		a, err := l.soma(prof + 1)
		if err != nil {
			return nil, err
		}
		l.espaco()
		if l.i >= len(l.s) || l.s[l.i] != ')' {
			return nil, errors.New("Falta fechar um parêntese.")
		}
		l.i++
		return a, nil
	case c == '[':
		fim := strings.IndexByte(l.s[l.i:], ']')
		if fim < 0 {
			return nil, errors.New("Falta fechar um colchete.")
		}
		id := l.s[l.i+1 : l.i+fim]
		l.i += fim + 1
		if !idColuna(id) {
			return nil, fmt.Errorf("«[%s]» não é um nome de coluna válido.", abreviar(id))
		}
		achado := false
		for _, r := range l.refs {
			achado = achado || r == id
		}
		if !achado {
			l.refs = append(l.refs, id)
		}
		return l.no(&noFormula{op: 'r', ref: id})
	case c >= '0' && c <= '9' || c == ',' && l.fn == 0 || c == '.':
		j := l.i
		for j < len(l.s) && (l.s[j] >= '0' && l.s[j] <= '9' || l.s[j] == '.' || l.s[j] == ',' && l.fn == 0) {
			j++
		}
		txt := strings.Replace(l.s[l.i:j], ",", ".", 1)
		if strings.Count(txt, ".") > 1 || len(txt) > 18 {
			return nil, fmt.Errorf("Número inválido: %s.", l.s[l.i:j])
		}
		v, err := decimal.NewFromString(txt)
		if err != nil {
			return nil, fmt.Errorf("Número inválido: %s.", l.s[l.i:j])
		}
		l.i = j
		return l.no(&noFormula{op: 'n', num: v})
	case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
		j := l.i
		for j < len(l.s) && (l.s[j] >= 'a' && l.s[j] <= 'z' || l.s[j] >= 'A' && l.s[j] <= 'Z') {
			j++
		}
		nome := strings.ToLower(l.s[l.i:j])
		l.i = j
		l.espaco()
		lim, ok := funcoesFormula[nome]
		if !ok || l.i >= len(l.s) || l.s[l.i] != '(' {
			return nil, fmt.Errorf("«%s» não é uma função conhecida (use abs, round, min, max ou media) nem uma coluna entre colchetes.", nome)
		}
		l.i++
		l.fn++
		var args []*noFormula
		for {
			a, err := l.soma(prof + 1)
			if err != nil {
				return nil, err
			}
			args = append(args, a)
			l.espaco()
			if l.i < len(l.s) && (l.s[l.i] == ';' || l.s[l.i] == ',') {
				l.i++
				continue
			}
			break
		}
		l.fn--
		if l.i >= len(l.s) || l.s[l.i] != ')' {
			return nil, errors.New("Falta fechar o parêntese de uma função.")
		}
		l.i++
		if len(args) < lim[0] || len(args) > lim[1] {
			return nil, fmt.Errorf("A função %s recebe de %d a %d valores.", nome, lim[0], lim[1])
		}
		return l.no(&noFormula{op: 'f', fn: nome, args: args})
	}
	return nil, fmt.Errorf("«%s» não foi reconhecido na fórmula.", abreviar(l.s[l.i:]))
}

// idColuna: só letras minúsculas, números e sublinhado (os ids das colunas do catálogo).
func idColuna(id string) bool {
	if id == "" || len(id) > 40 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

// Avaliar calcula a fórmula com os valores das colunas. ok=false quer dizer «sem valor»: coluna vazia ou divisão por zero.
func (f *Formula) Avaliar(vals map[string]decimal.Decimal, tem map[string]bool) (decimal.Decimal, bool) {
	return avaliarNo(f.raiz, vals, tem)
}

// limiteValor: resultado acima disso (em módulo) não é mostrado, fica «sem valor».
var limiteValor = decimal.NewFromInt(1_000_000_000_000_000)

func avaliarNo(n *noFormula, vals map[string]decimal.Decimal, tem map[string]bool) (decimal.Decimal, bool) {
	v, ok := avaliarBruto(n, vals, tem)
	if ok && v.Abs().GreaterThan(limiteValor) {
		return decimal.Zero, false
	}
	return v, ok
}

func avaliarBruto(n *noFormula, vals map[string]decimal.Decimal, tem map[string]bool) (decimal.Decimal, bool) {
	switch n.op {
	case 'n':
		return n.num, true
	case 'r':
		if !tem[n.ref] {
			return decimal.Zero, false
		}
		return vals[n.ref], true
	case 'u':
		a, ok := avaliarNo(n.args[0], vals, tem)
		return a.Neg(), ok
	case '+', '-', '*', '/':
		a, ok1 := avaliarNo(n.args[0], vals, tem)
		b, ok2 := avaliarNo(n.args[1], vals, tem)
		if !ok1 || !ok2 {
			return decimal.Zero, false
		}
		switch n.op {
		case '+':
			return a.Add(b), true
		case '-':
			return a.Sub(b), true
		case '*':
			return a.Mul(b), true
		}
		if b.IsZero() {
			return decimal.Zero, false
		}
		return a.DivRound(b, 8), true
	case 'f':
		var xs []decimal.Decimal
		for _, a := range n.args {
			v, ok := avaliarNo(a, vals, tem)
			if !ok {
				return decimal.Zero, false
			}
			xs = append(xs, v)
		}
		switch n.fn {
		case "abs":
			return xs[0].Abs(), true
		case "round":
			casas := int32(0)
			if len(xs) == 2 {
				c := xs[1].IntPart()
				if c < 0 || c > 8 {
					return decimal.Zero, false
				}
				casas = int32(c)
			}
			return xs[0].Round(casas), true
		case "min", "max":
			r := xs[0]
			for _, x := range xs[1:] {
				if n.fn == "min" && x.LessThan(r) || n.fn == "max" && x.GreaterThan(r) {
					r = x
				}
			}
			return r, true
		case "media":
			s := decimal.Zero
			for _, x := range xs {
				s = s.Add(x)
			}
			return s.DivRound(decimal.NewFromInt(int64(len(xs))), 8), true
		}
	}
	return decimal.Zero, false
}
