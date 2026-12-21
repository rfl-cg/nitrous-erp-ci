package arqtest

import (
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// QUAL-56: documento (CPF/CNPJ) não volta a ser reduzido a só dígitos. O CNPJ alfanumérico tem letras, e tirá-las grava, busca ou
// compara outro documento (ROB-131 a ROB-136). Para ler o documento use br.DocCNPJ/br.Doc (br.DocDeTexto em texto de fora), br.ValidDoc
// para conferir e db.DocumentoSQL(coluna) no SQL. A parte do web é do scripts/check-digitos.mjs.
//
// Limites: a guarda reconhece o documento pelo nome (documento, cnpj, doc) no argumento ou no destino; valor com outro nome
// (`br.Digits(d)`) passa.

var nomeDeDocumento = regexp.MustCompile(`(?i:documento|cnpj)|^doc$|^docs?[A-Z_]|Doc$`)

// falaDeDocumento diz se a expressão cita documento ou CNPJ em algum nome (variável, campo) ou chave de mapa.
func falaDeDocumento(e ast.Node) bool {
	achou := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Ident:
			achou = achou || nomeDeDocumento.MatchString(x.Name)
		case *ast.IndexExpr:
			if l, ok := x.Index.(*ast.BasicLit); ok && l.Kind == token.STRING {
				s, _ := strconv.Unquote(l.Value)
				achou = achou || nomeDeDocumento.MatchString(s)
			}
		}
		return !achou
	})
	return achou
}

// documentoEmDigitos devolve «arquivo:linha: msg» para cada br.Digits sobre documento ou CNPJ: pelo argumento
// (`br.Digits(p.Documento)`) ou pelo destino (`in.CNPJ = br.Digits(v)`, `Documento: br.Digits(v)`, `"cnpj": br.Digits(v)`).
func documentoEmDigitos(f Fonte) []string {
	brNome := NomeDoImport(f.Arquivo, "nitrous/api/internal/platform/br")
	if brNome == "" {
		return nil
	}
	chamada := func(e ast.Expr) *ast.CallExpr {
		c, ok := e.(*ast.CallExpr)
		if !ok || len(c.Args) != 1 || !EhSeletor(c.Fun, brNome, "Digits") {
			return nil
		}
		return c
	}
	vistas := map[*ast.CallExpr]bool{}
	var achados []string
	marcar := func(c *ast.CallExpr) {
		if c != nil && !vistas[c] {
			vistas[c] = true
			achados = append(achados, Achado(f, c.Pos(), "br.Digits sobre documento/CNPJ tira as letras do CNPJ alfanumérico: use br.DocCNPJ, br.Doc ou br.DocDeTexto (QUAL-56)"))
		}
	}
	// O destino que conta é o nome de fora: a chave do composto, o lado esquerdo da atribuição ou o nome declarado.
	destino := func(alvo ast.Expr, valor ast.Expr) {
		if l, ok := alvo.(*ast.BasicLit); ok && l.Kind == token.STRING {
			if s, _ := strconv.Unquote(l.Value); nomeDeDocumento.MatchString(s) {
				marcar(chamada(valor))
			}
		} else if falaDeDocumento(alvo) {
			marcar(chamada(valor))
		}
	}
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if c := chamada(x); c != nil && falaDeDocumento(c.Args[0]) {
				marcar(c)
			}
		case *ast.AssignStmt:
			if len(x.Lhs) == len(x.Rhs) {
				for i := range x.Lhs {
					destino(x.Lhs[i], x.Rhs[i])
				}
			}
		case *ast.ValueSpec:
			if len(x.Names) == len(x.Values) {
				for i := range x.Names {
					destino(x.Names[i], x.Values[i])
				}
			}
		case *ast.KeyValueExpr:
			destino(x.Key, x.Value)
		}
		return true
	})
	return achados
}

var (
	abreRegexpReplace = regexp.MustCompile(`(?i)\bregexp_replace\s*\(`)
	// o 2.º argumento que apaga tudo o que não é dígito ('\D' ou '[^0-9]'); quem guarda as letras usa '[^0-9A-Za-z]' e passa.
	apagaNaoDigito   = regexp.MustCompile(`^\s*E?'(?:\\\\?D|\[\^(?:0-9|\\\\?d)\])\+?'`)
	colunaDocumental = regexp.MustCompile(`(?i)documento|cnpj|\bdoc\b`)
)

