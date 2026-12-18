package apperr

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestEhInfra(t *testing.T) {
	casos := []struct {
		nome string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"erro qualquer", errors.New("conexão cortada"), true},
		{"invalido", InvalidMsg("x"), false},
		{"nao achou", NotFound("Item"), false},
		{"nao autorizado", Unauthorized("x"), false},
		{"indisponivel", Indisponivel("banco fora", time.Second), true},
		{"indisponivel embrulhado", fmt.Errorf("auth: %w", Indisponivel("banco fora", 0)), true},
		{"dominio embrulhado", fmt.Errorf("auth: %w", Forbidden("x")), false},
		{"muitas tentativas", TooManyRequests("x", time.Second), false},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := EhInfra(c.err); got != c.want {
				t.Fatalf("EhInfra = %v, esperava %v", got, c.want)
			}
		})
	}
}

func TestAs(t *testing.T) {
	if e, ok := As(nil); ok || e != nil {
		t.Fatal("nil não é erro de domínio")
	}
	if _, ok := As(errors.New("x")); ok {
		t.Fatal("erro comum não é de domínio")
	}
	e, ok := As(fmt.Errorf("a: %w", fmt.Errorf("b: %w", Conflict("duplicado"))))
	if !ok || e.Kind != KindConflict || e.Msg != "duplicado" {
		t.Fatalf("As não achou o erro embrulhado: %+v ok=%v", e, ok)
	}
}

func TestConstrutores(t *testing.T) {
	casos := []struct {
		nome  string
		err   error
		kind  Kind
		msg   string
		retry time.Duration
	}{
		{"InvalidMsg", InvalidMsg("ruim"), KindInvalid, "ruim", 0},
		{"NotFound", NotFound("Cliente"), KindNotFound, "Cliente não encontrado.", 0},
		{"Conflict", Conflict("c"), KindConflict, "c", 0},
		{"Forbidden", Forbidden("f"), KindForbidden, "f", 0},
		{"Unauthorized", Unauthorized("u"), KindUnauthorized, "u", 0},
		{"TooManyRequests", TooManyRequests("calma", 30*time.Second), KindTooManyRequests, "calma", 30 * time.Second},
		{"Indisponivel", Indisponivel("fora", 5*time.Second), KindUnavailable, "fora", 5 * time.Second},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			e, ok := As(c.err)
			if !ok {
				t.Fatal("não é *Error")
			}
			if e.Kind != c.kind || e.Msg != c.msg || e.Retry != c.retry {
				t.Fatalf("veio %+v", e)
			}
			if c.err.Error() != c.msg {
				t.Fatalf("Error() = %q", c.err.Error())
			}
		})
	}
	if e, _ := As(EmailNaoConfirmado()); e.Kind != KindForbidden || e.Code != "email-nao-confirmado" {
		t.Fatalf("EmailNaoConfirmado: %+v", e)
	}
}

func TestInvalidComCampos(t *testing.T) {
	err := Invalid(map[string]string{"nome": "obrigatório"})
	e, _ := As(err)
	if e.Kind != KindInvalid || e.Fields["nome"] != "obrigatório" {
		t.Fatalf("veio %+v", e)
	}
	want := "Alguns campos precisam de correção.: map[nome:obrigatório]"
	if err.Error() != want {
		t.Fatalf("Error() = %q", err.Error())
	}
}

func TestFields(t *testing.T) {
	f := Fields{}
	if f.Err() != nil {
		t.Fatal("vazio deve dar nil")
	}
	f.Add("nome", "primeira")
	f.Add("nome", "segunda")
	f.Add("email", "inválido")
	if f["nome"] != "primeira" {
		t.Fatalf("a primeira mensagem deve vencer: %q", f["nome"])
	}
	e, ok := As(f.Err())
	if !ok || e.Kind != KindInvalid || len(e.Fields) != 2 {
		t.Fatalf("veio %+v", e)
	}
	var nulo Fields
	if nulo.Err() != nil {
		t.Fatal("map nil deve dar nil")
	}
}

// TemQuebra pega só C0, DEL e C1; a formatação invisível (que TemControle recusa) passa.
func TestTemQuebra(t *testing.T) {
	for _, s := range []string{"a\nb", "a\rb", "a\tb", "a\x00", "a\x7f", "a\u0085"} {
		if !TemQuebra(s) {
			t.Errorf("TemQuebra(%q)=false", s)
		}
	}
	for _, s := range []string{"senha", "sen\u00adha", "\ufeffsenha", "se\u200bnha", "a\u202eb", "ação"} {
		if TemQuebra(s) {
			t.Errorf("TemQuebra(%q)=true", s)
		}
		if s != "senha" && s != "ação" && !TemControle(s) {
			t.Errorf("TemControle(%q)=false: o conjunto largo deveria recusar", s)
		}
	}
}

