package importacao

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// reImportacoesAMao acha as consultas que o Repo concentra: o INSERT do rascunho e as duas leituras (a lista e o detalhe, ambas
// começam por `SELECT id, entidade, arquivo,`) (DUP-151), e os UPDATE de `mapeamento` e o que conclui com `importados = $n` (DUP-222).
// O `SELECT mapeamento` da última importação concluída é outro assunto e fica de fora.
var reImportacoesAMao = regexp.MustCompile(`(?is)INSERT\s+INTO\s+importacoes\b|SELECT\s+id,\s*entidade,\s*arquivo,[^;]*?FROM\s+importacoes\b|UPDATE\s+importacoes\s+SET\s+mapeamento\b|UPDATE\s+importacoes\s+SET\s+status\s*=[^;]*?importados\s*=\s*\$`)

// reUpdateImportacoes acha qualquer UPDATE da tabela. Fora do Repo só o financeiro tem os seus (DUP-222): reservar a importação
// (`importando`), guardar o lançamento de cada linha em `criados` e concluir contando por `criados`.
var reUpdateImportacoes = regexp.MustCompile(`(?i)UPDATE\s+importacoes\b`)

const arquivoComUpdateProprio = "financeiro/lancamentos_importacao.go"

// textoLiteral devolve o valor de um texto Go; ok é falso se n não é um texto.
func textoLiteral(n ast.Node) (string, bool) {
	if e, ehExpr := n.(ast.Expr); ehExpr {
		n = ast.Unparen(e)
	}
	lit, ok := n.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	texto, err := strconv.Unquote(lit.Value)
	if err != nil {
		texto = lit.Value
	}
	return texto, true
}

// partesDaSoma achata `a + b + c` nas parcelas (cada uma, textos ou não); ok é falso se n não é uma soma.
func partesDaSoma(n ast.Node) (partes []ast.Expr, ok bool) {
	if e, ehExpr := n.(ast.Expr); ehExpr {
		n = ast.Unparen(e)
	}
	bin, ok := n.(*ast.BinaryExpr)
	if !ok || bin.Op != token.ADD {
		return nil, false
	}
	for _, e := range []ast.Expr{bin.X, bin.Y} {
		if sub, ehSoma := partesDaSoma(e); ehSoma {
			partes = append(partes, sub...)
		} else {
			partes = append(partes, e)
		}
	}
	return partes, true
}

// achadosImportacoesAMao devolve as mensagens do arquivo (src.Rel é relativo a api/internal) que escreve essas consultas à mão.
// Cada texto (`*ast.BasicLit`) é lido sozinho, como em `achadosConfere` (db/arquitetura_confere_test.go): o `[^;]*?` das
// expressões não atravessa de um texto para o outro (ROB-82), e comentário nunca é lido. Texto montado por `+`
// (`"SELECT id, entidade, " + "arquivo, … FROM importacoes"`) é um texto só: lê-se a soma inteira, de cima para baixo, com um
// «?» no lugar do que não é texto (uma variável no meio), como a regex do arquivo inteiro lia; não se desce nos pedaços já lidos.
func achadosImportacoesAMao(src arqtest.Fonte) []string {
	if strings.HasPrefix(src.Rel, "platform/importacao/") {
		return nil
	}
	var out []string
	var visita func(n ast.Node) bool
	acha := func(n ast.Node, texto string) {
		for range reImportacoesAMao.FindAllStringIndex(texto, -1) {
			out = append(out, arqtest.Achado(src, n.Pos(), "consulta de `importacoes` escrita à mão: use importacao.Repo (Criar, Ler, Listar, GravarMapeamento, Concluir) (DUP-151, DUP-222)"))
		}
		if src.Rel != arquivoComUpdateProprio {
			for range reUpdateImportacoes.FindAllStringIndex(texto, -1) {
				out = append(out, arqtest.Achado(src, n.Pos(), "UPDATE de `importacoes` escrito à mão: ponha o método no importacao.Repo (DUP-222)"))
			}
		}
	}
	visita = func(n ast.Node) bool {
		if texto, ok := textoLiteral(n); ok {
			acha(n, texto)
			return false
		}
		partes, soma := partesDaSoma(n)
		if !soma {
			return true
		}
		var junto strings.Builder
		temTexto := false
		for _, e := range partes {
			if texto, ok := textoLiteral(e); ok {
				junto.WriteString(texto)
				temTexto = true
			} else {
				junto.WriteString(" ? ")
			}
		}
		if !temTexto {
			return true // soma de números ou de variáveis: segue para os pedaços
		}
		acha(n, junto.String())
		for _, e := range partes { // o que não é texto pode ter textos dentro (argumento de chamada)
			if _, ok := textoLiteral(e); !ok {
				ast.Inspect(e, visita)
			}
		}
		return false
	}
	ast.Inspect(src.Arquivo, visita)
	return out
}

func TestImportacoesSoPeloRepo(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	for _, f := range arqtest.Fontes(t, raiz, arqtest.Opcoes{}) {
		for _, m := range achadosImportacoesAMao(f) {
			t.Error(m)
		}
	}
}