// sqlDocumentoEmDigitos devolve a posição de cada `regexp_replace(<documento ou cnpj>, '\D', …)` no texto SQL.
func sqlDocumentoEmDigitos(sql string) []int {
	var out []int
	for _, m := range abreRegexpReplace.FindAllStringIndex(sql, -1) {
		prof, emTexto := 0, false
	argumento:
		for i := m[1]; i < len(sql); i++ {
			switch c := sql[i]; {
			case c == '\'':
				emTexto = !emTexto
			case emTexto:
			case c == '(':
				prof++
			case c == ')':
				if prof == 0 {
					break argumento
				}
				prof--
			case c == ',' && prof == 0:
				if colunaDocumental.MatchString(sql[m[1]:i]) && apagaNaoDigito.MatchString(sql[i+1:]) {
					out = append(out, m[0])
				}
				break argumento
			}
		}
	}
	return out
}

// textoConcatenado junta um literal ou uma soma de textos: dos pedaços que não são literal ficam os nomes
// (`… regexp_replace(` + doc + `, …` vira `regexp_replace(doc, …`), para a guarda ler a coluna. O SQL escrito dentro de um
// desses pedaços não entra aqui: é lido à parte, uma vez só.
func textoConcatenado(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			s, _ := strconv.Unquote(x.Value)
			return s
		}
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			return textoConcatenado(x.X) + textoConcatenado(x.Y)
		}
	}
	var nomes []string
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			nomes = append(nomes, id.Name)
		}
		return true
	})
	return " " + strings.Join(nomes, " ") + " " // os espaços não deixam o nome grudar no SQL vizinho
}

// documentoEmDigitosNoSQL devolve «arquivo:linha: msg» para cada SQL escrito no Go que reduz documento/CNPJ a dígitos.
func documentoEmDigitosNoSQL(f Fonte) []string {
	var achados []string
	var olha func(n ast.Node) bool
	olha = func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BinaryExpr:
			if x.Op != token.ADD {
				return true
			}
		case *ast.BasicLit:
			if x.Kind != token.STRING {
				return false
			}
		default:
			return true
		}
		e := n.(ast.Expr)
		for range sqlDocumentoEmDigitos(textoConcatenado(e)) {
			achados = append(achados, Achado(f, e.Pos(), "SQL que reduz documento/CNPJ a dígitos tira as letras do CNPJ alfanumérico: use db.DocumentoSQL(coluna) (QUAL-56)"))
		}
		// A soma já foi lida inteira: desce só nos pedaços que não são texto (uma chamada dentro dela pode ter o seu SQL).
		var pedacos func(ast.Expr)
		pedacos = func(p ast.Expr) {
			switch y := p.(type) {
			case *ast.BinaryExpr:
				pedacos(y.X)
				pedacos(y.Y)
			case *ast.BasicLit:
			default:
				ast.Inspect(y, olha)
			}
		}
		if b, ok := e.(*ast.BinaryExpr); ok {
			pedacos(b)
		}
		return false
	}
	ast.Inspect(f.Arquivo, olha)
	return achados
}

// documentoEmDigitosTeto é o teto por arquivo dos br.Digits sobre documento/CNPJ: só desce (a lista está também no PENDENCIAS.md).
var documentoEmDigitosTeto = map[string]Excecao{
	"internal/bancos/api/bb.go":              {N: 1, Motivo: semLetrasNoBanco},
	"internal/bancos/api/bradesco.go":        {N: 1, Motivo: semLetrasNoBanco},
	"internal/bancos/api/sicoob.go":          {N: 1, Motivo: semLetrasNoBanco},
	"internal/bancos/api/sicredi.go":         {N: 1, Motivo: semLetrasNoBanco},
	"internal/cadastros/pessoas.go":          {N: 1, Motivo: "CPF (pessoa física) só tem números; CNPJ e estrangeiro seguem outro ramo"},
	"internal/cadastros/planilhas.go":        {N: 1, Motivo: "só compara: decide PF quando o documento tem 11 posições e todas são números; o valor não muda"},
	"internal/canais/shopee/pedidos.go":      {N: 1, Motivo: "a origem é o CPF do comprador (buyer_cpf_id), que só tem números"},
	"internal/contabilidade/coleta.go":       {N: 1, Motivo: "SPED: só testa se há documento; o participante leva o documento por deDestinatario"},
	"internal/contabilidade/conta.go":        {N: 1, Motivo: "CNPJ do escritório com texto em volta, já aceito antes: só grava se os números formarem um CNPJ válido de 14 posições"},
	"internal/financeiro/cnab/cnab400.go":    {N: 2, Motivo: "CNAB 400: " + semLetrasNoBanco},
	"internal/financeiro/cnab/layout.go":     {N: 1, Motivo: "CNAB, tipo de inscrição, do pagador e da loja: " + semLetrasNoBanco + "; a loja com letras é recusada por validarBasico"},
	"internal/integracoes/jadlog/cliente.go": {N: 3, Motivo: "a integração da Jadlog só aceita CNPJ com 14 números (recusa o resto ao conectar)"},
	"internal/migracao/api_recursos.go":      {N: 1, Motivo: "GestãoClick: só testa se o campo CNPJ veio preenchido; o valor gravado é o original"},
}

