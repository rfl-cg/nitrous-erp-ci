package app_test

import (
	"slices"
	"strconv"
	"testing"
)

// PERM-22b: a lista de pessoas pagina, busca e ordena; sem per_page continua inteira (os seletores precisam de todos).
func TestAcessoPessoasPaginada(t *testing.T) {
	x := novoP22(t, "Empresa PERM22b")
	for _, nome := range []string{"Bia Paginada", "Ana Paginada", "Caio Paginado"} {
		x.pessoa(t, nome, []string{"config.chaves_api"})
	}
	listar := func(consulta string) ([]string, int) {
		t.Helper()
		r := x.admin.do("GET", "/v1/acesso/pessoas"+consulta, nil)
		expect(t, r, 200)
		var l []struct {
			Nome string `json:"nome"`
		}
		r.JSON(&l)
		nomes := []string{}
		for _, p := range l {
			nomes = append(nomes, p.Nome)
		}
		total, err := strconv.Atoi(r.Header.Get("X-Total-Count"))
		if err != nil {
			t.Fatalf("X-Total-Count: %v", err)
		}
		return nomes, total
	}
	todas, total := listar("")
	if total != len(todas) || total < 4 {
		t.Fatalf("lista inteira: %v (total %d)", todas, total)
	}
	var juntas []string
	for pagina := 1; pagina <= total; pagina++ {
		n, tot := listar("?per_page=1&page=" + strconv.Itoa(pagina))
		if len(n) != 1 || tot != total {
			t.Fatalf("página %d: %v (total %d)", pagina, n, tot)
		}
		juntas = append(juntas, n...)
	}
	if !slices.Equal(juntas, todas) {
		t.Fatalf("as páginas não batem com a lista inteira: %v x %v", juntas, todas)
	}
	if n, tot := listar("?per_page=2&page=99"); len(n) != 0 || tot != total {
		t.Fatalf("além do fim: %v (total %d)", n, tot)
	}
	// busca por nome (sem ligar para maiúsculas) e ordenação
	n, tot := listar("?q=PAGINAD&sort=nome&order=desc")
	if tot != 3 || !slices.Equal(n, []string{"Usuário Caio Paginado", "Usuário Bia Paginada", "Usuário Ana Paginada"}) {
		t.Fatalf("busca ordenada: %v (total %d)", n, tot)
	}
	if n, tot := listar("?q=%25"); len(n) != 0 || tot != 0 {
		t.Fatalf("«%%» é texto, não curinga: %v (total %d)", n, tot)
	}
	// sem config.grupos continua recusado, com ou sem paginação
	sem, _ := x.pessoa(t, "Sem Permissao22b", []string{"config.chaves_api"})
	expect(t, sem.do("GET", "/v1/acesso/pessoas?per_page=1&q=a", nil), 403)
}
