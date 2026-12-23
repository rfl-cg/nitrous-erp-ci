package app_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// SEG-54: nas ações em massa, a chave sem a permissão da «acao» não abre pedido (a ferramenta recusa na hora); com ela, o pedido nasce como antes.
func TestMCPPedidoDeAcaoEmMassaExigePermissaoDaChave(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("SEG54 Massa")
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	agente, pedidos := agentesDeGrupo(t, h, c)
	ids := []string{uuid.NewString()}
	args := func(acao string) map[string]any { return map[string]any{"ids": ids, "acao": acao} }
	cad := func(papel, acao string) map[string]any {
		return map[string]any{"papel": papel, "ids": ids, "acao": acao}
	}

	editaItens := agente("Edita itens SEG54", "itens.produtos.ver", "itens.produtos.editar", "itens.servicos.ver", "itens.servicos.editar")
	soVer := agente("Só ver SEG54", "itens.produtos.ver", "itens.servicos.ver", "cadastros.clientes.ver", "cadastros.fornecedores.ver")
	editaFornecedor := agente("Edita fornecedor SEG54", "cadastros.fornecedores.ver", "cadastros.fornecedores.editar")
	for nome, caso := range map[string]struct {
		a    *agenteMCP
		tool string
		args map[string]any
	}{
		"excluir produtos só com editar":   {editaItens, "acao_em_massa_produtos", args("excluir")},
		"excluir serviços só com editar":   {editaItens, "acao_em_massa_servicos", args("excluir")},
		"inativar produtos só com ver":     {soVer, "acao_em_massa_produtos", args("inativar")},
		"inativar serviços só com ver":     {soVer, "acao_em_massa_servicos", args("inativar")},
		"excluir clientes só com ver":      {soVer, "acao_em_massa_cadastros", cad("cliente", "excluir")},
		"inativar clientes só com ver":     {soVer, "acao_em_massa_cadastros", cad("cliente", "inativar")},
		"excluir clientes de outro papel":  {editaFornecedor, "acao_em_massa_cadastros", cad("cliente", "excluir")},
		"inativar clientes de outro papel": {editaFornecedor, "acao_em_massa_cadastros", cad("cliente", "inativar")},
	} {
		res := caso.a.chama(caso.tool, caso.args)
		if txt := textoMCP(res); !res.IsError || !strings.Contains(txt, "permissão") || strings.Contains(txt, "aguardando_aprovacao") {
			t.Errorf("%s: a ferramenta deve recusar na hora por falta de permissão: %s", nome, txt)
		}
	}
	if n := pedidos(); n != 0 {
		t.Fatalf("chave recusada não abre pedido: %d", n)
	}

	// quem tem a permissão continua abrindo o pedido
	pendenteDe(t, editaItens.chama("acao_em_massa_produtos", args("inativar")))
	pendenteDe(t, editaItens.chama("acao_em_massa_servicos", args("inativar")))
	excluiItens := agente("Exclui itens SEG54", "itens.produtos.excluir", "itens.servicos.excluir")
	pendenteDe(t, excluiItens.chama("acao_em_massa_produtos", args("excluir")))
	pendenteDe(t, excluiItens.chama("acao_em_massa_servicos", args("excluir")))
	// excluir cadastro: nenhum escopo leva o «excluir», e o pedido de quem edita o papel segue valendo (quem aprova é que exclui)
	r := c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PF", "nome": "Fornecedor SEG54"})
	expect(t, r, 201)
	forn := r.M()["id"].(string)
	pedido := pendenteDe(t, editaFornecedor.chama("acao_em_massa_cadastros", map[string]any{"papel": "fornecedor", "ids": []string{forn}, "acao": "excluir"}))
	aprovarPedidoMCP(t, c, pedido)
	expect(t, c.do("GET", "/v1/fornecedores/"+forn, nil), 404)
	if n := pedidos(); n != 5 {
		t.Fatalf("esperava 5 pedidos, veio %d", n)
	}
}
