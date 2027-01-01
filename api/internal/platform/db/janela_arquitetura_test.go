package db

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// paginacaoAMao pega a paginação escrita à mão: «OFFSET %d», «OFFSET $n», «OFFSET » + variável e a conta (page-1)*per
// (com page, pagina ou f.Page etc.). Lista de tela usa db.Janela (NovaJanela, (*DB).Janela, SQL, SQLParam).
var paginacaoAMao = regexp.MustCompile("(?i)OFFSET\\s*(%|\\$|[`\"]\\s*\\+)|\\(\\s*[A-Za-z.]*[Pp]ag(e|ina)\\s*-\\s*1\\s*\\)\\s*\\*")

// marcaJanelaOK isenta uma linha: «//janela:ok <motivo>» na mesma linha (ou «-- janela:ok <motivo>» dentro de SQL em
// texto cru) ou numa linha só de comentário logo acima. O motivo é obrigatório.
var marcaJanelaOK = regexp.MustCompile(`janela:ok\s+\S`)

// violacoesJanela devolve os números (a partir de 1) das linhas com paginação à mão e sem isenção.
func violacoesJanela(fonte string) []int {
	linhas := strings.Split(fonte, "\n")
	var achados []int
	for i, l := range linhas {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "//") || !paginacaoAMao.MatchString(l) {
			continue
		}
		if marcaJanelaOK.MatchString(l) {
			continue
		}
		isenta := false
		for j := i - 1; j >= 0 && strings.HasPrefix(strings.TrimSpace(linhas[j]), "//"); j-- {
			if marcaJanelaOK.MatchString(linhas[j]) {
				isenta = true
				break
			}
		}
		if !isenta {
			achados = append(achados, i+1)
		}
	}
	return achados
}

func TestViolacoesJanela(t *testing.T) {
	casos := []struct {
		nome, fonte string
		want        []int
	}{
		{"limit offset %d", "q := fmt.Sprintf(`x LIMIT %d OFFSET %d`, a, b)", []int{1}},
		{"offset parametro", "tx.Query(ctx, `x LIMIT $3 OFFSET $4`, a)", []int{1}},
		{"offset concatenado", "q := x + ` LIMIT ` + a + ` OFFSET ` + strconv.Itoa(b)", []int{1}},
		{"conta page-1", "args = append(args, per, (page-1)*per)", []int{1}},
		{"conta f.Page", "off := (f.Page-1)*f.PerPage", []int{1}},
		{"conta pagina", "off := (pagina - 1) * porPagina", []int{1}},
		{"comentario nao conta", "// usa OFFSET $2 e (page-1)*per", nil},
		{"janela nao conta", "rows, err := tx.Query(ctx, q+j.SQL())", nil},
		{"isenta na linha", "off := (page-1)*per //janela:ok fatia em memória", nil},
		{"isenta em sql cru", "x LIMIT %s OFFSET %d -- janela:ok motor de relatórios", nil},
		{"isenta acima", "// janela:ok lote de manutenção\n// segunda linha\nq := `x OFFSET $3`", nil},
		{"isenta sem motivo nao vale", "off := (page-1)*per //janela:ok", []int{1}},
		{"comentario longe nao isenta", "//janela:ok motivo\nx := 1\nq := `x OFFSET $3`", []int{3}},
	}
	for _, c := range casos {
		got := violacoesJanela(c.fonte)
		if len(got) != len(c.want) || (len(got) > 0 && got[0] != c.want[0]) {
			t.Errorf("%s: got %v, want %v", c.nome, got, c.want)
		}
	}
}

// janelaAchadosEm devolve «arquivo:linha» de cada paginação à mão sem isenção no arquivo.
func janelaAchadosEm(f arqtest.Fonte) []string {
	var out []string
	for _, n := range violacoesJanela(string(f.Texto)) {
		out = append(out, f.Caminho+":"+strconv.Itoa(n))
	}
	return out
}

// Guarda de arquitetura: nenhuma lista escreve LIMIT/OFFSET ou (page-1)*per à mão fora de platform/db. Use db.Janela.
// Fatia em memória, lote de fila e motor de relatórios ficam marcados com «janela:ok <motivo>».
func TestArquiteturaSemPaginacaoAMao(t *testing.T) {
	var achados []string
	for _, src := range arqtest.Fontes(t, filepath.Join("..", "..", ".."), arqtest.Opcoes{Pastas: []string{"internal", "cmd"}, PularPastas: []string{"internal/platform/db"}, SemParse: true}) {
		achados = append(achados, janelaAchadosEm(src)...)
	}
	if len(achados) > 0 {
		t.Errorf("use db.Janela em vez de LIMIT/OFFSET à mão (ou marque com //janela:ok <motivo>) em: %v", achados)
	}
}
