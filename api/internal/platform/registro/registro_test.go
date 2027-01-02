package registro_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"nitrous/api/internal/platform/arqtest"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/registro"
	"nitrous/api/internal/platform/reqid"
)

func registrar(t *testing.T, f func(*slog.Logger)) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	f(slog.New(registro.Novo(slog.NewJSONHandler(&buf, nil))))
	var out map[string]any
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatalf("linha inválida (%v): %s", err, buf.String())
	}
	return out
}

type comPanico struct{}

func (comPanico) Error() string { panic("quebrado") }

func TestCamposDoContexto(t *testing.T) {
	tenant, loja, usuario := uuid.New(), uuid.New(), uuid.New()
	ctx := reqid.Com(context.Background(), "op-1")
	ctx = registro.Requisicao(ctx, "Mozilla/5.0 (iPhone; CPU iPhone OS 18) Mobile/15E148")
	ctx = authctx.With(ctx, authctx.Principal{TenantID: tenant, LojaID: loja, UserID: usuario, Tipo: "usuario", Canal: "api"})
	l := registrar(t, func(log *slog.Logger) { log.InfoContext(ctx, "teste") })
	for campo, quer := range map[string]string{"tipo": "http", "operacao": "op-1", "empresa": tenant.String(), "loja": loja.String(), "usuario": usuario.String(), "canal": "api", "aparelho": "celular"} {
		if l[campo] != quer {
			t.Errorf("%s = %v, queria %s (%v)", campo, l[campo], quer, l)
		}
	}
	if l["agente"] != nil {
		t.Errorf("usuário não é agente: %v", l)
	}
}

func TestChamadaComONomeDeUmCampoNaoApagaOContexto(t *testing.T) {
	ctx := reqid.Com(context.Background(), "op-2")
	l := registrar(t, func(log *slog.Logger) { log.ErrorContext(ctx, "gravação perdida", "operacao", "salvar venda") })
	if l["operacao"] != "op-2" || l["operacao_detalhe"] != "salvar venda" {
		t.Fatalf("%v", l)
	}
}

// Nenhuma chamada toma o nome de um campo que só o contexto preenche, com ou sem contexto.
func TestChamadaNaoSobrescreveCampoReservado(t *testing.T) {
	ctx := reqid.Com(context.Background(), "op-3")
	ctx = authctx.With(ctx, authctx.Principal{TenantID: uuid.New(), LojaID: uuid.New(), UserID: uuid.New(), Canal: "api"})
	ctx = registro.Requisicao(ctx, "Mozilla/5.0 (Windows NT 10.0)")
	for _, c := range []context.Context{ctx, context.Background()} {
		for _, campo := range registro.Reservados {
			l := registrar(t, func(log *slog.Logger) { log.InfoContext(c, "x", campo, "da chamada") })
			if l[campo] == "da chamada" || l[campo+"_detalhe"] != "da chamada" {
				t.Errorf("%s: %v", campo, l)
			}
		}
	}
	l := registrar(t, func(log *slog.Logger) {
		log.ErrorContext(registro.Tarefa(context.Background(), "rotina"), "x", "tipo", "venda.criada")
	})
	if l["tipo"] != "tarefa" || l["tipo_detalhe"] != "venda.criada" {
		t.Fatalf("%v", l)
	}
}

