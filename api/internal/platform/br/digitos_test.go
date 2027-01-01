package br

import (
	"go/ast"
	"go/token"
	"go/types"
	"regexp"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

func TestDigitsESoDigitos(t *testing.T) {
	casos := []struct {
		in string
		d  string
		so bool
	}{
		{"", "", false}, {"123", "123", true}, {"12.3-4", "1234", false}, {"ação 7", "7", false},
		{"1😀2", "12", false}, {"٣٤", "", false}, {" 1 ", "1", false}, {"0", "0", true},
	}
	for _, c := range casos {
		if got := Digits(c.in); got != c.d {
			t.Errorf("Digits(%q)=%q, esperava %q", c.in, got, c.d)
		}
		if got := SoDigitos(c.in); got != c.so {
			t.Errorf("SoDigitos(%q)=%v, esperava %v", c.in, got, c.so)
		}
	}
}

// As 4 cópias que o DUP-88 trocou por DigitosExatos, guardadas para provar a mesma resposta (regra 11). As de regex (sped e nfse)
// recusavam o vazio com n = 0; todas as chamadas desses pacotes passam n constante de 1 para cima, então a diferença nunca aparece
// (o teste só as compara com n > 0).
var (
	reDigitosSped  = regexp.MustCompile(`^\d+$`)
	reDigitosNfse  = regexp.MustCompile(`^[0-9]+$`)
	digitosAntigos = map[string]func(string, int) bool{
		"contabilidade/sped (n > 0)": func(s string, n int) bool { return len(s) == n && reDigitosSped.MatchString(s) },
		"fiscal/nfse (n > 0)":        func(s string, n int) bool { return len(s) == n && reDigitosNfse.MatchString(s) },
		"fiscal/sefaz e fiscal": func(s string, n int) bool {
			if len(s) != n {
				return false
			}
			for _, c := range s {
				if c < '0' || c > '9' {
					return false
				}
			}
			return true
		},
	}
)

func TestDigitosExatos(t *testing.T) {
	casos := []struct {
		s    string
		n    int
		quer bool
	}{
		{"", 0, true}, {"", 1, false}, {"0", 0, false},
		{"١٢", 2, false}, {"١٢", 4, false}, // dígitos árabe-índicos: 2 runas, 4 bytes
		{"１２", 6, false}, {"12a", 3, false}, {"a12", 3, false}, {"1 2", 3, false},
		{"123", 3, true}, {"123", 2, false}, {"123", 4, false}, {"00000000", 8, true},
		{"1\xff", 2, false}, {"-12", 3, false}, {"+12", 3, false},
	}
	for _, c := range casos {
		if got := DigitosExatos(c.s, c.n); got != c.quer {
			t.Errorf("DigitosExatos(%q, %d) = %v, queria %v", c.s, c.n, got, c.quer)
		}
		for nome, antiga := range digitosAntigos {
			if c.n == 0 && strings.HasSuffix(nome, "(n > 0)") {
				continue
			}
			if got := antiga(c.s, c.n); got != c.quer {
				t.Errorf("a cópia de %s diverge em (%q, %d): %v", nome, c.s, c.n, got)
			}
		}
	}
}

// Guarda de arquitetura (DUP-88, ampliada no DUP-92): ninguém confere «só dígitos» na mão fora daqui. Reprova o laço que devolve
// false no primeiro não dígito (a comparação «c < '0' || c > '9'» ou a invertida «!(c >= '0' && c <= '9')» seguida de return
// false), o regex `^\d+$` / `^[0-9]+$` e o de tamanho fixo `^\d{N}$` / `^[0-9]{N}$`, e o «tem algo que não é dígito» com
// strings.Trim(x, "0123456789") != "" (x também pode ser uma chamada, como strings.Trim(strings.ReplaceAll(c, "-", ""), …), DUP-96);
// use br.SoDigitos (não vazio) ou br.DigitosExatos (tamanho exato). A forma br.Digits(x) != x tem a guarda de AST
// TestNinguemComparaDigitsComOProprioTexto, logo abaixo.
// Exceções, com motivo e contagem exata: laços que acumulam o número enquanto conferem, laços que aceitam outros caracteres e o
// regex que uma API pede como *regexp.Regexp.
// Não pega (a guarda é por texto): o Trim cujo primeiro argumento é uma chamada com outra chamada dentro (strings.Trim(f(g(x)), …))
// ou uma expressão que não é nome, campo, índice nem chamada (strings.Trim(a+b, …)); a forma «strings.Trim(x, "0123456789") == ""»
// (só dígitos ou vazio); o regex entre aspas duplas ("^\\d{6}$"); e o regexp.MatchString(`^\d+$`, x) sem MustCompile.
var conferenciaSoDigitos = regexp.MustCompile(strings.Join([]string{
	`\b[\w.\[\]]+ < '0' \|\| [\w.\[\]]+ > '9'`,
	`!\([\w.\[\]]+ >= '0' && [\w.\[\]]+ <= '9'\) \{\s*return false`,
	"MustCompile\\(`" + `\^(\\d|\[0-9\])(\+|\{[0-9]+\})\$` + "`\\)",
	`strings\.Trim\([\w.\[\]]+(\([^()]*\))?, "0123456789"\) != ""`,
}, "|"))

var conferenciaSoDigitosPermitida = map[string]excecao{
	"adquirentes/comum.go":            {1, "Inteiro acumula o número enquanto confere (vazio ou outro caractere vale zero)"},
	"conversa/parser.go":              {1, "atoi acumula o número e para no primeiro não dígito"},
	"fiscal/simples_rtc.go":           {1, "acumula o código do CFOP enquanto confere os 3 últimos dígitos"},
	"integracoes/oauth.go":            {1, "acumula a rotação da chave do prefixo do token enquanto confere"},
	"fiscal/chave.go":                 {1, "o CNPJ da chave (posições 7 a 20) aceita letras maiúsculas (CNPJ alfanumérico)"},
	"fiscal/sefaz/chave.go":           {1, "a raiz e a ordem do CNPJ aceitam letras maiúsculas (CNPJ alfanumérico)"},
	"platform/busca/busca.go":         {1, "aceita os curingas % _ \\ além dos dígitos (decide se o termo tem letra)"},
	"integracoes/correios/cotacao.go": {1, "reCodigo (^\\d{5}$) entra em frete.ListaConfig.Codigo, que pede *regexp.Regexp (o Jadlog usa a faixa ^\\d{1,2}$)"},
}

func TestNinguemConfereSoDigitosNaMao(t *testing.T) {
	guardaDeFontes(t, conferenciaSoDigitos, conferenciaSoDigitosPermitida, "troque por br.SoDigitos ou br.DigitosExatos")
}

func TestConferenciaSoDigitosPegaOTrecho(t *testing.T) {
	for _, src := range []string{
		"for _, c := range s {\n\t\tif c < '0' || c > '9' {\n\t\t\treturn false\n\t\t}\n\t}",
		"if s[i] < '0' || s[i] > '9' {",
		"if (x.Doc[i] < '0' || x.Doc[i] > '9') {",
		"var re = regexp.MustCompile(`^\\d+$`)",
		"if !regexp.MustCompile(`^[0-9]+$`).MatchString(codigo) {",
		"var reDia = regexp.MustCompile(`^[0-9]{8}$`)",
		"reChave = regexp.MustCompile(`^\\d{44}$`)",
		"if d == \"\" || strings.Trim(d, \"0123456789\") != \"\" {",
		"if strings.Trim(x.Cod, \"0123456789\") != \"\" {",
		"for _, c := range s {\n\t\tif !(c >= '0' && c <= '9') {\n\t\t\treturn false\n\t\t}\n\t}",
		"if !(s[i] >= '0' && s[i] <= '9') { return false }",
		"strings.Trim(strings.ReplaceAll(conta, \"-\", \"\"), \"0123456789\") != \"\"",
		"if strings.Trim(f(x), \"0123456789\") != \"\" {",
	} {
		if !conferenciaSoDigitos.MatchString(src) {
			t.Errorf("a guarda deixaria passar: %q", src)
		}
	}
	for _, src := range []string{
		"if r >= '0' && r <= '9' {",
		"regexp.MustCompile(`\\d{6,}`)",
		"regexp.MustCompile(`^\\d{1,2}$`)",
		"if !(r >= '0' && r <= '9' || r >= 'A' && r <= 'Z') {",
		"if !(c >= '0' && c <= '9') {\n\t\tn = 0\n\t}",
		"strings.Trim(n, \"0\") == \"\"",
		"strings.Trim(x, \"0123456789\") == \"\"",
		"strings.Trim(f(g(x)), \"0123456789\") != \"\"",
	} {
		if conferenciaSoDigitos.MatchString(src) {
			t.Errorf("a guarda reprovaria sem motivo: %q", src)
		}
	}
}

// As conferências que o DUP-92 trocou, guardadas como eram para provar a mesma resposta (regra 11): cada regex de tamanho fixo
// contra DigitosExatos, cada «len == n && SoDigitos» contra DigitosExatos e cada strings.Trim com o vazio tratado como na linha
// original (a expressão inteira da linha, com o «== ""» de antes e o «!= ""» de depois).
func TestTrocasDoDUP92DaoAMesmaResposta(t *testing.T) {
	entradas := func(n int) []string {
		um := strings.Repeat("1", n)
		return []string{"", "0", um, um[:n-1], um + "1", "١٢", "12a", "12\n", um[:n-1] + "a", "\n" + um[1:], um[1:] + "\n",
			um[:n-2] + "١", " " + um[1:], "-" + um[1:]}
	}
	for _, c := range []struct {
		onde, re string
		n        int
	}{
		{"adquirentes/stone reDiaFalso", `^[0-9]{8}$`, 8},
		{"canais/ml e canais/shopee reChave", `^\d{44}$`, 44},
		{"fiscal/notasservico reCodTrib e reCod6", `^\d{6}$`, 6},
		{"fiscal/notasservico reCodMun", `^\d{3}$`, 3},
		{"fiscal/notasservico reNBS", `^\d{9}$`, 9},
		{"fiscal/sefaz rtcCST", `^[0-9]{3}$`, 3},
		{"fiscal/sefaz rtcClass", `^[0-9]{6}$`, 6},
	} {
		re := regexp.MustCompile(c.re)
		for _, s := range entradas(c.n) {
			if antes, agora := re.MatchString(s), DigitosExatos(s, c.n); antes != agora {
				t.Errorf("%s (%q): antes %v, agora %v", c.onde, s, antes, agora)
			}
		}
	}
	for _, c := range []struct {
		onde string
		n    int
	}{{"financeiro/cnab ValidarBarras", 44}, {"iam soSeisDigitos e duas_etapas (totp.Digitos)", 6}} {
		for _, s := range entradas(c.n) {
			if antes, agora := len(s) == c.n && SoDigitos(s), DigitosExatos(s, c.n); antes != agora {
				t.Errorf("%s (%q): antes %v, agora %v", c.onde, s, antes, agora)
			}
		}
	}
	naoDigito := func(s string) bool { return strings.Trim(s, "0123456789") != "" }
	sped := func(v string) (inteiro, frac string, temVirgula bool) { return strings.Cut(v, ",") }
	for _, c := range []struct {
		onde          string
		antiga, atual func(string) bool
	}{
		{"adquirentes/cielo valor (recusa)",
			func(d string) bool { return d == "" || naoDigito(d) },
			func(d string) bool { return !SoDigitos(d) }},
		{"adquirentes Leitor.Valor (falha; o vazio sai antes)",
			func(s string) bool { return s != "" && naoDigito(s) },
			func(s string) bool { return s != "" && !SoDigitos(s) }},
		{"adquirentes Ultimos4 (devolve o fim; f tem 4 bytes)",
			func(s string) bool { return len(s) >= 4 && !naoDigito(s[len(s)-4:]) },
			func(s string) bool { return len(s) >= 4 && SoDigitos(s[len(s)-4:]) }},
		{"financeiro bancoapi_boleto (recusa, fora do Inter)",
			func(seu string) bool { return seu == "" || naoDigito(seu) },
			func(seu string) bool { return seu == "" || !SoDigitos(seu) }},
		{"financeiro cartoes codigo_afiliacao (recusa; vazio limpa)",
			func(cod string) bool { return len(cod) > 20 || naoDigito(cod) },
			func(cod string) bool { return len(cod) > 20 || cod != "" && !SoDigitos(cod) }},
		{"fiscal/sped validarNumero (recusa)",
			func(v string) bool {
				inteiro, frac, temVirgula := sped(v)
				return inteiro == "" || naoDigito(inteiro) || (temVirgula && naoDigito(frac))
			},
			func(v string) bool {
				inteiro, frac, temVirgula := sped(v)
				return !SoDigitos(inteiro) || (temVirgula && frac != "" && !SoDigitos(frac))
			}},
	} {
		for _, s := range []string{"", "0", "1234", "123", "12345", "x1234", "1,", ",5", "1,5", "1,5a", "1,2,3", "1,٢", "١٢", "12a",
			"12\n", " 12", "0000", strings.Repeat("9", 21), "a"} {
			if antes, agora := c.antiga(s), c.atual(s); antes != agora {
				t.Errorf("%s (%q): antes %v, agora %v", c.onde, s, antes, agora)
			}
		}
	}
}

// Guarda de AST (DUP-96): ninguém confere «só dígitos» comparando br.Digits(x) com o próprio x, na mesma expressão
// (br.Digits(x) != x, x == br.Digits(x)) ou pela variável do if (if d := br.Digits(x); … d != x). Atenção ao trocar:
// br.Digits("") == "" (o vazio passa) e br.SoDigitos("") é falso; onde o vazio não é barrado antes, use x != "" && !br.SoDigitos(x).
// Não pega a comparação com outro texto (br.Digits(x) != cep), que não é conferência de dígitos.
func digitsComparadoAoTexto(f arqtest.Fonte) []token.Pos {
	argDeDigits := func(e ast.Expr) ast.Expr {
		c, ok := ast.Unparen(e).(*ast.CallExpr)
		if !ok || len(c.Args) != 1 {
			return nil
		}
		if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Digits" {
			if x, ok := s.X.(*ast.Ident); ok && x.Name == "br" {
				return c.Args[0]
			}
		}
		return nil
	}
	igual := func(a, b ast.Expr) bool { return types.ExprString(ast.Unparen(a)) == types.ExprString(ast.Unparen(b)) }
	comparacoes := func(n ast.Node, casa func(a, b ast.Expr) bool, out *[]token.Pos) {
		ast.Inspect(n, func(n ast.Node) bool {
			if b, ok := n.(*ast.BinaryExpr); ok && (b.Op == token.EQL || b.Op == token.NEQ) && (casa(b.X, b.Y) || casa(b.Y, b.X)) {
				*out = append(*out, b.Pos())
			}
			return true
		})
	}
	var out []token.Pos
	comparacoes(f.Arquivo, func(a, b ast.Expr) bool { x := argDeDigits(a); return x != nil && igual(x, b) }, &out)
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		s, ok := n.(*ast.IfStmt)
		if !ok || s.Init == nil {
			return true
		}
		a, ok := s.Init.(*ast.AssignStmt)
		if !ok || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
			return true
		}
		v, ok := a.Lhs[0].(*ast.Ident)
		x := argDeDigits(a.Rhs[0])
		if !ok || x == nil {
			return true
		}
		comparacoes(s.Cond, func(a, b ast.Expr) bool {
			id, ok := ast.Unparen(a).(*ast.Ident)
			return ok && id.Name == v.Name && igual(x, b)
		}, &out)
		return true
	})
	return out
}

