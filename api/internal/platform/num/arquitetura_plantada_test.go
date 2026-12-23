package num

import (
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// Casos plantados (QUAL-25): a guarda dos auxiliares repetidos vê a redefinição num fonte escrito aqui, deixa passar o arquivo
// que tem exceção justificada (o do Mercado Pago, com o `dec` de outra assinatura) e não acusa o que só se parece.
func TestGuardaAuxiliaresRepetidosPlantada(t *testing.T) {
	casos := []struct {
		nome, rel, src string
		acha           int
	}{
		{"itoa", "x.go", "func itoa(n int) string { return \"\" }", 1},
		{"firstNonEmpty", "x.go", "func firstNonEmpty(a, b string) string { return a }", 1},
		{"nilSeVazio de UUID", "x.go", "func nilSeVazio(id uuid.UUID) *uuid.UUID { return nil }", 1},
		{"dec(s string)", "x.go", "func dec(s string) decimal.Decimal { return decimal.Zero }", 1},
		{"corta(s string, n int)", "x.go", "func corta(s string, n int) string { return s }", 1},
		{"unicos", "x.go", "func unicos(v []string) []string { return v }", 1},
		{"primeiro variádico", "x.go", "func primeiro(vs ...string) string { return \"\" }", 1},
		{"deref de texto", "x.go", "func deref(s *string) string { return \"\" }", 1},
		{"derefUUID", "x.go", "func derefUUID(p *uuid.UUID) uuid.UUID { return uuid.Nil }", 1},
		{"strOuVazio e uuidOuNil", "x.go", "func strOuVazio(p *string) string { return \"\" }\nfunc uuidOuNil(p *uuid.UUID) uuid.UUID { return uuid.Nil }", 2},
		{"uuidOu com padrão", "x.go", "func uuidOu(p *uuid.UUID, ou uuid.UUID) uuid.UUID { return ou }", 1},
		{"sameUUID", "x.go", "func sameUUID(a, b *uuid.UUID) bool { return a == b }", 1},
		{"ptr genérico", "x.go", "func ptr[T any](v T) *T { return &v }", 1},
		{"boolPtr", "x.go", "func boolPtr(b bool) *bool { return &b }", 1},
		{"dois no arquivo", "x.go", "func itoa(n int) string { return \"\" }\nfunc dedup(v []string) []string { return v }", 2},
		{"exceção do Mercado Pago: dec(s string) fica", mercadoPago, "func dec(s string) decimal.Decimal { return decimal.Zero }", 0},
		{"Mercado Pago não libera os de DUP-24", mercadoPago, "func itoa(n int) string { return \"\" }", 1},
		{"método com o nome", "x.go", "func (t T) itoa(n int) string { return \"\" }\nfunc (t T) dec(s string) string { return s }", 0},
		{"variável local", "x.go", "func f() { itoa := func(n int) string { return \"\" }; _ = itoa }", 0},
		{"outra assinatura de dec", "x.go", "func dec(s string, casas int) decimal.Decimal { return decimal.Zero }", 0},
		{"nome que só começa igual", "x.go", "func itoaPonto(n int) string { return \"\" }\nfunc unicosPorID(v []string) []string { return v }", 0},
		{"ponteiro: nome que só começa igual", "x.go", "func ptrUUIDs(v []uuid.UUID) []*uuid.UUID { return nil }\nfunc derefTodos(v []*string) []string { return nil }", 0},
		{"ponteiro: método com o nome", "x.go", "func (t T) ptr(v int) *int { return &v }\nfunc (t T) deref(s *string) string { return \"\" }", 0},
		{"ponteiro: comentário", "x.go", "// func deref(s *string) string\nfunc f() {}", 0},
		{"texto em comentário", "x.go", "// func itoa(n int) string\n/* func dec(s string) */\nfunc f() {}", 0},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			f := arqtest.Plantada(t, c.rel, "package x\n\n"+c.src+"\n")
			if got := auxiliaresRepetidos(f); len(got) != c.acha {
				t.Errorf("achou %v, queria %d", got, c.acha)
			}
		})
	}
}