func TestMascaraEstruturasNumerosEParMalFormado(t *testing.T) {
	type acesso struct {
		Senha string
		Loja  string `json:"loja"`
	}
	for nome, c := range map[string]struct {
		valor      any
		vaza, fica string
	}{
		"contagem de tokens":     {map[string]any{"tokens_entrada": 321, "token": "abc123def456"}, "abc123def456", `"tokens_entrada":321`},
		"campo de struct":        {acesso{Senha: "s3gr3do-da-loja", Loja: "Centro"}, "s3gr3do", "Centro"},
		"mapa aninhado":          {map[string]any{"cred": map[string]any{"token": "abc123def456", "n": 1}}, "abc123def456", `"n":1`},
		"chave do mapa":          {map[string]bool{"ana@nitrous.test": true}, "ana@", "[e-mail]"},
		"JSON em texto":          {`resposta {"access_token":"abc123","status":"ok"}`, "abc123", "status"},
		"bytes":                  {[]byte("cpf 529.982.247-25"), "529.982", "[documento]"},
		"bytes binários":         {[]byte{0xff, 0xfe}, "//4", "[2 bytes]"},
		"e comercial escapado":   {json.RawMessage(`{"de":"ana\u0026cia@nitrous.test"}`), "ana", "[e-mail]"},
		"e comercial em texto":   {`ana\u0026cia@nitrous.test`, "ana", "[e-mail]"},
		"CPF inteiro":            {52998224725, "52998224725", "[documento]"},
		"telefone inteiro":       {int64(1133334444), "1133334444", "[documento]"},
		"número dentro de lista": {[]int{11987654321}, "11987654321", "[documento]"},
	} {
		var buf bytes.Buffer
		slog.New(registro.Novo(slog.NewJSONHandler(&buf, nil))).Info("x", "detalhe", c.valor)
		if s := buf.String(); strings.Contains(s, c.vaza) || !strings.Contains(s, c.fica) {
			t.Errorf("%s: %s", nome, s)
		}
	}
	var buf bytes.Buffer
	log := slog.New(registro.Novo(slog.NewJSONHandler(&buf, nil)))
	var args []any
	args = append(args, "Maria Privada", "segundo", 52998224725, "ana@nitrous.test") // pares mal formados
	log.Info("x", args...)
	log.Info("y", slog.Group("Joana Privada", "id", 1))
	log.Info("z", "bytes", 12345678901, "evento", 1767225600)
	s := buf.String()
	for _, vaza := range []string{"Maria Privada", "52998224725", "ana@", "Joana"} {
		if strings.Contains(s, vaza) {
			t.Errorf("vazou %q: %s", vaza, s)
		}
	}
	for _, fica := range []string{"chave_invalida", `"bytes":12345678901`, `"evento":1767225600`} {
		if !strings.Contains(s, fica) {
			t.Errorf("perdeu %q: %s", fica, s)
		}
	}
}

func TestMascaraTodoTextoEOmiteChaveNaoPrevista(t *testing.T) {
	id := "11111111-2222-4333-8444-555555555555"
	pg := &pgconn.PgError{Code: "23505", ConstraintName: "clientes_email_uk", Message: `duplicate key value violates unique constraint "clientes_email_uk"`, Severity: "ERROR"}
	var buf bytes.Buffer
	log := slog.New(registro.Novo(slog.NewJSONHandler(&buf, nil))).With("detalhe", "cpf 529.982.247-25").WithGroup("g")
	log.Error("falha com maria.privada@nitrous.test",
		"motivo", "ligar (11) 98765-4321",
		"mensagem", "token=abcdefghij1234567890",
		"err", fmt.Errorf("gravar: %w", pg),
		"rotinas", []string{"joao@nitrous.test"},
		"id", id,
		slog.Group("cred", "documento", "529.982.247-25"),
		"nome_do_cliente", "Maria Privada",
		"panic", comPanico{})
	s := buf.String()
	for _, vaza := range []string{"maria.privada", "529.982.247-25", "98765-4321", "abcdefghij1234567890", "joao@", "Maria Privada"} {
		if strings.Contains(s, vaza) {
			t.Errorf("vazou %q: %s", vaza, s)
		}
	}
	for _, fica := range []string{id, "clientes_email_uk", "23505", `"codigo_erro":"23505"`, "[chave não prevista]", "[valor ilegível]", "[e-mail]"} {
		if !strings.Contains(s, fica) {
			t.Errorf("perdeu %q: %s", fica, s)
		}
	}
}

func TestRegistrarNuncaFalha(t *testing.T) {
	l := registrar(t, func(log *slog.Logger) {
		var e *pgconn.PgError
		log.Error("x", "err", e, "erro", errors.New("ok"))
	})
	if l["erro"] != "ok" {
		t.Fatalf("%v", l)
	}
}