func TestNinguemComparaDigitsComOProprioTexto(t *testing.T) {
	guardaDeFontesCom(t, false, func(f arqtest.Fonte) int { return len(digitsComparadoAoTexto(f)) }, nil,
		"troque br.Digits(x) != x por !br.SoDigitos(x) (com x != \"\" && onde o vazio passava) ou br.DigitosExatos(x, n)")
}

func TestDigitsComparadoAoTextoPegaOTrecho(t *testing.T) {
	pega := []string{
		`if br.Digits(token) != token { return }`,
		`if len(s) == 2 && br.Digits(s) == s { return }`,
		`if br.Digits(c.Convenio) != c.Convenio { return }`,
		`if br.Digits(t[8:19]) == t[8:19] { return }`,
		`if x == br.Digits(x) { return }`,
		`if (br.Digits(x)) != (x) { return }`,
		`if d := br.Digits(c.Convenio); len(d) != 5 || d != c.Convenio { return }`,
		`if m := br.Digits(modalidade); m == "" || modalidade == m { return }`,
	}
	for _, src := range pega {
		f := arqtest.Plantada(t, "plantado.go", "package p\nfunc f() {\n"+src+"\n}\n")
		if n := len(digitsComparadoAoTexto(f)); n != 1 {
			t.Errorf("esperava 1 achado em %q, achou %d", src, n)
		}
	}
	for _, src := range []string{
		`if br.Digits(partes[2]) != e.CEP { return }`,
		`if br.Digits(x) == "" { return }`,
		`if d := br.Digits(x); d != y { return }`,
		`if d := br.Digits(x); d == "" || len(d) > 12 { return }`,
		`if outro.Digits(x) != x { return }`,
		`d := br.Digits(x); if d != y { return }`,
	} {
		f := arqtest.Plantada(t, "plantado.go", "package p\nfunc f() {\n"+src+"\n}\n")
		if n := len(digitsComparadoAoTexto(f)); n != 0 {
			t.Errorf("a guarda reprovaria sem motivo %q (%d achado(s))", src, n)
		}
	}
}