// ROB-40: InvalidCausa guarda a causa para errors.Is/As, sem mudar o texto que o usuário vê.
func TestInvalidCausa(t *testing.T) {
	causa := errors.New("disco cheio")
	err := InvalidCausa("Não foi possível ler o arquivo.", fmt.Errorf("multipart: %w", causa))
	e, ok := As(err)
	if !ok || e.Kind != KindInvalid || e.Msg != "Não foi possível ler o arquivo." || e.Causa == nil {
		t.Fatalf("InvalidCausa: %#v", err)
	}
	if err.Error() != "Não foi possível ler o arquivo." {
		t.Fatalf("Error() mostrou a causa: %q", err.Error())
	}
	if !errors.Is(err, causa) {
		t.Fatal("errors.Is não achou a causa")
	}
	if errors.Unwrap(InvalidMsg("x")) != nil {
		t.Fatal("erro sem causa devolveu causa no Unwrap")
	}
	// o erro de domínio embrulhado continua achado por As, e a causa dele também
	if e2, ok := As(fmt.Errorf("camada: %w", err)); !ok || e2 != e || !errors.Is(fmt.Errorf("camada: %w", err), causa) {
		t.Fatal("embrulho perdeu o erro de domínio ou a causa")
	}
}

// ROB-54: InvalidCode é o Invalid com código; a mensagem, o tipo e os campos não mudam.
func TestInvalidCode(t *testing.T) {
	campos := map[string]string{"cupom_codigo": "O cupom X atingiu o limite de usos."}
	antes, depois := Invalid(campos), InvalidCode(CodigoCupomEsgotado, campos)
	if antes.Error() != depois.Error() {
		t.Fatalf("a mensagem mudou: %q != %q", antes.Error(), depois.Error())
	}
	e, ok := As(depois)
	if !ok || e.Code != CodigoCupomEsgotado || e.Kind != KindInvalid || e.Fields["cupom_codigo"] != campos["cupom_codigo"] {
		t.Fatalf("erro = %+v", e)
	}
}

// DUP-160: cada construtor com código devolve exatamente o erro que o literal `&Error{Kind, Code, Msg, Retry}` devolvia, então o
// Error(), o problema RFC 9457 e o status HTTP (que saem desses campos) não mudam.
func TestConstrutoresComCodigo(t *testing.T) {
	casos := []struct {
		nome string
		err  error
		quer *Error
	}{
		{"ConflictCode", ConflictCode("c1", "msg c"), &Error{Kind: KindConflict, Code: "c1", Msg: "msg c"}},
		{"ForbiddenCode", ForbiddenCode("f1", "msg f"), &Error{Kind: KindForbidden, Code: "f1", Msg: "msg f"}},
		{"UnauthorizedCode", UnauthorizedCode(CodigoSessaoLegitima, "msg u"), &Error{Kind: KindUnauthorized, Code: CodigoSessaoLegitima, Msg: "msg u"}},
		{"TooManyRequestsCode", TooManyRequestsCode(CodigoGerenteExigido, "msg t", 90*time.Second), &Error{Kind: KindTooManyRequests, Code: CodigoGerenteExigido, Msg: "msg t", Retry: 90 * time.Second}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			e, ok := As(c.err)
			if !ok || !reflect.DeepEqual(e, c.quer) {
				t.Fatalf("veio %+v, esperava %+v", e, c.quer)
			}
			if c.err.Error() != c.quer.Msg {
				t.Fatalf("Error() = %q", c.err.Error())
			}
		})
	}
}

// DUP-160: IndisponivelCausa é o Indisponivel com a causa guardada; a mensagem e o Retry são os mesmos e a causa não entra no texto.
func TestIndisponivelCausa(t *testing.T) {
	causa := errors.New("conexão recusada")
	err := IndisponivelCausa("Tente de novo.", 5*time.Second, causa)
	quer := Indisponivel("Tente de novo.", 5*time.Second)
	e, _ := As(err)
	q, _ := As(quer)
	if e.Kind != q.Kind || e.Msg != q.Msg || e.Retry != q.Retry || e.Code != q.Code || err.Error() != quer.Error() {
		t.Fatalf("veio %+v, esperava o de Indisponivel %+v", e, q)
	}
	if !errors.Is(err, causa) || e.Causa != causa || !EhInfra(err) {
		t.Fatalf("a causa se perdeu: %+v", e)
	}
}

// ROB-69: ConflictCausa é o Conflict com a causa guardada; a mensagem, o Kind e o texto do erro são os mesmos e a causa não entra no texto.
func TestConflictCausa(t *testing.T) {
	causa := errors.New("senha SMTP não abre")
	err := ConflictCausa("Conflito.", fmt.Errorf("config: %w", causa))
	quer := Conflict("Conflito.")
	e, _ := As(err)
	q, _ := As(quer)
	if e.Kind != q.Kind || e.Msg != q.Msg || e.Code != q.Code || e.Retry != q.Retry || err.Error() != quer.Error() {
		t.Fatalf("veio %+v, esperava o de Conflict %+v", e, q)
	}
	if !errors.Is(err, causa) || e.Causa == nil || EhInfra(err) {
		t.Fatalf("a causa se perdeu: %+v", e)
	}
}