const semLetrasNoBanco = "banco: o documento do pagador é campo numérico; conferirPagador recusa CNPJ com letras antes"

// sqlDocumentoEmDigitosTeto é o mesmo para o SQL, no Go e nas migrations: só desce.
var sqlDocumentoEmDigitosTeto = map[string]Excecao{
	"internal/relatorios/financeiro.go":         {N: 1, Motivo: "conta os números só para separar as colunas CPF e CNPJ; o alfanumérico é reconhecido ao lado (ROB-136) e o valor sai inteiro"},
	"migrations/1471_numeracao_cnpj_letras.sql": {N: 1, Motivo: "migration já aplicada: calcula a chave antiga (só dígitos) para copiar o contador"},
}

var comentarioSQL = regexp.MustCompile(`--[^\n]*`)

// TestDocumentoNaoViraSoDigitos percorre api/internal e api/cmd (sem testes) e as migrations.
func TestDocumentoNaoViraSoDigitos(t *testing.T) {
	raiz := filepath.Join("..", "..", "..") // api
	goAchou, sqlAchou := map[string]int{}, map[string]int{}
	msgs, msgsSQL := map[string][]string{}, map[string][]string{}
	for _, f := range Fontes(t, raiz, Opcoes{Pastas: []string{"cmd", "internal"}, PularPrefixos: []string{"internal/platform/br/"}}) {
		for _, a := range documentoEmDigitos(f) {
			goAchou[f.Rel]++
			msgs[f.Rel] = append(msgs[f.Rel], a)
		}
		for _, a := range documentoEmDigitosNoSQL(f) {
			sqlAchou[f.Rel]++
			msgsSQL[f.Rel] = append(msgsSQL[f.Rel], a)
		}
	}
	migrations, err := filepath.Glob(filepath.Join(raiz, "migrations", "*.sql"))
	if err != nil || len(migrations) == 0 {
		t.Fatalf("migrations: %d arquivo(s), %v", len(migrations), err)
	}
	for _, p := range migrations {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		rel := "migrations/" + filepath.Base(p)
		sql := comentarioSQL.ReplaceAllString(string(b), "")
		for _, pos := range sqlDocumentoEmDigitos(sql) {
			sqlAchou[rel]++
			msgsSQL[rel] = append(msgsSQL[rel], rel+": "+strings.TrimSpace(strings.SplitN(sql[pos:], "\n", 2)[0])+": use upper(regexp_replace(…, '[^0-9A-Za-z]', '', 'g')) (QUAL-56)")
		}
	}
	for _, rel := range ConfereExcecoes(t, goAchou, documentoEmDigitosTeto) {
		for _, m := range msgs[rel] {
			t.Error(m)
		}
	}
	for _, rel := range ConfereExcecoes(t, sqlAchou, sqlDocumentoEmDigitosTeto) {
		for _, m := range msgsSQL[rel] {
			t.Error(m)
		}
	}
}

