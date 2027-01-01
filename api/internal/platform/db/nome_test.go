package db

import (
	"context"
	"errors"
	"go/ast"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/arqtest"
	"nitrous/api/internal/platform/db/dbtest"
)

// txNome é o dbtest.Gravador que responde ao QueryRow com o nome pedido; o SQL lido fica em Chamadas.
func txNome(nome string) *dbtest.Gravador {
	return &dbtest.Gravador{Responder: func(dbtest.Chamada) dbtest.Resposta { return dbtest.Resposta{Valores: []any{nome}} }}
}

func TestNomeDeSemBanco(t *testing.T) {
	ctx, id := context.Background(), uuid.New()
	if nome, achou, err := NomeDe(ctx, txNome("Loja Centro"), "lojas", id); nome != "Loja Centro" || !achou || err != nil {
		t.Fatalf("achada: %q %v %v", nome, achou, err)
	}
	if nome, achou, err := NomeDe(ctx, dbtest.SemLinha(), "itens", id); nome != "" || achou || err != nil {
		t.Fatalf("sem linha: %q %v %v", nome, achou, err)
	}
	boom := errors.New("boom")
	if _, achou, err := NomeDe(ctx, dbtest.Falhando(boom), "users", id); achou || !errors.Is(err, boom) {
		t.Fatalf("erro de banco deveria voltar: %v %v", achou, err)
	}
	for _, tab := range []string{"pedidos", "lojas; DROP TABLE users", "", "Lojas"} {
		if _, achou, err := NomeDe(ctx, dbtest.SemLinha(), tab, id); achou || err == nil || errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("tabela %q fora da lista deveria ser erro de programação: %v %v", tab, achou, err)
		}
		if _, _, err := NomeDeComExcluidos(ctx, dbtest.SemLinha(), tab, id); err == nil {
			t.Errorf("tabela %q fora da lista (com excluídos) deveria dar erro", tab)
		}
	}
	// o filtro de «não excluído» de cada tabela, e a variante que o dispensa
	casos := []struct {
		tab, filtro string
		excluidos   bool
	}{{"itens", "deleted_at IS NULL", false}, {"pessoas", "deleted_at IS NULL", false}, {"lojas", "true", false}, {"users", "true", false},
		{"itens", "true", true}, {"pessoas", "true", true}}
	for _, c := range casos {
		f := NomeDe
		if c.excluidos {
			f = func(ctx context.Context, tx pgx.Tx, tab string, id uuid.UUID) (string, bool, error) {
				return NomeDeComExcluidos(ctx, tx, tab, id)
			}
		}
		tx := txNome("x")
		if _, _, err := f(ctx, tx, c.tab, id); err != nil {
			t.Fatal(err)
		}
		sql := tx.Chamadas[0].SQL
		if want := "SELECT nome FROM " + c.tab + " WHERE id = $1 AND " + c.filtro; sql != want {
			t.Errorf("SQL de %s (excluídos=%v) = %q, quer %q", c.tab, c.excluidos, sql, want)
		}
	}
}

// DUP-133: o nome de loja, usuário, item ou pessoa por id só se lê por db.NomeDe (ou db.NomeDeComExcluidos). A guarda reprova a
// consulta `SELECT nome FROM (lojas|users|itens|pessoas) WHERE id = $1` escrita fora de platform/db; a que tem filtro de negócio
// (tipo, papel, tenant_id, FOR NO KEY UPDATE…) fica com `//nome:ok motivo` na linha ou na de cima.
var reNomePorID = regexp.MustCompile(`(?is)SELECT\s+nome\s+FROM\s+(lojas|users|itens|pessoas)\s+WHERE\s+id\s*=\s*\$1`)

func achadosNomePorID(src arqtest.Fonte) []string {
	var out []string
	for _, pos := range arqtest.SemMotivo(src.Fset, src.Arquivo, "nome:ok") {
		out = append(out, arqtest.Achado(src, pos, "//nome:ok sem motivo"))
	}
	ast.Inspect(src.Arquivo, func(n ast.Node) bool {
		l, ok := n.(*ast.BasicLit)
		if !ok || l.Kind != token.STRING {
			return true
		}
		s, err := strconv.Unquote(l.Value)
		if err != nil || !reNomePorID.MatchString(s) {
			return true
		}
		// o comentário vale na linha onde o texto SQL começa
		if !arqtest.Liberada(src, l.Pos(), "nome:ok") {
			out = append(out, arqtest.Achado(src, l.Pos(), "nome por id lido na mão: use db.NomeDe (ou marque //nome:ok motivo se há filtro de negócio)"))
		}
		return true
	})
	return out
}

func TestGuardaNomePorIDSoPeloNomeDe(t *testing.T) {
	for _, src := range arqtest.Fontes(t, filepath.Join("..", "..", ".."), opcoesForaDoDb) {
		for _, m := range achadosNomePorID(src) {
			t.Error(m)
		}
	}
}

func TestGuardaNomePorIDReconhecePlantada(t *testing.T) {
	const cab = "package x\nfunc f() {\n"
	casos := []struct {
		nome, corpo string
		achados     int
	}{
		{"acha lojas", "_ = tx.QueryRow(ctx, `SELECT nome FROM lojas WHERE id = $1`, id)\n", 1},
		{"acha users, aspas e minúsculas", "_ = tx.QueryRow(ctx, \"select nome from users where id=$1\", id)\n", 1},
		{"acha itens com filtro", "_ = tx.QueryRow(ctx, `SELECT nome FROM itens WHERE id = $1 AND tipo = 'produto'`, id)\n", 1},
		{"acha pessoas dentro de subconsulta", "_ = tx.QueryRow(ctx, `SELECT coalesce((SELECT nome FROM pessoas WHERE id=$1),'')`, id)\n", 1},
		{"acha em duas linhas de SQL", "_ = tx.QueryRow(ctx, `SELECT nome\n FROM lojas\n WHERE id = $1`, id)\n", 1},
		{"libera com motivo na linha de cima", "//nome:ok filtra por papel de cliente\n_ = tx.QueryRow(ctx, `SELECT nome FROM pessoas WHERE id = $1 AND papel = 'cliente'`, id)\n", 0},
		{"libera com motivo na mesma linha", "_ = tx.QueryRow(ctx, `SELECT nome FROM lojas WHERE id = $1 FOR NO KEY UPDATE`, id) //nome:ok trava a linha\n", 0},
		{"marcador sem motivo não libera", "//nome:ok\n_ = tx.QueryRow(ctx, `SELECT nome FROM lojas WHERE id = $1`, id)\n", 2},
		{"não acha outra tabela", "_ = tx.QueryRow(ctx, `SELECT nome FROM grupos WHERE id = $1`, id)\n", 0},
		{"não acha outra coluna", "_ = tx.QueryRow(ctx, `SELECT codigo FROM itens WHERE id = $1`, id)\n", 0},
		{"não acha busca por outra chave", "_ = tx.QueryRow(ctx, `SELECT nome FROM itens WHERE codigo = $1`, id)\n", 0},
		{"não acha o texto num comentário", "// SELECT nome FROM lojas WHERE id = $1\n", 0},
	}
	for _, c := range casos {
		if got := achadosNomePorID(arqtest.Plantada(t, c.nome+".go", cab+c.corpo+"}\n")); len(got) != c.achados {
			t.Errorf("%s: esperava %d achado(s), veio %d: %v", c.nome, c.achados, len(got), got)
		}
	}
}
