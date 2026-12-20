package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// SEG-19: a chave de leitura (mcp:read) não traz dados pessoais de funcionário (CPF, RG, nascimento, comissão);
// a tela e a sessão da pessoa com a permissão seguem iguais.
func TestMCPFuncionariosForaDaChaveDeLeitura(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Seg19")
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	r := c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vendedor Seg19", "email": "v@seg19.nitrous.test", "lojas": []string{lojas[0]["id"].(string)},
		"cpf": "52998224725", "data_nascimento": "1990-05-17", "acesso": map[string]any{"permitir": false}})
	expect(t, r, 201)
	id := r.M()["id"].(string)

	s := h.sessaoMCP(t, c)
	ctx := context.Background()
	for nome, args := range map[string]map[string]any{"ver_funcionario": {"id": id}, "listar_funcionarios": {}} {
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Fatalf("%s pela chave de leitura deveria recusar: %s", nome, textoMCP(res))
		}
		for _, vazou := range []string{"52998224725", "1990-05-17", "cpf", "rg", "nascimento", "comissao"} {
			if strings.Contains(strings.ToLower(textoMCP(res)), vazou) {
				t.Errorf("%s: a recusa traz %q", nome, vazou)
			}
		}
	}

	// A tela (sessão da pessoa) segue vendo o cadastro.
	expect(t, c.do("GET", "/v1/funcionarios/"+id, nil), 200)
}