func TestGuardaDoDocumentoEmDigitosReconhece(t *testing.T) {
	const imp = "package x\nimport \"nitrous/api/internal/platform/br\"\n"
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"campo Documento", imp + "func f(p P) { _ = br.Digits(p.Pagador.Documento) }\n", 1},
		{"variável cnpj", imp + "func f(cnpj string) { _ = br.Digits(cnpj) }\n", 1},
		{"variável doc", imp + "func f(doc string) { _ = len(br.Digits(doc)) }\n", 1},
		{"campo CNPJ composto", imp + "func f(in I) { _ = br.Digits(in.CNPJEscritorio) }\n", 1},
		{"chave de mapa", imp + "func f(c map[string]string) { _ = br.Digits(c[\"cnpj\"]) }\n", 1},
		{"dentro de chamada", imp + "func f(p P) { _ = br.Digits(strings.TrimSpace(p.Documento)) }\n", 1},
		{"destino na atribuição", imp + "func f(in *I, v string) { in.CNPJ = br.Digits(v) }\n", 1},
		{"destino na declaração", imp + "func f(v string) { var documento = br.Digits(v); _ = documento }\n", 1},
		{"destino no campo do composto", imp + "func f(v string) { _ = C{Documento: br.Digits(v)} }\n", 1},
		{"destino na chave de texto", imp + "func f(v string) { _ = map[string]any{\"numeroCpfCnpj\": br.Digits(v)} }\n", 1},
		{"destino e argumento contam uma vez", imp + "func f(d D) { doc := br.Digits(d.Documento); _ = doc }\n", 1},
		{"com apelido", "package x\nimport b \"nitrous/api/internal/platform/br\"\nfunc f(d D) { _ = b.Digits(d.Documento) }\n", 1},
		{"CPF e telefone passam", imp + "func f(c C) { _, _ = br.Digits(c.CPF), br.Digits(c.Telefone) }\n", 0},
		{"Doc e DocCNPJ passam", imp + "func f(c C) { c.Documento = br.Doc(c.Documento); c.CNPJ = br.DocCNPJ(c.CNPJ) }\n", 0},
		{"Docker não é documento", imp + "func f(docker string) { _ = br.Digits(docker) }\n", 0},
		{"só em comentário", imp + "// br.Digits(p.Documento)\nvar _ = br.Digits\n", 0},
		{"sem importar br", "package x\nfunc f(cnpj string) { _ = br.Digits(cnpj) }\n", 0},
	}
	for _, c := range casos {
		if got := documentoEmDigitos(Plantada(t, "x.go", c.src)); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}

func TestGuardaDoDocumentoEmDigitosNoSQLReconhece(t *testing.T) {
	casos := []struct {
		nome, corpo string
		achados     int
	}{
		{"texto cru", "_ = `SELECT regexp_replace(coalesce(c.documento,''), '\\D', '', 'g') FROM c`", 1},
		{"texto entre aspas", `_ = " OR regexp_replace(coalesce(p.documento,''),'\\D','','g') LIKE '%'"`, 1},
		{"coluna cnpj e classe 0-9", "_ = `regexp_replace(l.cnpj, '[^0-9]', '', 'g')`", 1},
		{"duas no mesmo texto", "_ = `regexp_replace(cnpj,'\\D','','g') = regexp_replace(documento,'\\D+','','g')`", 2},
		{"coluna em variável", "_ = `length(regexp_replace(` + doc + `,'\\D','','g'))`", 1},
		{"coluna em variável na soma longa", "_ = \"SELECT \" + x + ` regexp_replace(` + colDocumento + `,'\\D','','g') FROM t WHERE ` + y", 1},
		{"soma que começa por variável", "_ = x + `regexp_replace(cnpj,'\\D','','g')`", 1},
		{"SQL dentro de chamada na soma", "_ = `a` + f(`regexp_replace(cnpj,'\\D','','g')`)", 1},
		{"telefone passa", "_ = `regexp_replace(coalesce(p.telefone,''),'\\D','','g')`", 0},
		{"mantém as letras passa", "_ = `upper(regexp_replace(coalesce(cnpj, ''), '[^0-9A-Za-z]', '', 'g'))`", 0},
		{"documento só na outra chamada", "_ = `regexp_replace(nfe,'\\D','','g'), p.documento`", 0},
		{"só em comentário", "// regexp_replace(cnpj,'\\D','','g')\n_ = 1", 0},
	}
	for _, c := range casos {
		f := Plantada(t, "x.go", "package x\nfunc f() {\n"+c.corpo+"\n}\n")
		if got := documentoEmDigitosNoSQL(f); len(got) != c.achados {
			t.Errorf("%s: achou %d, queria %d (%v)", c.nome, len(got), c.achados, got)
		}
	}
}
