package arquitetura

import (
	"go/ast"
	"slices"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// Casos plantados (QUAL-23): cada guarda de arquitetura é uma função sobre *ast.File; aqui ela vê, com texto, o nome normal,
// o apelido, os dois imports do mesmo pacote no mesmo arquivo e o import com ponto, e não acusa variável local de mesmo nome.

// arquivoPlantado escreve um arquivo `package x` com os imports e o corpo dados e devolve o AST.
func arquivoPlantado(t *testing.T, imports, corpo string) *ast.File {
	t.Helper()
	return arqtest.Plantada(t, "x.go", "package x\n\n"+imports+"\n\n"+corpo+"\n").Arquivo
}

type casoPlantado struct {
	nome, imports, corpo string
	acha                 bool
}

func TestGuardaClienteHTTPPlantada(t *testing.T) {
	casos := []casoPlantado{
		{"Client com o nome normal", `import "net/http"`, `var c = http.Client{}`, true},
		{"Transport", `import "net/http"`, `var c = &http.Transport{}`, true},
		{"DefaultClient", `import "net/http"`, `var c = http.DefaultClient`, true},
		{"atalho Get", `import "net/http"`, `func f() { http.Get("x") }`, true},
		{"apelido", `import h "net/http"`, `var c = h.Client{}`, true},
		{"2 apelidos, usa o primeiro", `import (
	h "net/http"
	"net/http"
)`, `func f() { h.Get("x") }`, true},
		{"2 apelidos, usa o segundo", `import (
	h "net/http"
	"net/http"
)`, `func f() { http.Get("x") }`, true},
		{"2 apelidos, os dois usados", `import (
	h "net/http"
	"net/http"
)`, `var a, b = h.DefaultClient, http.Client{}`, true},
		{"variável local http sem o import", `import "strings"`, `func f(http *T) { http.Get("x"); _ = strings.ToUpper }`, false},
		{"variável local http com o pacote apelidado", `import h "net/http"`, `func f(http *T) { http.Get("x"); _ = h.StatusOK }`, false},
		{"importa só para constante", `import "net/http"`, `var s = http.StatusOK`, false},
		{"import com ponto: sem http.X a procurar (limitação conhecida; nenhum no código real)", `import . "net/http"`, `var c = Client{}`, false},
	}
	rodaPlantados(t, casos, func(f *ast.File) bool { return len(clienteHTTPNovo(f)) > 0 })
}

func TestGuardaParseFloatPlantada(t *testing.T) {
	casos := []casoPlantado{
		{"nome normal", `import "strconv"`, `func f() { strconv.ParseFloat("1", 64) }`, true},
		{"apelido", `import sc "strconv"`, `func f() { sc.ParseFloat("1", 64) }`, true},
		{"2 apelidos, usa o primeiro", `import (
	sc "strconv"
	"strconv"
)`, `func f() { sc.ParseFloat("1", 64) }`, true},
		{"2 apelidos, usa o segundo", `import (
	sc "strconv"
	"strconv"
)`, `func f() { strconv.ParseFloat("1", 64) }`, true},
		{"pega a função como valor", `import "strconv"`, `var p = strconv.ParseFloat`, true},
		{"outra função do strconv", `import "strconv"`, `func f() { strconv.ParseInt("1", 10, 64) }`, false},
		{"variável local strconv sem o import", `import "strings"`, `func f(strconv *T) { strconv.ParseFloat("1", 64) }`, false},
		{"variável local strconv com o pacote apelidado", `import sc "strconv"`, `func f(strconv *T) { strconv.ParseFloat("1", 64); sc.Itoa(1) }`, false},
	}
	rodaPlantados(t, casos, func(f *ast.File) bool { return len(parseFloatUsos(f)) > 0 })
}

func TestGuardaRegistraRotaPlantada(t *testing.T) {
	const huma = `"github.com/danielgtaylor/huma/v2"`
	casos := []casoPlantado{
		{"huma.Register", `import ` + huma, `func f() { huma.Register(api, op, h) }`, true},
		{"verbo Get", `import ` + huma, `func f() { huma.Get(api, "/x", h) }`, true},
		{"apelido", `import hm ` + huma, `func f() { hm.Post(api, "/x", h) }`, true},
		{"2 apelidos, usa o primeiro", "import (\n\thm " + huma + "\n\t" + huma + "\n)", `func f() { hm.Delete(api, "/x", h) }`, true},
		{"2 apelidos, usa o segundo", "import (\n\thm " + huma + "\n\t" + huma + "\n)", `func f() { huma.Patch(api, "/x", h) }`, true},
		{"importa sem registrar rota", `import ` + huma, `func f() error { return huma.Error404NotFound("x") }`, false},
		{"variável local huma sem o import", `import "strings"`, `func f(huma *T) { huma.Register(api, op, h) }`, false},
		{"variável local huma com o pacote apelidado", `import hm ` + huma, `func f(huma *T) { huma.Register(api, op, h); _ = hm.Error404NotFound }`, false},
	}
	rodaPlantados(t, casos, registraRota)
}

func TestGuardaImportaBancoPlantada(t *testing.T) {
	casos := []casoPlantado{
		{"pgx com o nome normal", `import "github.com/jackc/pgx/v5"`, `var _ = pgx.ErrNoRows`, true},
		{"pgxpool", `import "github.com/jackc/pgx/v5/pgxpool"`, `var _ *pgxpool.Pool`, true},
		{"platform/db com apelido", `import d "nitrous/api/internal/platform/db"`, `var _ d.DB`, true},
		{"2 apelidos do mesmo pacote", `import (
	a "github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn"
)`, `var _ a.PgError`, true},
		{"import com ponto", `import . "github.com/jackc/pgx/v5"`, `var _ = ErrNoRows`, true},
		{"import em branco", `import _ "github.com/jackc/pgx/v5"`, ``, true},
		{"junto de um import inócuo", `import (
	"strings"
	"github.com/jackc/pgx/v5/pgconn"
)`, `var _ = strings.ToUpper`, true},
		{"pacote parecido não conta", `import "github.com/jackc/pgx/v5/pgtype"`, `var _ pgtype.Text`, false},
		{"sem import de banco", `import "strings"`, `var db = strings.ToUpper; var _ = db`, false},
		{"variável local pgx sem o import", `import "strings"`, `func f(pgx *T) { pgx.Query() }`, false},
	}
	rodaPlantados(t, casos, func(f *ast.File) bool { return importaAlgum(f, pacotesDeBanco) })
}

func TestGuardaImportaNetHTTPPlantada(t *testing.T) {
	casos := []casoPlantado{
		{"nome normal", `import "net/http"`, `var _ = http.StatusOK`, true},
		{"apelido", `import h "net/http"`, `var _ = h.StatusOK`, true},
		{"2 apelidos do mesmo pacote", `import (
	h "net/http"
	"net/http"
)`, `var _ = h.StatusOK`, true},
		{"import com ponto", `import . "net/http"`, `var _ = StatusOK`, true},
		{"import em branco", `import _ "net/http"`, ``, true},
		{"net/http/httptest não conta", `import "net/http/httptest"`, `var _ = httptest.NewRecorder`, false},
		{"variável local http sem o import", `import "strings"`, `func f(http *T) { http.Get("x") }`, false},
	}
	rodaPlantados(t, casos, func(f *ast.File) bool { return importaAlgum(f, []string{modNetHTTP}) })
}

// rodaPlantados planta cada caso e confere se a guarda acha (ou não) o que o caso diz.
func rodaPlantados(t *testing.T, casos []casoPlantado, guarda func(*ast.File) bool) {
	t.Helper()
	for _, c := range casos {
		if got := guarda(arquivoPlantado(t, c.imports, c.corpo)); got != c.acha {
			t.Errorf("%s: a guarda achou=%v, esperava %v\n%s\n%s", c.nome, got, c.acha, c.imports, c.corpo)
		}
	}
}

// A exceção justificada vale pelo arquivo (excecoes_test.go): o que está na lista passa, o que não está é novo e a exceção
// sem violação é obsoleta. A pasta de casa do cliente HTTP também passa.
func TestGuardaExcecoesPlantada(t *testing.T) {
	excecoes := map[string]string{"internal/a/a.go": "motivo escrito"}
	novas, obsoletas := comparaExcecoes([]string{"internal/a/a.go", "internal/b/b.go"}, excecoes)
	if !slices.Equal(novas, []string{"internal/b/b.go"}) || len(obsoletas) != 0 {
		t.Errorf("novas=%v obsoletas=%v: só b.go é violação nova", novas, obsoletas)
	}
	novas, obsoletas = comparaExcecoes(nil, excecoes)
	if len(novas) != 0 || !slices.Equal(obsoletas, []string{"internal/a/a.go"}) {
		t.Errorf("novas=%v obsoletas=%v: a exceção sem violação deve sair da lista", novas, obsoletas)
	}
	for rel, quer := range map[string]bool{
		"internal/platform/rede/cliente.go": true,
		"internal/fiscal/sefaz/mtls.go":     true,
		"internal/vendas/http.go":           false,
		"internal/platform/redex/a.go":      false,
	} {
		if got := pastaDoClienteHTTP(rel); got != quer {
			t.Errorf("pastaDoClienteHTTP(%q)=%v, esperava %v", rel, got, quer)
		}
	}
}