func TestGuardaImportacoesReconheceOsCasosPlantados(t *testing.T) {
	// src é o corpo de `var _ = []string{…}`: cada texto separado por vírgula.
	casos := []struct {
		nome string
		rel  string
		src  string
		quer int
	}{
		{"insert", "x/a.go", "`INSERT INTO importacoes (id, tenant_id) VALUES ($1, app_tenant())`", 1},
		{"insert em outra linha", "x/a.go", "`INSERT INTO\n\t\timportacoes (id)`", 1},
		{"insert em texto com aspas", "x/a.go", "\"INSERT INTO\\n importacoes (id)\"", 1},
		{"detalhe", "x/a.go", "`SELECT id, entidade, arquivo, status, colunas, mapeamento, linhas, total, importados, erros, created_at, concluida_at FROM importacoes WHERE id = $1`", 1},
		{"lista", "x/a.go", "`SELECT id, entidade, arquivo, status, total, importados, erros, created_at, concluida_at FROM importacoes WHERE entidade = $1 ORDER BY created_at DESC LIMIT 50`", 1},
		{"texto de várias linhas", "x/a.go", "`SELECT id, entidade,\n\t\tarquivo, status\n\tFROM importacoes\n\tWHERE id = $1`", 1},
		{"com «;» no meio de um texto só continua achando", "x/a.go", "`SELECT 1; SELECT id, entidade, arquivo, x FROM importacoes`", 1},
		{"os três juntos", "x/a.go", "`INSERT INTO importacoes (id)`, `SELECT id, entidade, arquivo, x FROM importacoes`, `SELECT id, entidade, arquivo, y FROM importacoes`", 3},
		{"o Repo pode", "platform/importacao/importacao.go", "`INSERT INTO importacoes (id)`, `SELECT id, entidade, arquivo, x FROM importacoes`", 0},
		{"mapeamento à mão", "x/a.go", "`UPDATE importacoes SET mapeamento = $2 WHERE id = $1`", 2},
		{"conclusão à mão", "x/a.go", "`UPDATE importacoes SET status = 'concluida', importados = $2, erros = $3, linhas = '[]', concluida_at = now() WHERE id = $1`", 2},
		{"qualquer UPDATE fora do Repo", "x/a.go", "`UPDATE importacoes SET status = 'importando' WHERE id = $1`", 1},
		{"o financeiro tem o andamento por chave", "financeiro/lancamentos_importacao.go", "`UPDATE importacoes SET criados = criados || x WHERE id = $1`, `UPDATE importacoes SET status = 'concluida', importados = (SELECT count(*) FROM jsonb_object_keys(criados)) WHERE id = $1`", 0},
		{"mas o mapeamento não, nem lá", "financeiro/lancamentos_importacao.go", "`UPDATE importacoes SET mapeamento = $2 WHERE id = $1`", 1},
		{"última concluída fica", "x/a.go", "`SELECT mapeamento FROM importacoes WHERE entidade = $1 AND status = 'concluida'`", 0},
		// ROB-82: o SELECT de outra tabela e o `FROM importacoes` de outro texto não se juntam (a regex sobre o arquivo inteiro os juntava).
		{"dois textos vizinhos não se juntam", "x/a.go", "`SELECT id, entidade, arquivo, x FROM outra`, `SELECT 1 FROM importacoes`", 0},
		{"dois textos em linhas separadas não se juntam", "x/a.go", "`SELECT id, entidade, arquivo, x FROM outra`,\n\t`SELECT mapeamento FROM importacoes`", 0},
		// Texto montado por «+»: a regex do arquivo inteiro achava; lido por expressão, também (e sem contar duas vezes).
		{"concatenação de 2 textos", "x/a.go", "\"SELECT id, entidade, arquivo, \" + \"status FROM importacoes\"", 1},
		{"concatenação de 3 textos", "x/a.go", "\"SELECT id, \" + \"entidade, arquivo, \" + \"x FROM importacoes\"", 1},
		{"concatenação do UPDATE com importados", "x/a.go", "\"UPDATE importacoes SET status = 'concluida', \" + \"importados = $1\"", 2},
		{"concatenação em várias linhas", "x/a.go", "\"SELECT id, entidade, arquivo, \" +\n\t\t\"status FROM importacoes WHERE id = $1\"", 1},
		{"concatenação com variável no meio: lida como uma só", "x/a.go", "\"SELECT id, entidade, arquivo, \" + cols + \" FROM importacoes\"", 1},
		{"concatenação com chamada que traz outro texto", "x/a.go", "\"x\" + f(\"INSERT INTO importacoes (id)\")", 1},
		{"concatenação de outra tabela e outro texto separado", "x/a.go", "\"SELECT id, entidade, arquivo, x FROM outra\" + \", \",\n\t`SELECT 1 FROM importacoes`", 0},
		{"UPDATE de conclusão e importados de outro texto", "x/a.go", "`UPDATE importacoes SET status = $1`, `SELECT importados = $2`", 1},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			src := "package x\n\nvar _ = []string{\n\t" + c.src + ",\n}\n"
			if got := achadosImportacoesAMao(arqtest.Plantada(t, c.rel, src)); len(got) != c.quer {
				t.Fatalf("%d achados, quer %d: %v", len(got), c.quer, got)
			}
		})
	}
	t.Run("comentário não conta", func(t *testing.T) {
		src := "package x\n\n// INSERT INTO importacoes (id) é do Repo\nvar x = 1 // UPDATE importacoes SET a = 1\n"
		if got := achadosImportacoesAMao(arqtest.Plantada(t, "x/a.go", src)); len(got) != 0 {
			t.Fatalf("achados = %v, quer nenhum", got)
		}
	})
}