// As conferências que o DUP-96 trocou fora de bancos/api (lá, TestTrocasDoDUP96NosBancosDaoAMesmaResposta), guardadas como eram
// para provar a mesma resposta (regra 11), com o vazio conferido linha a linha.
func TestTrocasDoDUP96DaoAMesmaResposta(t *testing.T) {
	cpf := "12345678909"
	for _, c := range []struct {
		onde          string
		antiga, atual func(string) bool
	}{
		{"contabilidade/coleta cod2 (aceita)",
			func(s string) bool { return len(s) == 2 && Digits(s) == s },
			func(s string) bool { return DigitosExatos(s, 2) }},
		{"fiscal/notas config_csc ID do token (recusa; o vazio passa)",
			func(s string) bool { return Digits(s) != s },
			func(s string) bool { return s != "" && !SoDigitos(s) }},
		{"fiscal/sefaz documento_icp CPF do titular (aceita)",
			func(t string) bool { return len(t) >= 19 && Digits(t[8:19]) == t[8:19] },
			func(t string) bool { return len(t) >= 19 && SoDigitos(t[8:19]) }},
		{"consultas CNPJ alfanumérico (d tem 14 caracteres: ValidCNPJ antes)",
			func(d string) bool { return len(d) == 14 && d != Digits(d) },
			func(d string) bool { return len(d) == 14 && !SoDigitos(d) }},
		{"itens ValidEAN13 (parte dos dígitos)",
			func(c string) bool { return len(c) == 13 && Digits(c) == c },
			func(c string) bool { return DigitosExatos(c, 13) }},
		{"itens validar codigo_barras (parte dos dígitos)",
			func(c string) bool { d := Digits(c); return c != "" && len(d) == 13 && d == c },
			func(c string) bool { return DigitosExatos(c, 13) }},
	} {
		for _, s := range []string{"", "0", "00", "12", "123", "12-3", "١٢", "12a", "1\n", " 1", "1\xff",
			"7890000000012", "789000000001", "78900000000123", "789000000001a", "789000000001١",
			"20.1.1.1" + cpf + "00", "2010101" + cpf + "0", "20101010" + cpf, "20101010" + cpf[:10] + "x", "20101010" + cpf[:9] + "١", "11222333000181", "12ABC34501DE35", "1122233300018١"} {
			if antes, agora := c.antiga(s), c.atual(s); antes != agora {
				t.Errorf("%s (%q): antes %v, agora %v", c.onde, s, antes, agora)
			}
		}
	}
}

