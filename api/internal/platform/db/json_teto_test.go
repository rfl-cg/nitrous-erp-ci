package db

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"nitrous/api/internal/platform/arqtest"
)

// ROB-53: `_ = json.Unmarshal(` numa coluna jsonb faz o dado quebrado virar «vazio» e o fluxo seguir (reajuste com regra vazia,
// importação sem mapeamento, nota sem impostos). Quem lê coluna usa db.DecodificarJSON e propaga o erro. A guarda conta o descarte
// por arquivo e o teto só desce: um arquivo novo, ou um a mais num arquivo existente, reprova; um a menos também (baixe o teto).
// `//json:ok motivo` libera um ponto que não é coluna do banco (resposta de parceiro que pode vir torta).
const marcadorJSON = "//json:ok "

const motivoSegundaFatia = "ROB-53 (2.ª fatia, o que sobrou depois do ROB-72): conversa, assistente, IA, canais/etiquetas.go, canais/ml, canais/shopee, canais/regras.go e plataforma/resumo.go, sem efeito em dinheiro, nota ou importação"

// tetoJSON é a contagem de hoje por arquivo (caminho relativo a api/internal). Os arquivos da 1.ª fatia (reajuste, importação,
// pacote fiscal, NFS-e, NF-e, pedido, contabilidade, estoque e financeiro) não aparecem: o teto deles é 0.
var tetoJSON = map[string]arqtest.Excecao{
	"ai/providers.go":                 {N: 1, Motivo: motivoSegundaFatia},
	"aprovacaomcp/service.go":         {N: 1, Motivo: motivoSegundaFatia},
	"assistente/acoes.go":             {N: 2, Motivo: motivoSegundaFatia},
	"assistente/assistente.go":        {N: 1, Motivo: motivoSegundaFatia},
	"cadastros/funcionarios.go":       {N: 1, Motivo: motivoSegundaFatia},
	"cadastros/migracao_lote.go":      {N: 1, Motivo: motivoSegundaFatia},
	"cadastros/pessoas.go":            {N: 3, Motivo: motivoSegundaFatia},
	"canais/conector/chamada.go":      {N: 1, Motivo: motivoSegundaFatia},
	"canais/etiquetas.go":             {N: 4, Motivo: motivoSegundaFatia},
	"canais/ml/ml.go":                 {N: 1, Motivo: motivoSegundaFatia},
	"canais/ml/publicar.go":           {N: 1, Motivo: motivoSegundaFatia},
	"canais/regras.go":                {N: 1, Motivo: motivoSegundaFatia},
	"canais/shopee/shopee.go":         {N: 2, Motivo: motivoSegundaFatia},
	"concorrentes/service.go":         {N: 1, Motivo: motivoSegundaFatia},
	"conversa/modulos.go":             {N: 1, Motivo: motivoSegundaFatia},
	"conversa/passos.go":              {N: 3, Motivo: motivoSegundaFatia},
	"conversa/vivo.go":                {N: 3, Motivo: motivoSegundaFatia},
	"entregas/rua.go":                 {N: 1, Motivo: motivoSegundaFatia},
	"iaresumo/iaresumo.go":            {N: 1, Motivo: motivoSegundaFatia},
	"itens/auxiliares.go":             {N: 2, Motivo: motivoSegundaFatia},
	"itens/itens.go":                  {N: 3, Motivo: motivoSegundaFatia},
	"itens/lista.go":                  {N: 1, Motivo: motivoSegundaFatia},
	"mcpserver/escritas.go":           {N: 1, Motivo: motivoSegundaFatia},
	"mcpserver/eventos.go":            {N: 1, Motivo: motivoSegundaFatia},
	"plataforma/resumo.go":            {N: 1, Motivo: motivoSegundaFatia},
	"platform/audit/rastreio.go":      {N: 1, Motivo: motivoSegundaFatia},
	"relatorios/agendados/service.go": {N: 1, Motivo: motivoSegundaFatia},
	"rotas/visitas.go":                {N: 1, Motivo: motivoSegundaFatia},
	"seguranca/service.go":            {N: 1, Motivo: motivoSegundaFatia},
}

