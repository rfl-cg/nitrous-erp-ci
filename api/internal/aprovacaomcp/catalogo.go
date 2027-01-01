// Package aprovacaomcp é a escrita pelo MCP com aprovação humana (P-01b). Chave de API e acesso OAuth (agentes de IA) que
// pedem uma escrita não executam na hora: conforme a regra da empresa para o tipo de ação, a ferramenta é liberada, vira um
// pedido que espera uma pessoa com a permissão mcp.aprovar, ou é bloqueada. Aprovar executa a MESMA ferramenta, com os
// argumentos originais, sob as permissões de quem aprovou (conferidas de novo na hora): é o mesmo service da tela, então
// loja (S-04), fechamento de período (OE-01) e as demais regras valem. O pedido executa no máximo uma vez.
package aprovacaomcp

import "slices"

const (
	PermVer     = "mcp.aprovacoes.ver"
	PermAprovar = "mcp.aprovar"
	PermConfig  = "config.mcp"

	ModoLiberar  = "liberar"
	ModoPedir    = "pedir"
	ModoBloquear = "bloquear"

	// ClasseLeitura é só para a tela: ler dados nunca pede aprovação.
	ClasseLeitura = "leitura"

	RiscoBaixo = "baixo"
	RiscoMedio = "medio"
	RiscoAlto  = "alto"
)

// Classe é um tipo de ação dos agentes: a empresa escolhe o que fazer com todas as ferramentas dela de uma vez.
type Classe struct {
	Chave     string
	Nome      string
	Descricao string
	Padrao    string
	Fixa      bool // não se edita (ler dados)
}

// Classes, na ordem da tela. Tudo que grava pede aprovação e a nota fiscal fica bloqueada (decisão do Rafael na prévia).
var Classes = []Classe{
	{ClasseLeitura, "Ler dados (listar, consultar, relatórios)", "Sem risco de alteração", ModoLiberar, true},
	{"cadastros", "Criar e alterar cadastros", "Clientes, fornecedores, transportadoras, produtos e serviços", ModoPedir, false},
	{"vendas_compras", "Vendas, compras e devoluções", "Orçamentos, vendas, compras, cotações e devoluções", ModoPedir, false},
	{"financeiro", "Lançamentos, baixas e conciliação", "Movimenta valores", ModoPedir, false},
	{"estoque", "Ajustes e movimentos de estoque", "Ajustes, transferências, recebimentos e reposição", ModoPedir, false},
	{"sistema", "Configurações e integrações", "Lojas, avisos por e-mail e webhooks", ModoPedir, false},
	{"fiscal", "Emitir ou cancelar nota fiscal", "Emissão, cancelamento, conciliação e manifestação", ModoBloquear, false},
	{"fiscal_consulta", "Consultar notas na SEFAZ", "Só atualiza o estado da nota com a resposta da SEFAZ", ModoLiberar, false},
}

func classe(chave string) (Classe, bool) {
	for _, c := range Classes {
		if c.Chave == chave {
			return c, true
		}
	}
	return Classe{}, false
}

func modoValido(m string) bool {
	return slices.Contains([]string{ModoLiberar, ModoPedir, ModoBloquear}, m)
}

// Escrita descreve uma ferramenta MCP que grava: a que classe pertence, quanto risco tem e como se chama na tela.
type Escrita struct {
	Nome           string
	Classe         string
	Risco          string
	Titulo         string
	ExigeAprovacao bool
	// PermissaoDoPedido é a permissão que quem pede precisa ter: «a|b» = uma de (como perms.Require) e «a&b» = todas de (cada grupo
	// separado por «&» com a sintaxe de sempre, ex.: «x.criar|x.editar&y.baixar»; só vale no pedido do MCP, MCP-52). Sem ela a
	// ferramenta recusa de qualquer jeito, então o porteiro não abre pedido: a chave recebe o erro de sempre (DUP-239).
	PermissaoDoPedido string
}
