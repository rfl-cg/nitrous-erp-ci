package acesso

import (
	"slices"
	"strings"
)

// Modelos de grupo do sistema (PERM-23, docs/modulos/permissoes-v2.md §17.1). Cada modelo é versionado em código: instanciar copia o modelo
// para a empresa (grupos_acesso.modelo_origem e modelo_versao) e não deixa vínculo vivo. Quando a versão do catálogo passa a do grupo, a tela
// mostra o que o modelo ganhou e a empresa aceita item a item. Limites sugeridos vão sempre vazios: a empresa preenche os valores.

// FormatoPolitica identifica o JSON de exportação e importação de grupos.
const FormatoPolitica = "nitrous.politica/v1"

// Modelo é um grupo pronto do catálogo do sistema.
type Modelo struct {
	Chave      string
	Versao     int
	Nome       string
	Descricao  string
	Tipo       TipoGrupo
	Permissoes []string
	Negadas    []string
}

var modelos = []Modelo{
	{"gerente_loja", 1, "Gerente de loja", "Tudo da loja, vê custos e relatórios; sem as configurações da empresa.", TipoPapel,
		[]string{"vendas.*", "cadastros.*", "estoque.*", "itens.*", "marketing.*", "relatorios.*", "financeiro.receber.*", "financeiro.pagar.ver"}, nil},
	{"supervisor_vendas", 1, "Supervisor de vendas", "Vendas, clientes, metas e comissões da equipe.", TipoPapel,
		[]string{"vendas.orcamentos.*", "vendas.vendas.*", "vendas.metas.ver", "vendas.comissoes.ver", "cadastros.clientes.*", "itens.produtos.ver"}, nil},
	{"vendedor_interno", 1, "Vendedor interno (balcão)", "Orçamentos e vendas do balcão e cadastro de clientes.", TipoPapel,
		[]string{"vendas.orcamentos.*", "vendas.vendas.ver", "vendas.vendas.criar", "cadastros.clientes.ver", "cadastros.clientes.criar", "itens.produtos.ver"}, nil},
	{"vendedor_externo", 1, "Vendedor externo", "Carteira própria, orçamentos e vendas em campo; sem exportar clientes.", TipoPapel,
		[]string{"vendas.orcamentos.*", "vendas.vendas.ver", "vendas.vendas.criar", "cadastros.clientes.ver", "cadastros.clientes.criar", "itens.produtos.ver"}, []string{"cadastros.clientes.exportar"}},
	{"comprador", 1, "Comprador", "Compras e cotações.", TipoPapel,
		[]string{"estoque.compras.*", "estoque.cotacoes.*", "cadastros.fornecedores.*", "itens.produtos.ver"}, nil},
	{"estoquista", 1, "Estoquista", "Movimentações, ajustes, transferências e contagens.", TipoPapel,
		[]string{"estoque.movimentacoes.*", "estoque.ajustes.*", "estoque.transferencias.*", "estoque.contagens.*", "itens.produtos.ver"}, nil},
	{"financeiro", 1, "Financeiro", "Contas a pagar e a receber, boletos e cheques.", TipoPapel,
		[]string{"financeiro.pagar.*", "financeiro.receber.*", "financeiro.boletos.*", "financeiro.cheques.*", "financeiro.relatorios.ver"}, nil},
	{"fiscal", 1, "Fiscal", "Notas, NFS-e e pacote do contador.", TipoPapel,
		[]string{"fiscal.notas.*", "fiscal.nfse.*", "fiscal.certificado.ver", "fiscal.pacote_contador.ver"}, nil},
	{"somente_leitura", 1, "Somente leitura (auditor interno)", "Todas as consultas, nenhuma gravação nem exportação.", TipoPapel,
		[]string{"vendas.vendas.ver", "vendas.orcamentos.ver", "cadastros.clientes.ver", "cadastros.fornecedores.ver", "estoque.movimentacoes.ver", "financeiro.pagar.ver", "financeiro.receber.ver", "fiscal.notas.ver", "relatorios.vendas.ver", "relatorios.estoque.ver", "relatorios.financeiro.ver"}, nil},
	{"ve_custos", 1, "Vê custos", "Complemento: mostra custo, lucro e margem.", TipoComplemento, []string{"relatorios.custos.ver"}, nil},
	{"pode_exportar", 1, "Pode exportar", "Complemento: exportar a lista de clientes.", TipoComplemento, []string{"cadastros.clientes.exportar"}, nil},
	{"sem_exportacao", 1, "Sem exportação", "Restrição: ninguém do grupo exporta a lista de clientes.", TipoRestricao, nil, []string{"cadastros.clientes.exportar"}},
	{"estagiario", 1, "Estagiário", "Restrição: não cancela nota nem exclui entrega.", TipoRestricao, nil, []string{"fiscal.notas.cancelar", "vendas.entregas.excluir"}},
}

// Modelos devolve o catálogo de modelos (cópia).
func Modelos() []Modelo {
	out := make([]Modelo, len(modelos))
	for i, m := range modelos {
		m.Permissoes, m.Negadas = slices.Clone(m.Permissoes), slices.Clone(m.Negadas)
		out[i] = m
	}
	return out
}

// ModeloPorChave acha um modelo do catálogo.
func ModeloPorChave(chave string) (Modelo, bool) {
	for _, m := range Modelos() {
		if m.Chave == chave {
			return m, true
		}
	}
	return Modelo{}, false
}

// ChaveConhecida diz se a chave existe no catálogo de permissões: «*», uma ação exata, ou um curinga «parte.*» que cobre alguma ação.
// A importação lista as desconhecidas em vez de ignorá-las em silêncio.
func ChaveConhecida(chave string) bool {
	if chave == "*" {
		return true
	}
	if _, ok := Info(Acao(chave)); ok {
		return true
	}
	prefixo, ok := strings.CutSuffix(chave, "*")
	if !ok || !strings.HasSuffix(prefixo, ".") {
		return false
	}
	for _, m := range Catalogo() {
		for _, a := range m.Acoes {
			if strings.HasPrefix(string(a.Chave), prefixo) {
				return true
			}
		}
	}
	return false
}