// descartesJSON devolve a posição de cada `_ = json.Unmarshal(...)` do arquivo que o marcador não libera.
func descartesJSON(f arqtest.Fonte) []token.Pos {
	var out []token.Pos
	ast.Inspect(f.Arquivo, func(n ast.Node) bool {
		a, ok := n.(*ast.AssignStmt)
		if !ok || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
			return true
		}
		if id, ok := a.Lhs[0].(*ast.Ident); !ok || id.Name != "_" {
			return true
		}
		c, ok := a.Rhs[0].(*ast.CallExpr)
		if !ok {
			return true
		}
		s, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || s.Sel.Name != "Unmarshal" {
			return true
		}
		if x, ok := s.X.(*ast.Ident); !ok || x.Name != "json" {
			return true
		}
		if !arqtest.Liberada(f, a.Pos(), marcadorJSON) {
			out = append(out, a.Pos())
		}
		return true
	})
	return out
}

func TestGuardaJSONDescartadoNoBanco(t *testing.T) {
	achou := map[string]int{}
	linhas := map[string][]string{}
	for _, f := range arqtest.Fontes(t, filepath.Join("..", ".."), arqtest.Opcoes{Comentarios: true}) {
		if strings.Contains(f.Rel, "fake") || strings.Contains(f.Rel, "falso") {
			continue // dublês de teste ficam como estão
		}
		for _, p := range arqtest.SemMotivo(f.Fset, f.Arquivo, marcadorJSON) {
			t.Errorf("%s: //json:ok sem motivo; diga por que o ponto não é coluna do banco", arqtest.Achado(f, p, ""))
		}
		for _, p := range descartesJSON(f) {
			achou[f.Rel]++
			linhas[f.Rel] = append(linhas[f.Rel], arqtest.Achado(f, p, "_ = json.Unmarshal(...)"))
		}
	}
	fora := arqtest.ConfereExcecoes(t, achou, tetoJSON)
	for _, rel := range fora {
		t.Errorf("%s: %d descarte(s) de erro de json.Unmarshal (teto %d). Em coluna jsonb use db.DecodificarJSON(raw, &destino, \"tabela.coluna\") e propague o erro; resposta de parceiro leva `//json:ok motivo`:\n  %s",
			rel, achou[rel], tetoJSON[rel].N, strings.Join(linhas[rel], "\n  "))
	}
}

func TestGuardaJSONDescartadoReconhece(t *testing.T) {
	const cabeca = "package x\nimport \"encoding/json\"\nfunc f(b []byte) {\n\tvar v any\n"
	casos := []struct {
		nome, corpo string
		quer        int
	}{
		{"descarte simples", "_ = json.Unmarshal(b, &v)", 1},
		{"dois descartes", "_ = json.Unmarshal(b, &v)\n\t_ = json.Unmarshal(b, &v)", 2},
		{"erro tratado", "if err := json.Unmarshal(b, &v); err != nil {\n\t\treturn\n\t}", 0},
		{"erro guardado", "err := json.Unmarshal(b, &v)\n\t_ = err", 0},
		{"liberado na mesma linha", "_ = json.Unmarshal(b, &v) //json:ok corpo de parceiro", 0},
		{"liberado na linha de cima", "//json:ok corpo de parceiro\n\t_ = json.Unmarshal(b, &v)", 0},
		{"marcador sem motivo não libera", "_ = json.Unmarshal(b, &v) //json:ok", 1},
		{"o texto numa string não conta", "_ = \"_ = json.Unmarshal(b, &v)\"", 0},
		{"outro pacote Unmarshal", "_ = yaml.Unmarshal(b, &v)", 0},
		{"Marshal não conta", "_, _ = json.Marshal(v)", 0},
	}
	for _, c := range casos {
		f := arqtest.Plantada(t, "plantada.go", cabeca+"\t"+c.corpo+"\n}\n")
		if got := len(descartesJSON(f)); got != c.quer {
			t.Errorf("%s: achou %d, quer %d", c.nome, got, c.quer)
		}
	}
	// o marcador sem motivo é apontado à parte, para a guarda dizer o que falta
	f := arqtest.Plantada(t, "plantada.go", cabeca+"\t_ = json.Unmarshal(b, &v) //json:ok\n}\n")
	if len(arqtest.SemMotivo(f.Fset, f.Arquivo, marcadorJSON)) != 1 {
		t.Error("marcador sem motivo não foi apontado")
	}
}
