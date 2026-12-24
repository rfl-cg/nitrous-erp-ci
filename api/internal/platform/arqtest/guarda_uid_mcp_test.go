package arqtest

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"testing"
)

// uidSolto devolve a posição de cada `uuid.Parse(` de f que está fora da função `uid` (DUP-203). No mcpserver o id de uma ferramenta
// é lido por uid, uidOpcional e uidPonteiro (vendas.go, DUP-97): um lugar só escreve o `uuid.Parse` e a mensagem «<campo> inválido».
// Escrever o par à mão em cada ferramenta já deu 64 cópias do mesmo texto. Quem precisa de outro erro (por campo, com texto próprio,
// o erro de outro pacote) escreve `//uid:ok motivo` na linha ou na de cima. uuid.MustParse não é o alvo.
func uidSolto(f Fonte) []token.Pos {
	nome := NomeDoImport(f.Arquivo, "github.com/google/uuid")
	if nome == "" {
		return nil
	}
	var achados []token.Pos
	for _, d := range f.Arquivo.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if ok && fn.Recv == nil && fn.Name.Name == "uid" {
			continue // a única cópia que fica
		}
		ast.Inspect(d, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := c.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Parse" {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == nome {
				achados = append(achados, c.Pos())
			}
			return true
		})
	}
	return achados
}

func TestGuardaUIDMCPReconheceOCasoPlantado(t *testing.T) {
	const cab = "package x\nimport \"github.com/google/uuid\"\n"
	casos := []struct {
		nome, src string
		achados   int
		liberados int // dos achados, quantos têm `//uid:ok motivo`
	}{
		{"uuid.Parse solto", cab + "func f(s string) {\n\tid, err := uuid.Parse(s)\n}\n", 1, 0},
		{"dentro da função uid", cab + "func uid(s, campo string) (uuid.UUID, error) {\n\treturn uuid.Parse(s)\n}\n", 0, 0},
		{"em método chamado uid", cab + "func (s S) uid(x string) {\n\tuuid.Parse(x)\n}\n", 1, 0},
		{"dentro de closure de outra função", cab + "func f() {\n\tg := func(s string) { uuid.Parse(s) }\n}\n", 1, 0},
		{"só em comentário ou texto", cab + "// id, err := uuid.Parse(s)\nvar s = \"uuid.Parse(x)\"\n", 0, 0},
		{"MustParse não é o alvo", cab + "var a = uuid.MustParse(\"0b9f3c4e-6a1d-4f2b-9c3e-7d8a5b6c4e2f\")\n", 0, 0},
		{"liberado com motivo (linha de cima)", cab + "func f(s string) {\n\t//uid:ok erro por campo\n\tid, err := uuid.Parse(s)\n}\n", 1, 1},
		{"liberado com motivo (mesma linha)", cab + "func f(s string) {\n\tid, err := uuid.Parse(s) //uid:ok erro por campo\n}\n", 1, 1},
		{"liberado sem motivo não vale", cab + "func f(s string) {\n\t//uid:ok\n\tid, err := uuid.Parse(s)\n}\n", 1, 0},
		{"apelido do import", "package x\nimport u \"github.com/google/uuid\"\nfunc f(s string) {\n\tu.Parse(s)\n}\n", 1, 0},
		{"outro pacote com Parse", "package x\nimport \"time\"\nfunc f(s string) {\n\ttime.Parse(\"2006\", s)\n}\n", 0, 0},
	}
	for _, c := range casos {
		f := Plantada(t, "x.go", c.src)
		achados := uidSolto(f)
		if len(achados) != c.achados {
			t.Errorf("%s: achou %d, queria %d", c.nome, len(achados), c.achados)
			continue
		}
		lib := 0
		for _, p := range achados {
			if Liberada(f, p, "uid:ok") {
				lib++
			}
		}
		if lib != c.liberados {
			t.Errorf("%s: %d liberado(s), queria %d", c.nome, lib, c.liberados)
		}
	}
}