// SoZeros é o strings.Trim(s, "0") == "" espalhado pelos pacotes (DUP-99): a tabela compara com a forma antiga em cada caso.
func TestSoZeros(t *testing.T) {
	for _, s := range []string{"", "0", "000", "010", " 0", "a", "0a0", "00000000000000", "١٠"} {
		antigo := strings.Trim(s, "0") == ""
		if got := SoZeros(s); got != antigo {
			t.Errorf("SoZeros(%q) = %v, o strings.Trim dá %v", s, got, antigo)
		}
	}
	for _, c := range []struct {
		s    string
		quer bool
	}{{"", true}, {"0", true}, {"000", true}, {"010", false}, {" 0", false}, {"a", false}} {
		if got := SoZeros(c.s); got != c.quer {
			t.Errorf("SoZeros(%q) = %v, queria %v", c.s, got, c.quer)
		}
	}
}

// Guarda de arquitetura (DUP-99): ninguém compara strings.Trim(x, "0") com o vazio fora daqui; use br.SoZeros(x).
// Pega strings.Trim e strings.TrimLeft com um argumento simples ou uma chamada (strings.Trim(strings.TrimSpace(x), "0")).
var conferenciaTrimZeros = regexp.MustCompile(`strings\.Trim(?:Left)?\([^,\n]+, "0"\) ?(?:==|!=) ?""`)

func TestNinguemComparaTrimDeZerosNaMao(t *testing.T) {
	guardaDeFontes(t, conferenciaTrimZeros, map[string]excecao{}, "troque strings.Trim(x, \"0\") == \"\" por br.SoZeros(x)")
}

func TestConferenciaTrimZerosPegaOTrecho(t *testing.T) {
	for _, src := range []string{
		`if cod == "" || strings.Trim(cod, "0") == "" {`,
		`if v := string(i.Variacao); v != "" && strings.Trim(v, "0") != "" {`,
		`return strings.TrimLeft(x, "0") == ""`,
		`if strings.Trim(strings.TrimSpace(x), "0") != "" {`,
	} {
		if !conferenciaTrimZeros.MatchString(src) {
			t.Errorf("a guarda deixaria passar: %q", src)
		}
	}
	for _, src := range []string{
		`if !br.SoZeros(cod) {`,
		`if strings.Trim(x, "0123456789") != "" {`,
		`y := strings.Trim(x, "0")`,
	} {
		if conferenciaTrimZeros.MatchString(src) {
			t.Errorf("a guarda reprovaria sem motivo: %q", src)
		}
	}
}
