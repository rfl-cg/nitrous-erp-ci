package httpapi

import (
	"go/ast"
	"path/filepath"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// DUP-94: o arquivo enviado por multipart (huma.FormFile) é lido só por LerUpload. A guarda reprova `io.LimitReader(x, …)`
// e, desde o ROB-40, `io.ReadAll(x)`, `io.Copy(_, x)` e `x.Read(…)` fora de platform/httpapi quando x é o arquivo do upload: o campo Arquivo/Arquivos do RawBody, uma variável que veio do
// RawBody.Data() (atribuição ou range) ou um parâmetro do tipo huma.FormFile. A análise é por nome, sem tipos: um leitor
// que chega à leitura por outro caminho (outra função, outro nome de campo) escapa, e o revisor confere.
func TestGuardaLeituraDeUploadSoPorLerUpload(t *testing.T) {
	raiz := filepath.Join("..", "..") // api/internal
	var achados []string
	for _, src := range arqtest.Fontes(t, raiz, arqtest.Opcoes{PularPrefixos: []string{"platform/httpapi/"}}) {
		achados = append(achados, leiturasDeUpload(src)...)
	}
	for _, a := range achados {
		t.Errorf("%s: leia o upload com httpapi.LerUpload (DUP-94)", a)
	}
}

// A guarda reconhece os moldes que existiam antes do DUP-94 e não reprova a leitura de resposta HTTP.
func TestGuardaLeituraDeUploadPlantada(t *testing.T) {
	ruim := arqtest.Plantada(t, "ruim.go", `package x
func ler(f huma.FormFile) ([]byte, error) { return io.ReadAll(io.LimitReader(f, 11<<20)) }
func h(in *X) {
	f := in.RawBody.Data().Arquivo
	io.ReadAll(io.LimitReader(f, 5<<20))
	d := in.RawBody.Data()
	io.ReadAll(io.LimitReader(d.Arquivo, 1))
	for _, g := range in.RawBody.Data().Arquivos {
		io.ReadAll(io.LimitReader(g, 1))
	}
}`)
	if n := len(leiturasDeUpload(ruim)); n != 4 {
		t.Fatalf("a guarda achou %d leituras de upload, queria 4", n)
	}
	// ROB-40: io.ReadAll, io.Copy e .Read direto sobre o upload também escapavam do LerUpload.
	diretas := arqtest.Plantada(t, "diretas.go", `package x
func ler(f huma.FormFile) ([]byte, error) { return io.ReadAll(f) }
func h(in *X, w io.Writer) {
	io.Copy(w, in.RawBody.Data().Arquivo)
	f := in.RawBody.Data().Arquivo
	f.Read(make([]byte, 10))
}`)
	if a := leiturasDeUpload(diretas); len(a) != 3 {
		t.Fatalf("a guarda achou %d leituras diretas de upload, queria 3: %v", len(a), a)
	}
	boa := arqtest.Plantada(t, "boa.go", `package x
func h(in *X, res *http.Response) {
	b, _ := httpapi.LerUpload(in.RawBody.Data().Arquivo, 1)
	io.ReadAll(io.LimitReader(res.Body, 1))
	f := abrir()
	io.ReadAll(io.LimitReader(f, 1))
	io.ReadAll(res.Body)
	io.Copy(os.Stdout, f)
	f.Read(b)
}`)
	if a := leiturasDeUpload(boa); len(a) != 0 {
		t.Fatalf("a guarda reprovou leitura que não é de upload: %v", a)
	}
}

func leiturasDeUpload(src arqtest.Fonte) []string {
	var out []string
	for _, d := range src.Arquivo.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		vindos := map[string]bool{} // nomes ligados ao arquivo do upload nesta função (inclui as funções literais dentro dela)
		marcar := func(params *ast.FieldList) {
			if params == nil {
				return
			}
			for _, p := range params.List {
				if sel, ok := p.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "FormFile" {
					for _, n := range p.Names {
						vindos[n.Name] = true
					}
				}
			}
		}
		marcar(fn.Type.Params)
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.FuncLit:
				marcar(v.Type.Params)
			case *ast.AssignStmt:
				for i, l := range v.Lhs {
					if id, ok := l.(*ast.Ident); ok && i < len(v.Rhs) && doUpload(v.Rhs[i], nil) {
						vindos[id.Name] = true
					}
				}
			case *ast.RangeStmt:
				if id, ok := v.Value.(*ast.Ident); ok && doUpload(v.X, nil) {
					vindos[id.Name] = true
				}
			}
			return true
		})
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if o := leituraDireta(c); o != "" && doUpload(leitor(c), vindos) {
				out = append(out, arqtest.Achado(src, c.Pos(), o+" sobre o arquivo do upload"))
			}
			return true
		})
	}
	return out
}

// leituraDireta nomeia a leitura que a guarda reprova sobre o upload: io.LimitReader(x, …) e, desde o ROB-40, io.ReadAll(x),
// io.Copy(_, x) e x.Read(…). Devolve "" se a chamada não é nenhuma delas.
func leituraDireta(c *ast.CallExpr) string {
	switch {
	case chamada(c, "io", "LimitReader") && len(c.Args) > 0:
		return "io.LimitReader"
	case chamada(c, "io", "ReadAll") && len(c.Args) == 1:
		return "io.ReadAll"
	case chamada(c, "io", "Copy") && len(c.Args) == 2:
		return "io.Copy"
	}
	if sel, ok := c.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Read" {
		return "Read"
	}
	return ""
}

// leitor é a expressão lida pela chamada que leituraDireta reconheceu.
func leitor(c *ast.CallExpr) ast.Expr {
	switch {
	case chamada(c, "io", "Copy"):
		return c.Args[1]
	case chamada(c, "io", "LimitReader"), chamada(c, "io", "ReadAll"):
		return c.Args[0]
	}
	return c.Fun.(*ast.SelectorExpr).X
}

// doUpload diz se a expressão é o arquivo do upload (ou o RawBody de onde ele sai).
func doUpload(e ast.Expr, vindos map[string]bool) bool {
	switch v := e.(type) {
	case *ast.Ident:
		return vindos[v.Name]
	case *ast.IndexExpr:
		return doUpload(v.X, vindos)
	case *ast.CallExpr:
		return doUpload(v.Fun, vindos)
	case *ast.SelectorExpr:
		if v.Sel.Name == "RawBody" || v.Sel.Name == "Arquivo" || v.Sel.Name == "Arquivos" {
			return true
		}
		return doUpload(v.X, vindos)
	}
	return false
}

func chamada(c *ast.CallExpr, pkg, nome string) bool {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != nome {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg
}