// uidSemMarcador são os arquivos quentes (AGENTS.md §6) onde ninguém acrescenta `//uid:ok`: o teto cobre os pontos que ficam.
var uidSemMarcador = map[string]bool{"server.go": true}

// uidMotivoServer é o motivo dos 5 pontos de server.go: arquivo quente, só um agente mexe por vez; as quatro mensagens «id inválido»
// do cadastro e dos itens trocam por uid na próxima passada do server.go, e o quinto (:700) lê o id de uma lista por campo.
const uidMotivoServer = "server.go é arquivo quente (AGENTS.md §6) e não leva marcador: 4 pontos «id inválido» de cadastros e itens que passam a usar uid quando o arquivo for liberado, e 1 por campo (lê id de uma lista)"

// uidMotivoMarcado é o motivo dos pontos de arquivo comum: cada `uuid.Parse` tem, na linha ou na de cima, o `//uid:ok` com a razão
// de não usar uid (erro por campo, texto próprio, erro de outro pacote, id opcional que não vira erro).
const uidMotivoMarcado = "cada ponto leva //uid:ok com o motivo: erro por campo, texto próprio, erro de outro pacote ou id que não vira erro; uid devolve sempre «<campo> inválido»"

// uidTeto é a contagem exata dos `uuid.Parse` fora de uid no mcpserver (47). Um a mais reprova até virar uid ou ganhar `//uid:ok`;
// um a menos reprova até o teto descer (a exceção não fica velha). O total só desce.
var uidTeto = map[string]Excecao{
	"acoes_massa.go":      {N: 1, Motivo: uidMotivoMarcado},
	"agenda.go":           {N: 4, Motivo: uidMotivoMarcado},
	"canais.go":           {N: 2, Motivo: uidMotivoMarcado},
	"canais_etiquetas.go": {N: 1, Motivo: uidMotivoMarcado},
	"concorrentes.go":     {N: 3, Motivo: uidMotivoMarcado},
	"contabilidade.go":    {N: 4, Motivo: uidMotivoMarcado},
	"financeiro.go":       {N: 13, Motivo: uidMotivoMarcado},
	"fiscal.go":           {N: 1, Motivo: uidMotivoMarcado},
	"lote_rastreio.go":    {N: 2, Motivo: uidMotivoMarcado},
	"migracao.go":         {N: 3, Motivo: uidMotivoMarcado},
	"pacote.go":           {N: 2, Motivo: uidMotivoMarcado},
	"rotas.go":            {N: 4, Motivo: uidMotivoMarcado},
	"server.go":           {N: 5, Motivo: uidMotivoServer},
}

// TestArquiteturaMCPLeIDPorUID percorre api/internal/mcpserver (fora dos testes).
func TestArquiteturaMCPLeIDPorUID(t *testing.T) {
	raiz := filepath.Join("..", "..", "mcpserver")
	achou := map[string]int{}
	msgs := map[string][]string{}
	for _, f := range Fontes(t, raiz, Opcoes{Comentarios: true}) {
		for _, p := range SemMotivo(f.Fset, f.Arquivo, "uid:ok") {
			t.Error(Achado(f, p, "marcador //uid:ok sem motivo: escreva por que o id não passa por uid (DUP-203)"))
		}
		for _, p := range uidSolto(f) {
			achou[f.Rel]++
			if !uidSemMarcador[f.Rel] && !Liberada(f, p, "uid:ok") {
				msgs[f.Rel] = append(msgs[f.Rel], Achado(f, p, "uuid.Parse solto: leia o id com uid(s, campo), uidOpcional ou uidPonteiro (vendas.go) ou escreva `//uid:ok motivo` (DUP-203)"))
			}
		}
	}
	for _, rel := range ConfereExcecoes(t, achou, uidTeto) {
		t.Errorf("%s: %d uuid.Parse fora de uid além do teto; use uid ou escreva `//uid:ok motivo` e suba o teto só se for um ponto novo justificado (DUP-203)", rel, achou[rel])
	}
	for _, ms := range msgs {
		for _, m := range ms {
			t.Error(m)
		}
	}
}
