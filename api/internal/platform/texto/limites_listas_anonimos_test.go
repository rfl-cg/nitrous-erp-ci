package texto_test

import (
	"go/ast"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
	"nitrous/api/internal/platform/texto"
)

// listaAnonima é um campo com tag maxItems dentro de uma `struct` sem nome (o corpo declarado dentro do tipo de entrada do Huma).
type listaAnonima struct {
	arquivo string // relativo a api/internal, com «/»
	campo   string
	quer    int // o maxItems esperado
	achou   string
	linha   string // «arquivo:linha», só para a mensagem
}

// listasAnonimas devolve, em ordem de leitura, todo campo com maxItems dentro de struct sem nome (o que não é o tipo de um
// `type X struct{…}`), nos fontes que não são de teste. O mesmo arquivo pode ter dois campos com o mesmo nome (`IDs` em
// vendas/http.go), por isso a ordem conta.
func listasAnonimas(f arqtest.Fonte) []listaAnonima {
	nomeadas := map[*ast.StructType]bool{}
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		if ts, ok := n.(*ast.TypeSpec); ok {
			if st, ok := ts.Type.(*ast.StructType); ok {
				nomeadas[st] = true
			}
		}
		return true
	})
	var out []listaAnonima
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		st, ok := n.(*ast.StructType)
		if !ok || nomeadas[st] {
			return true
		}
		for _, fld := range st.Fields.List {
			if fld.Tag == nil {
				continue
			}
			tag, err := strconv.Unquote(fld.Tag.Value)
			if err != nil {
				continue
			}
			v, ok := reflect.StructTag(tag).Lookup("maxItems")
			if !ok {
				continue
			}
			for _, nome := range fld.Names {
				out = append(out, listaAnonima{arquivo: f.Rel, campo: nome.Name, achou: v, linha: strings.TrimSuffix(arqtest.Achado(f, fld.Pos(), ""), " ")})
			}
		}
		return true
	})
	return out
}

// conferirListasAnonimas compara o que há nos fontes com a tabela (arquivo + campo → maxItems esperado, na ordem de leitura) e
// devolve as mensagens de reprovação.
func conferirListasAnonimas(achadas []listaAnonima, tabela []listaAnonima) []string {
	chave := func(l listaAnonima) string { return l.arquivo + " " + l.campo }
	porChave := map[string][]listaAnonima{}
	for _, l := range tabela {
		porChave[chave(l)] = append(porChave[chave(l)], l)
	}
	vistas := map[string]int{}
	var erros []string
	for _, a := range achadas {
		k := chave(a)
		i := vistas[k]
		vistas[k]++
		if i >= len(porChave[k]) {
			erros = append(erros, a.linha+" "+a.campo+" (maxItems:"+a.achou+"): lista inline nova: dê um tipo com nome e inclua no TestLimitesDasListasIguaisAsConstantes, ou acrescente aqui com a constante")
			continue
		}
		if quer := strconv.Itoa(porChave[k][i].quer); a.achou != quer {
			erros = append(erros, a.linha+" "+a.campo+": maxItems="+a.achou+", a tabela (a constante) vale "+quer)
		}
	}
	for k, ls := range porChave {
		if vistas[k] < len(ls) {
			erros = append(erros, "linha da tabela sem tag: "+k+" tem "+strconv.Itoa(len(ls))+" na tabela e "+strconv.Itoa(vistas[k])+" com maxItems no código")
		}
	}
	sort.Strings(erros)
	return erros
}