func TestOperacoes(t *testing.T) {
	rodada := registro.Tarefa(context.Background(), "rotina")
	if registro.IDOperacao(rodada) == "" || registro.Origem(rodada) != "" {
		t.Fatal("rodada sem código")
	}
	empresa := registro.NovaOperacao(rodada)
	if registro.IDOperacao(empresa) == registro.IDOperacao(rodada) || registro.Origem(empresa) != registro.IDOperacao(rodada) {
		t.Fatal("a operação da empresa tem de ter a da rodada como origem")
	}
	entrega := registro.Entrega(rodada, "sino", "op-origem")
	if registro.Origem(entrega) != "op-origem" || registro.IDOperacao(entrega) == registro.IDOperacao(rodada) {
		t.Fatal("entrega")
	}
	// o id que veio de fora não leva dado pessoal ao banco
	if got := registro.IDOperacao(reqid.Com(context.Background(), "52998224725")); strings.Contains(got, "52998224725") {
		t.Fatalf("IDOperacao = %q", got)
	}
}

func TestClasseAparelho(t *testing.T) {
	for ua, quer := range map[string]string{
		"": "", "curl/8": "",
		"Mozilla/5.0 (Windows NT 10.0; Win64)":          "computador",
		"Mozilla/5.0 (Linux; Android 15; Pixel) Mobile": "celular",
		"Mozilla/5.0 (Linux; Kindle) Silk/120":          "tablet",
		"Mozilla/5.0 (Linux; Android 15; SM-X700)":      "tablet",
		"Mozilla/5.0 (iPad; CPU OS 18)":                 "tablet",
	} {
		if got := registro.ClasseAparelho(ua); got != quer {
			t.Errorf("%q: %q, queria %q", ua, got, quer)
		}
	}
}

// chavesDaChamada devolve as chaves escritas à mão numa chamada de registro (slog e o logger injetado, jobs.Go e Proteger).
func chavesDaChamada(c *ast.CallExpr) []string {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	pacote, _ := sel.X.(*ast.Ident)
	de := func(p string) bool { return pacote != nil && pacote.Name == p }
	ini := -1
	switch sel.Sel.Name {
	case "Debug", "Info", "Warn", "Error":
		if de("slog") {
			ini = 1
		}
	case "DebugContext", "InfoContext", "WarnContext", "ErrorContext":
		ini = 2
	case "Go":
		if de("jobs") {
			ini = 3
		}
	case "Proteger":
		if de("jobs") {
			ini = 3
		}
	case "With":
		if de("slog") {
			ini = 0
		}
	}
	if ini < 0 {
		return nil
	}
	var out []string
	texto := func(e ast.Expr) (string, bool) {
		l, ok := e.(*ast.BasicLit)
		if !ok || l.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(l.Value)
		return s, err == nil
	}
	for i := ini; i < len(c.Args); i++ {
		if k, ok := texto(c.Args[i]); ok {
			out = append(out, k)
			i++ // o valor
			continue
		}
		if a, ok := c.Args[i].(*ast.CallExpr); ok && len(a.Args) > 0 { // slog.String("chave", v)
			if s, ok := a.Fun.(*ast.SelectorExpr); ok {
				if x, ok := s.X.(*ast.Ident); ok && x.Name == "slog" {
					if k, ok := texto(a.Args[0]); ok {
						out = append(out, k)
					}
				}
			}
		}
	}
	return out
}

// TestArquiteturaChavesDoRegistro reprova chave fora da lista: em produção o valor dela sairia omitido.
func TestArquiteturaChavesDoRegistro(t *testing.T) {
	achadas := 0
	for _, raiz := range []string{filepath.Join("..", ".."), filepath.Join("..", "..", "..", "cmd")} {
		for _, f := range arqtest.Fontes(t, raiz, arqtest.Opcoes{}) {
			ast.Inspect(f.Arquivo, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					for _, k := range chavesDaChamada(c) {
						achadas++
						if slices.Contains(registro.Reservados, k) {
							t.Errorf("%s: %q é campo do registro, preenchido pelo contexto: use %s_detalhe (ou destinatario)", f.Fset.Position(c.Pos()), k, k)
						}
						if !registro.Prevista(k) {
							t.Errorf("%s: chave de registro fora da lista: %q (acrescente em platform/registro/chaves.go depois de conferir que não é dado pessoal)", f.Fset.Position(c.Pos()), k)
						}
					}
				}
				return true
			})
		}
	}
	if achadas < 300 {
		t.Fatalf("a guarda só achou %d chaves: ela deixou de enxergar as chamadas", achadas)
	}
}
