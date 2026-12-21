package acesso

// Catálogo de escopos para a tela (PERM-06, permissoes-v2.md §9.2): quais domínios aceitam regra, em que níveis e para quais operações.
// Não decide nada: quem decide é o motor (Escopo). A tela do editor de grupos e o MCP leem a mesma tabela.

// InfoEscopo descreve um domínio para a tela do editor de grupos.
type InfoEscopo struct {
	Dominio   Dominio
	Rotulo    string // «Clientes», «Contas a receber»…
	Area      string // a seção da tela («Vendas», «Agenda»…)
	Niveis    []Nivel
	Operacoes []OperacaoEscopo
	Texto     string // o que vale hoje, sem regra (a frase do catálogo de domínios)
}

// OperacaoEscopo é uma linha do editor: «ver» (listar e ler) ou «editar» (editar, excluir e operar).
type OperacaoEscopo struct {
	Operacao Operacao // OpVer ou OpEditar
	Rotulo   string   // «Ver», «Editar», «Operar a carga»
	// Padrao é o nível que vale sem regra para quem não tem a permissão ampla; PadraoAmplo, para quem tem (a mesma coisa quando não há).
	Padrao      Nivel
	PadraoAmplo Nivel
}

var (
	niveisTodos   = []Nivel{NivelProprio, NivelEquipe, NivelLoja, NivelEmpresa}
	niveisAteLoja = []Nivel{NivelProprio, NivelEquipe, NivelLoja}
)

// catalogoEscopos segue a ordem do §9.1. Domínio com escrita própria tem a linha «Editar» (clientes, pedidos, compras...); os que só
// mudam o que se vê (comissões, metas, agenda, visitas, CRM) têm só «Ver».
var catalogoEscopos = []InfoEscopo{
	{DomClientes, "Clientes", "Cadastros", niveisTodos, ve(DomClientes, "Editar"), ""},
	{DomOrcamentos, "Orçamentos", "Vendas", niveisTodos, ve(DomOrcamentos, "Editar"), ""},
	{DomVendas, "Vendas", "Vendas", niveisTodos, ve(DomVendas, "Editar"), ""},
	{DomDevolucoes, "Devoluções", "Vendas", niveisTodos, ve(DomDevolucoes, "Editar"), ""},
	{DomReceber, "Contas a receber", "Financeiro", niveisTodos, ve(DomReceber, "Editar"), ""},
	{DomComissoes, "Comissões", "Vendas", niveisAteLoja, soVer(DomComissoes), ""},
	{DomMetas, "Metas de venda", "Vendas", niveisAteLoja, soVer(DomMetas), ""},
	{DomAgenda, "Agenda (equipe)", "Agenda", niveisAteLoja, soVer(DomAgenda), ""},
	{DomEntregas, "Entregas", "Vendas", niveisAteLoja, []OperacaoEscopo{linha(DomEntregas, OpVer, OpVer, "Ver as cargas"), linha(DomEntregas, OpEditar, OpOperar, "Operar a carga")}, ""},
	{DomVisitas, "Rotas e visitas", "Rotas e CRM", niveisAteLoja, soVer(DomVisitas), ""},
	{DomProspeccao, "Prospecção", "Rotas e CRM", niveisTodos, ve(DomProspeccao, "Editar"), ""},
	{DomCarteiraCRM, "Carteira do CRM", "Rotas e CRM", niveisAteLoja, soVer(DomCarteiraCRM), ""},
	{DomCompras, "Compras", "Estoque", niveisTodos, ve(DomCompras, "Editar"), ""},
	{DomCotacoes, "Cotações", "Estoque", niveisTodos, ve(DomCotacoes, "Editar"), ""},
}

// linha monta a operação da tela (op: «ver» ou «editar») com o padrão da regra legada do motor (legada: a operação que a regra do catálogo
// de domínios usa; entregas «editar» é a regra de «operar»). Sem regra própria, vale a de «ver» (§5.4).
func linha(d Dominio, op, legada Operacao, rotulo string) OperacaoEscopo {
	r, ok := regraLegada(d, legada)
	if !ok {
		r, _ = regraLegada(d, OpVer)
	}
	return OperacaoEscopo{Operacao: op, Rotulo: rotulo, Padrao: r.Padrao, PadraoAmplo: r.Amplo}
}

func soVer(d Dominio) []OperacaoEscopo { return []OperacaoEscopo{linha(d, OpVer, OpVer, "Ver")} }

func ve(d Dominio, editar string) []OperacaoEscopo {
	return []OperacaoEscopo{linha(d, OpVer, OpVer, "Ver"), linha(d, OpEditar, OpEditar, editar)}
}

// CatalogoDeEscopos devolve o catálogo da tela (cópia), com o texto da regra de hoje de cada domínio.
func CatalogoDeEscopos() []InfoEscopo {
	out := make([]InfoEscopo, len(catalogoEscopos))
	copy(out, catalogoEscopos)
	for i := range out {
		if r, ok := regraLegada(out[i].Dominio, OpVer); ok {
			out[i].Texto = r.Texto
		}
	}
	return out
}

// InfoDoEscopo devolve o item do catálogo do domínio.
func InfoDoEscopo(d Dominio) (InfoEscopo, bool) {
	for _, i := range CatalogoDeEscopos() {
		if i.Dominio == d {
			return i, true
		}
	}
	return InfoEscopo{}, false
}

// Aceita diz se o domínio aceita regra neste nível (o §9.2: comissões, metas, agenda, entregas, visitas e CRM vão até «loja»).
func (i InfoEscopo) Aceita(n Nivel) bool {
	for _, x := range i.Niveis {
		if x == n {
			return true
		}
	}
	return false
}

// AceitaOperacao diz se a tela oferece regra para a operação («ver» ou «editar»).
func (i InfoEscopo) AceitaOperacao(op Operacao) bool {
	for _, o := range i.Operacoes {
		if o.Operacao == op {
			return true
		}
	}
	return false
}