// Listas de corpo anônimo (SEG-39). O TestLimitesDasListasIguaisAsConstantes só alcança tipos exportados, por reflexão; os corpos
// `struct{ IDs []uuid.UUID … }` declarados dentro do tipo de entrada do Huma ficam de fora. Este teste os confere por go/parser
// (arqtest.Fontes): a tabela diz, por arquivo e campo, o maxItems esperado. Os 4 do SEG-37 apontam para a constante do service
// (texto.MaxIDsLote); se alguém subir a constante, a tag (a API) e o service (o MCP e a importação) não podem divergir calados.
var listasAnonimasEsperadas = []listaAnonima{
	{arquivo: "estoque/http.go", campo: "IDs", quer: texto.MaxIDsLote},
	{arquivo: "estoque/http.go", campo: "Fornecedores", quer: texto.MaxIDsLote},       // enviar-cotacao
	{arquivo: "iam/modelos_http.go", campo: "GrupoID", quer: texto.MaxGruposPolitica}, // exportar-politica
	{arquivo: "itens/http.go", campo: "IDs", quer: texto.MaxIDsLote},                  // excluir-grades
	{arquivo: "itens/http.go", campo: "IDs", quer: texto.MaxIDsLote},                  // ordenar-fotos
	{arquivo: "migracao/api_http.go", campo: "Recursos", quer: texto.MaxOpcoes},       // contagens-migracao-gestaoclick-api
	{arquivo: "mcpserver/funcionario_ip.go", campo: "Formas", quer: texto.MaxOpcoes},  // definir_regras_venda_funcionario (SEG-40)
	{arquivo: "mcpserver/funcionario_ip.go", campo: "Tabelas", quer: texto.MaxOpcoes}, // idem
	// ação em massa, teto próprio (não é MaxIDsLote)
	{arquivo: "financeiro/http.go", campo: "IDs", quer: 500},
	{arquivo: "fiscal/notas/emissao_http.go", campo: "IDs", quer: 50},
	{arquivo: "fiscal/notas/http.go", campo: "IDs", quer: 500},
	{arquivo: "fiscal/notasservico/http.go", campo: "IDs", quer: 500},
	{arquivo: "fiscal/notasservico/http.go", campo: "IDs", quer: 50},      // imprimir-nfse-em-lote (maxDANFSeLote)
	{arquivo: "fiscal/notasservico/http.go", campo: "IDs", quer: 500},     // exportar-xmls-nfse (maxXMLsNFSe)
	{arquivo: "fiscal/notasservico/http.go", campo: "IDs", quer: 500},     // pedir-exportacao-xmls-nfse
	{arquivo: "vendas/assinatura_envio_http.go", campo: "IDs", quer: 200}, // enviar-assinaturas (lote)
	{arquivo: "vendas/http.go", campo: "IDs", quer: 500},
	{arquivo: "vendas/http.go", campo: "IDs", quer: 200},
}

func TestLimitesDasListasAnonimasIguaisAsConstantes(t *testing.T) {
	var achadas []listaAnonima
	for _, f := range arqtest.Fontes(t, "../..", arqtest.Opcoes{}) { // api/internal
		achadas = append(achadas, listasAnonimas(f)...)
	}
	if len(achadas) == 0 {
		t.Fatal("nenhuma lista anônima achada: o percurso quebrou")
	}
	for _, e := range conferirListasAnonimas(achadas, listasAnonimasEsperadas) {
		t.Error(e)
	}
}

func TestGuardaDasListasAnonimasPegaDesvios(t *testing.T) {
	const src = `package x

type Nomeado struct {
	Lista []int ` + "`maxItems:\"10\"`" + `
}

type In struct {
	Body struct {
		IDs []int ` + "`maxItems:\"500\"`" + `
		Sem []int
	}
}
`
	achadas := listasAnonimas(arqtest.Plantada(t, "x/http.go", src))
	if len(achadas) != 1 || achadas[0].campo != "IDs" || achadas[0].achou != "500" {
		t.Fatalf("achou %+v; quer só o IDs anônimo (o campo do tipo com nome fica para o teste por reflexão)", achadas)
	}
	casos := []struct {
		nome    string
		tabela  []listaAnonima
		contem  string
		semErro bool
	}{
		{"bate", []listaAnonima{{arquivo: "x/http.go", campo: "IDs", quer: 500}}, "", true},
		{"lista nova fora da tabela", nil, "lista inline nova: dê um tipo com nome", false},
		{"valor diferente", []listaAnonima{{arquivo: "x/http.go", campo: "IDs", quer: 1000}}, "maxItems=500, a tabela (a constante) vale 1000", false},
		{"linha da tabela sem tag", []listaAnonima{{arquivo: "x/http.go", campo: "IDs", quer: 500}, {arquivo: "x/http.go", campo: "Outro", quer: 5}}, "linha da tabela sem tag", false},
	}
	for _, c := range casos {
		erros := conferirListasAnonimas(achadas, c.tabela)
		if c.semErro {
			if len(erros) != 0 {
				t.Errorf("%s: erros inesperados %v", c.nome, erros)
			}
			continue
		}
		if !strings.Contains(strings.Join(erros, "\n"), c.contem) {
			t.Errorf("%s: erros %v não trazem %q", c.nome, erros, c.contem)
		}
	}
}
