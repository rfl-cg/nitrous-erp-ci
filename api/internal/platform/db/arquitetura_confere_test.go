package db

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// DUP-67: a conferência «estes ids são da empresa» é db.ConferirIds (ou ContarIds/ExistemTodos) com uma Entidade do catálogo.
// A guarda reprova o texto SQL `count(DISTINCT id) FROM` fora de platform/db/confere.go: é a 9.ª cópia do `confere`. Desde o
// DUP-67b reprova também `count(*) FROM <tabela> [apelido] WHERE … id = ANY` (a mesma conferência contra a lista: o id é a
// chave, então count(*) conta os distintos). Uma contagem que não é essa conferência (ex.: «ao menos uma ativa», «quantas têm a
// movimentação errada») leva `// x:ok confere: <motivo>` na linha ou na de cima.
const marcadorConfere = "x:ok confere:"

var (
	reContaIds = regexp.MustCompile(`(?i)count\(\s*DISTINCT\s+id\s*\)\s+FROM`)
	// sem JOIN (só tabela e apelido antes do WHERE) e sem passar de um «;»; `\bid` não pega pai_id, item_id…
	reContaTodos = regexp.MustCompile(`(?is)count\(\s*\*\s*\)\s+FROM\s+[a-z_][a-z0-9_]*(?:\s+(?:AS\s+)?[a-z_][a-z0-9_]*)?\s+WHERE\b[^;]*?\bid\s*=\s*ANY\b`)
)

// achadosConfere devolve onde o arquivo escreve a consulta da conferência à mão.
func achadosConfere(src arqtest.Fonte) []string {
	var out []string
	ast.Inspect(src.Arquivo, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING || !(reContaIds.MatchString(lit.Value) || reContaTodos.MatchString(lit.Value)) {
			return true
		}
		if !arqtest.Liberada(src, lit.Pos(), marcadorConfere) {
			out = append(out, arqtest.Achado(src, lit.Pos(), "conferência de ids escrita à mão: use db.ConferirIds com uma db.Entidade (ou db.RegistrarEntidade)"))
		}
		return true
	})
	return out
}

func TestArquiteturaConfereNumLugarSo(t *testing.T) {
	var achados []string
	opcoes := arqtest.Opcoes{Pastas: []string{"internal", "cmd"}, Comentarios: true}
	for _, src := range arqtest.Fontes(t, filepath.Join("..", "..", ".."), opcoes) {
		if src.Rel == "internal/platform/db/confere.go" {
			continue
		}
		achados = append(achados, achadosConfere(src)...)
	}
	if len(achados) > 0 {
		t.Errorf("%d conferência(s) de ids fora do catálogo:\n%s", len(achados), strings.Join(achados, "\n"))
	}
}

func TestGuardaConfereReprovaCopiaPlantada(t *testing.T) {
	casos := []struct {
		nome, src string
		achados   int
	}{
		{"a 9.ª cópia do confere", "package x\n\nfunc confere() {\n\tq := map[string]string{\"lojas\": `SELECT count(DISTINCT id) FROM lojas WHERE id = ANY($1)`}\n\t_ = q\n}\n", 1},
		{"minúsculas e espaços", "package x\n\nvar q = \"select COUNT( distinct id )  from itens where id = any($1)\"\n", 1},
		{"liberada com motivo", "package x\n\n// x:ok confere: contagem de relatório, não confere ids recebidos\nvar q = `SELECT count(DISTINCT id) FROM pedidos`\n", 0},
		{"marcador sem motivo não libera", "package x\n\n// x:ok confere:\nvar q = `SELECT count(DISTINCT id) FROM pedidos`\n", 1},
		{"texto em comentário não conta", "package x\n\n// antes: SELECT count(DISTINCT id) FROM lojas\nvar q = 1\n", 0},
		{"count(*) contra a lista", "package x\n\nvar q = `SELECT count(*) FROM lojas WHERE id = ANY($1)`\n", 1},
		{"count(*) com filtro antes do id", "package x\n\nvar q = \"select COUNT( * ) from users where ativo and id = any($1)\"\n", 1},
		{"count(*) com apelido", "package x\n\nvar q = `SELECT count(*) FROM itens i WHERE i.deleted_at IS NULL AND i.id = ANY($1)`\n", 1},
		{"count(*) em várias linhas", "package x\n\nvar q = `SELECT count(*)\n\tFROM plano_contas\n\tWHERE id = ANY($1)`\n", 1},
		{"count(*) liberado com motivo", "package x\n\n// x:ok confere: ao menos uma ativa, não confere a empresa\nvar q = `SELECT count(*) FROM lojas WHERE ativo AND id = ANY($1)`\n", 0},
		{"count(*) de outra coluna não conta", "package x\n\nvar q = `SELECT count(*) FROM itens WHERE pai_id = ANY($1)`\n", 0},
		{"count(*) com JOIN não é a conferência", "package x\n\nvar q = `SELECT count(*) FROM itens i JOIN item_lojas l ON l.item_id = i.id WHERE i.id = ANY($1)`\n", 0},
		{"count(*) sem id = ANY não conta", "package x\n\nvar q = `SELECT count(*) FROM lojas WHERE ativo`\n", 0},
		{"count(*) não pula «;»", "package x\n\nvar q = `SELECT count(*) FROM lojas WHERE ativo; DELETE FROM x WHERE id = ANY($1)`\n", 0},
		{"chamada ao catálogo passa", "package x\n\nfunc f() { _ = db.ConferirIds(ctx, tx, f, \"loja_id\", db.Lojas, db.MsgRegistroInexistente, id) }\n", 0},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := achadosConfere(arqtest.Plantada(t, "plantado.go", c.src)); len(got) != c.achados {
				t.Fatalf("achados = %v, quer %d", got, c.achados)
			}
		})
	}
}
