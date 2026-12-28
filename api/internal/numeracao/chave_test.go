package numeracao

import (
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
)

// ROB-136: a chave do contador de um CNPJ numérico tem de ser byte a byte a de antes (só os dígitos, br.Digits). Uma diferença
// recomeçaria a numeração em produção. O teste aplica em Go a expressão que db.DocumentoSQL manda ao banco (o padrão tirado do
// próprio texto dela e as maiúsculas) e compara com br.Doc, que normaliza o CNPJ digitado.
func TestChaveDoCNPJNumericoNaoMuda(t *testing.T) {
	const antes, depois = "upper(regexp_replace(coalesce(cnpj, ''), '", "', '', 'g'))"
	sql := db.DocumentoSQL("cnpj")
	padrao, temAntes := strings.CutPrefix(sql, antes)
	padrao, temDepois := strings.CutSuffix(padrao, depois)
	if !temAntes || !temDepois {
		t.Fatalf("a expressão mudou de forma, revise este teste: %s", sql)
	}
	fora := regexp.MustCompile(padrao)
	doBanco := func(s string) string { return strings.ToUpper(fora.ReplaceAllString(s, "")) }

	loja := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	for _, cnpj := range []string{
		"12.345.678/0001-90", "12345678000190", " 12.345.678/0001-90 ", "12 345 678 0001 90", "12.345.678\t0001-90\n", "00.000.000/0001-91",
	} {
		quer := "venda:cnpj:" + br.Digits(cnpj)
		if got := chaveCNPJ(Venda, doBanco(cnpj), loja); got != quer {
			t.Errorf("guardado %q: chave %q, antes %q", cnpj, got, quer)
		}
		// o digitado passa por br.DocCNPJ e pela validação antes de chegar aqui: só dígitos, pontos, barra, hífen e espaço
		if !strings.ContainsAny(cnpj, "\t\n") && br.Doc(cnpj) != br.Digits(cnpj) {
			t.Errorf("digitado %q: %q, antes %q", cnpj, br.Doc(cnpj), br.Digits(cnpj))
		}
	}
	for cnpj, quer := range map[string]string{"12.abc.345/01de-35": "12ABC34501DE35", "12ABC34501DE35": "12ABC34501DE35", "": ""} {
		if got, digitado := doBanco(cnpj), br.Doc(cnpj); got != quer || digitado != quer {
			t.Errorf("%q: banco %q e br.Doc %q, esperado %q", cnpj, got, digitado, quer)
		}
	}
}
