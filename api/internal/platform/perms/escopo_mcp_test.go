package perms

import (
	"strings"
	"testing"
)

// SEG-17: o escopo mcp:read é o de um agente de IA que só lê. Uma injeção de prompt no agente não pode ler segurança,
// chaves, segredos nem dados de todos (*.todos); o que a pessoa vê na tela continua na tela.
func TestEscopoMCPReadEnxuto(t *testing.T) {
	// Leituras que não terminam em «.ver», cada uma justificada.
	// config.eventos: lista os eventos do sistema que a empresa já vê na tela de integrações (sem segredo).
	// cadastros.privacidade: no agente só abre a LISTA dos pedidos do titular (prazo e resultado, sem o conteúdo); o relatório de dados e a
	// anonimização recusam qualquer canal que não seja uma pessoa logada na tela (exigePrivacidade em cadastros/privacidade.go).
	permitidasSemVer := map[string]string{"config.eventos": "eventos do sistema, sem dado sensível",
		"cadastros.privacidade": "só a lista de pedidos do titular; relatório e anonimização exigem pessoa logada na tela"}
	proibidos := []string{"seguranca", "chaves_api", ".todos", "excluir", "apagar", "segredo", "iam.", "config.grupos", "config.usuarios",
		// SEG-19: dados pessoais de funcionário (CPF, RG, nascimento, comissão) não vão ao agente que só lê.
		"funcionarios"}
	for _, p := range Escopos["mcp:read"] {
		for _, f := range proibidos {
			if strings.Contains(p, f) {
				t.Errorf("mcp:read leva %s (contém %q): permissão sensível não entra no escopo de leitura do agente", p, f)
			}
		}
		if _, ok := permitidasSemVer[p]; !ok && !strings.HasSuffix(p, ".ver") {
			t.Errorf("mcp:read leva %s, que não termina em .ver nem está na lista permitida com justificativa", p)
		}
	}
}

// SEG-25: a prévia do fechamento abre para a chave só com a própria comissão (vendas.comissoes.ver); ver as de todos e fechar
// comissões (mexe em dinheiro) não entram em nenhum escopo da chave.
func TestEscopoMCPSemComissoesDeTodosNemFechar(t *testing.T) {
	for _, escopo := range []string{"mcp:read", "mcp:write"} {
		for _, p := range Escopos[escopo] {
			if p == "vendas.comissoes.todos" || p == "vendas.comissoes.fechar" {
				t.Errorf("%s leva %s: a chave de API não vê a comissão de todos nem fecha comissões", escopo, p)
			}
		}
	}
}
