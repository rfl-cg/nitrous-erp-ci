package app_test

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// As três leituras de segurança do MCP (PERM-26 e PERM-27) chamam o mesmo service do HTTP e exigem config.seguranca. A chave de API (mesmo a
// do administrador) leva só o escopo de leitura, que não inclui essa permissão (SEG-17): a chamada é recusada na entrada, nas três. Quem
// lê é a sessão da própria pessoa (OAuth), cujo caminho feliz é o do HTTP (acesso_perm26_test.go e acesso_perm27_test.go, mesmo service).
func TestAcessoMCPTrilhaEEmergenciasRecusaChave(t *testing.T) {
	x := novoP22(t, "MCP trilha")
	semPerm, _ := x.pessoa(t, "Sem Seguranca", []string{"vendas.vendas.ver"})
	for nome, sessao := range map[string]*mcp.ClientSession{"chave do administrador": x.h.sessaoMCP(t, x.admin), "chave de quem não tem config.seguranca": x.h.sessaoMCP(t, semPerm)} {
		for _, ferramenta := range []string{"listar_trilha_acesso", "verificar_trilha_acesso", "listar_emergencias"} {
			if _, err := chamarMCP(sessao, ferramenta, map[string]any{}); err == nil {
				t.Errorf("%s: %s não deveria ler", nome, ferramenta)
			}
		}
	}
	// o mesmo service responde 200 ao administrador pelo HTTP
	for _, rota := range []string{"/v1/acesso/auditoria", "/v1/acesso/auditoria/integridade", "/v1/acesso/emergencia"} {
		expect(t, x.admin.do("GET", rota, nil), 200)
		expect(t, semPerm.do("GET", rota, nil), 403)
	}
}
