package db

import (
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// SEG-12 (auditoria L10): texto digitado entra no LIKE/ILIKE sempre por busca.Contem/db.Contem ou busca.EscaparLike/db.EscaparLike,
// senão `%`, `_` e `\` viram curinga. A guarda reprova a linha que monta um padrão com "%" (ou `'%' ||`) sem passar por eles.
var (
	reAntes    = regexp.MustCompile(`"%"\s*\+\s*`)                                                // "%" + texto
	reSQL      = regexp.MustCompile(`'%'\s*\|\|\s*((lower|upper)\()?[$?]|[$?]\d*\)?\s*\|\|\s*'%`) // '%' || $n  ou  $n || '%'
	reDepois   = regexp.MustCompile(`\s*\+\s*"\.?%`)                                              // texto + "%"  ou  texto + ".%"
	reLike     = regexp.MustCompile(`(?i)\bI?LIKE\b`)
	reEscapado = regexp.MustCompile(`(Contem|EscaparLike)\(`)
	reChamada  = regexp.MustCompile(`(^|[^\w])[\w.]*(Contem|EscaparLike)\($`)
)

// semEscape devolve quantas ocorrências da linha montam padrão de LIKE com texto que não passou por Contem/EscaparLike.
// Cada ocorrência é conferida: uma chamada escapada na linha não libera um "%"+x cru ao lado dela.
func semEscape(l string) int {
	n := 0
	for _, m := range reAntes.FindAllStringIndex(l, -1) { // o que vem depois do "%" + precisa ser a chamada
		resto := l[m[1]:]
		i := strings.Index(resto, "(")
		if i < 0 || !reChamada.MatchString(resto[:i+1]) {
			n++
		}
	}
	if reLike.MatchString(l) {
		for _, m := range reDepois.FindAllStringIndex(l, -1) { // o que vem antes do + precisa ser o fecha-parênteses da chamada
			if !fechaChamada(l[:m[0]]) {
				n++
			}
		}
	}
	if reSQL.MatchString(l) && !reEscapado.MatchString(l) { // SQL e argumento são separados: o argumento escapado fica na mesma linha
		n++
	}
	return n
}

// fechaChamada diz se antes termina com `...Contem(…)` ou `...EscaparLike(…)`.
func fechaChamada(antes string) bool {
	antes = strings.TrimRight(antes, " \t")
	if !strings.HasSuffix(antes, ")") {
		return false
	}
	nivel := 0
	for i := len(antes) - 1; i >= 0; i-- {
		switch antes[i] {
		case ')':
			nivel++
		case '(':
			if nivel--; nivel == 0 {
				return reChamada.MatchString(antes[:i+1][max(0, i+1-40):])
			}
		}
	}
	return false
}

// Linhas liberadas (arquivo → quantas), cada uma com o motivo. Só pode diminuir.
type likeLiberado struct {
	n      int
	motivo string
}

var likeLiberados = map[string]likeLiberado{
	"seguranca/service.go": {1, "prefixo de chave interna (chaveRede), não é texto digitado"},
}

// achadosLike confere as fontes com a regra do SEG-12: conta as linhas de código (os comentários não contam) que montam LIKE
// sem escapar e compara com as liberadas (contagem exata, motivo escrito). Devolve as reclamações e as linhas achadas.
func achadosLike(fontes []arqtest.Fonte, liberados map[string]likeLiberado) (erros, linhas []string) {
	achou := map[string]int{}
	for _, src := range fontes {
		for i, l := range strings.Split(string(arqtest.SemComentarios(src.Texto)), "\n") {
			k := semEscape(l)
			if k == 0 {
				continue
			}
			achou[src.Rel] += k
			linhas = append(linhas, src.Rel+":"+strconv.Itoa(i+1)+": "+strings.TrimSpace(l))
		}
	}
	for _, rel := range slices.Sorted(maps.Keys(achou)) {
		if n := achou[rel]; n != liberados[rel].n || strings.TrimSpace(liberados[rel].motivo) == "" {
			erros = append(erros, rel+": "+strconv.Itoa(n)+" linha(s) montam LIKE sem escapar o texto digitado (liberadas: "+strconv.Itoa(liberados[rel].n)+"). Use db.Contem(texto) ou db.EscaparLike(texto)")
		}
	}
	for _, rel := range slices.Sorted(maps.Keys(liberados)) {
		if achou[rel] == 0 {
			erros = append(erros, rel+": exceção sem uso ("+liberados[rel].motivo+"); remova da lista")
		}
	}
	return erros, linhas
}

func TestGuardaLikeSemEscape(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	fontes := arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/db/", "platform/busca/"}, SemParse: true})
	erros, linhas := achadosLike(fontes, likeLiberados)
	for _, e := range erros {
		t.Error(e)
	}
	if t.Failed() {
		t.Log(strings.Join(linhas, "\n"))
	}
}

func TestSemEscapeConfereCadaOcorrencia(t *testing.T) {
	casos := map[string]int{
		`add("x ILIKE ?", "%"+db.EscaparLike(a)+"%")`:                         0,
		`add("x ILIKE ?", busca.Contem(a))`:                                   0,
		`add("x ILIKE ? OR y ILIKE ?", "%"+db.EscaparLike(a)+"%", "%"+b+"%")`: 2, // o cru conta nas duas pontas
		`add("x LIKE ?", db.EscaparLike(a)+".%")`:                             0,
		`add("x LIKE ?", a+".%")`:                                             1,
		`add("x LIKE ?", db.EscaparLike(a)+".%", b+"%")`:                      1,
		`x := qtd + "%"`: 0,
	}
	for l, quer := range casos {
		if got := semEscape(l); got != quer {
			t.Errorf("semEscape(%s) = %d, quer %d", l, got, quer)
		}
	}
}
