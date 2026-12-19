// Package ibge traz a tabela oficial de municípios do IBGE embutida no binário (código de 7 dígitos, UF e nome)
// e a busca por nome sem acento nem caixa. Serve ao preenchimento do código do município (cMun) nos endereços
// e nas notas fiscais. A origem dos dados está em ORIGEM.md.
package ibge

import (
	_ "embed"
	"sort"
	"strings"
	"sync"
	"unicode"
)

//go:embed municipios.tsv
var bruto string

// Municipio é uma linha da tabela do IBGE.
type Municipio struct {
	Codigo string `json:"codigo" doc:"Código IBGE do município (7 dígitos)"`
	UF     string `json:"uf" doc:"Sigla do estado"`
	Nome   string `json:"nome" doc:"Nome oficial do município"`
}

type indice struct {
	todos    []Municipio
	norm     []string // nome normalizado, na mesma ordem de todos
	porCod   map[string]int
	porUFNom map[string][]int // "UF|nome normalizado"
	porNome  map[string][]int // nome normalizado
}

var (
	uma sync.Once
	idx indice
)

func carregar() *indice {
	uma.Do(func() {
		idx.porCod = map[string]int{}
		idx.porUFNom = map[string][]int{}
		idx.porNome = map[string][]int{}
		for _, l := range strings.Split(bruto, "\n") {
			p := strings.Split(strings.TrimRight(l, "\r"), "\t")
			if len(p) != 3 {
				continue
			}
			m := Municipio{Codigo: p[0], UF: p[1], Nome: p[2]}
			n := Normalizar(m.Nome)
			i := len(idx.todos)
			idx.todos = append(idx.todos, m)
			idx.norm = append(idx.norm, n)
			idx.porCod[m.Codigo] = i
			idx.porUFNom[m.UF+"|"+n] = append(idx.porUFNom[m.UF+"|"+n], i)
			idx.porNome[n] = append(idx.porNome[n], i)
		}
	})
	return &idx
}

var semAcento = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c", "ñ", "n",
)

// Normalizar põe o texto em minúsculas, tira os acentos e troca tudo que não é letra ou número por um espaço
// (apóstrofo e hífen viram espaço), com espaços únicos: «Santa Bárbara d'Oeste» e «santa barbara d oeste» são iguais.
// A migration 0245 tem a função SQL equivalente (app_norm_texto); mantenha as duas iguais.
func Normalizar(s string) string {
	s = semAcento.Replace(strings.ToLower(s))
	var b strings.Builder
	espaco := true
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			espaco = false
			continue
		}
		if unicode.IsSpace(r) || r < 128 || unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsLetter(r) {
			if !espaco {
				b.WriteByte(' ')
				espaco = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}

// Todos devolve a tabela inteira, ordenada pelo código.
func Todos() []Municipio { return carregar().todos }

// PorCodigo acha o município pelo código IBGE de 7 dígitos.
func PorCodigo(codigo string) (Municipio, bool) {
	x := carregar()
	i, ok := x.porCod[codigo]
	if !ok {
		return Municipio{}, false
	}
	return x.todos[i], true
}

// Resultado diz como terminou a busca por nome.
type Resultado int

const (
	Achou Resultado = iota
	NaoAchou
	Ambiguo // o nome existe em mais de um estado (sem UF informada) ou mais de uma vez no estado
)

// Buscar procura o município pelo nome exato (sem acento nem caixa). Com a UF, ela filtra; sem a UF, só acha se
// o nome existir uma única vez no país.
func Buscar(uf, nome string) (Municipio, Resultado) {
	x := carregar()
	n := Normalizar(nome)
	if n == "" {
		return Municipio{}, NaoAchou
	}
	uf = strings.ToUpper(strings.TrimSpace(uf))
	var c []int
	if uf != "" {
		c = x.porUFNom[uf+"|"+n]
	} else {
		c = x.porNome[n]
	}
	switch len(c) {
	case 0:
		return Municipio{}, NaoAchou
	case 1:
		return x.todos[c[0]], Achou
	}
	return Municipio{}, Ambiguo
}

// Pesquisar devolve até limite municípios para o autocompletar: primeiro os que começam com o termo, depois os
// que o contêm, cada grupo em ordem alfabética. A UF, quando informada, restringe o estado. Termo vazio com UF
// lista os primeiros do estado.
func Pesquisar(uf, termo string, limite int) []Municipio {
	x := carregar()
	if limite <= 0 || limite > 200 {
		limite = 20
	}
	uf = strings.ToUpper(strings.TrimSpace(uf))
	t := Normalizar(termo)
	var inicio, meio []int
	for i, m := range x.todos {
		if uf != "" && m.UF != uf {
			continue
		}
		switch {
		case t == "" || strings.HasPrefix(x.norm[i], t):
			inicio = append(inicio, i)
		case strings.Contains(x.norm[i], t):
			meio = append(meio, i)
		}
	}
	ord := func(v []int) {
		sort.Slice(v, func(a, b int) bool {
			if x.norm[v[a]] != x.norm[v[b]] {
				return x.norm[v[a]] < x.norm[v[b]]
			}
			return x.todos[v[a]].UF < x.todos[v[b]].UF
		})
	}
	ord(inicio)
	ord(meio)
	out := make([]Municipio, 0, limite)
	for _, i := range append(inicio, meio...) {
		if len(out) == limite {
			break
		}
		out = append(out, x.todos[i])
	}
	return out
}

// UFDoCodigo devolve a sigla do estado dono do código (pelos 2 primeiros dígitos), ou vazio.
func UFDoCodigo(codigo string) string {
	if m, ok := PorCodigo(codigo); ok {
		return m.UF
	}
	return ""
}

// Preencher resolve o código para uma cidade e UF: devolve o código quando o nome casa exatamente com um único
// município, e vazio caso contrário (sem casar ou ambíguo).
func Preencher(uf, cidade string) string {
	if m, r := Buscar(uf, cidade); r == Achou {
		return m.Codigo
	}
	return ""
}
