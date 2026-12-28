package acesso

import (
	"context"

	"nitrous/api/internal/platform/authctx"
)

// Nivel é o reticulado de escopo de registro (permissoes-v2.md §4.3): nada < proprio < equipe < loja < empresa.
type Nivel int

const (
	NivelNada Nivel = iota
	NivelProprio
	NivelEquipe
	NivelLoja
	NivelEmpresa
)

func (n Nivel) String() string {
	switch n {
	case NivelProprio:
		return "proprio"
	case NivelEquipe:
		return "equipe"
	case NivelLoja:
		return "loja"
	case NivelEmpresa:
		return "empresa"
	}
	return "nada"
}

// Operacao diz o que a pessoa faz com o registro: ver (listar e ler) ou operar (mexer na carga, na rota...).
type Operacao string

const (
	OpVer    Operacao = "ver"
	OpOperar Operacao = "operar"
	// OpEditar e OpExcluir são as operações de escrita sobre um registro (PERM-05): na tabela escopos_registro herdam o nível de «ver»
	// quando a regra não diz outro (permissoes-v2.md §5.4).
	OpEditar  Operacao = "editar"
	OpExcluir Operacao = "excluir"
)

// Domínios que já tinham regra «só os meus» no código (§1.4). O nome é o do §9.1; não confundir com Dominio de uma ação do catálogo
// («vendas.vendas»): aqui é o domínio do registro.
const (
	DomComissoes   Dominio = "comissoes"
	DomMetas       Dominio = "metas"
	DomAgenda      Dominio = "agenda"
	DomEntregas    Dominio = "entregas"
	DomVisitas     Dominio = "visitas"
	DomCarteiraCRM Dominio = "carteira_crm"
)

// Domínios de registro do PERM-05 (§9.1): hoje sem restrição por dono (nível «loja»); a empresa que liga o motor num módulo escolhe o nível em
// escopos_registro. «orcamentos» e «vendas» são a mesma tabela (pedidos) em etapas diferentes, com a mesma regra de dono.
const (
	DomClientes   Dominio = "clientes"
	DomOrcamentos Dominio = "orcamentos"
	DomVendas     Dominio = "vendas"
	DomDevolucoes Dominio = "devolucoes"
	DomReceber    Dominio = "receber"
)

// Domínios de registro do PERM-06 (§9.1) que não tinham regra «só os meus» no código: compat «loja» (coletivos, como hoje).
const (
	DomProspeccao Dominio = "prospeccao"
	DomCompras    Dominio = "compras"
	DomCotacoes   Dominio = "cotacoes"
)

// RegraLegada é o escopo padrão compatível de um domínio e operação (§9.2): quem tem qualquer uma das permissões «amplas» enxerga
// o nível Amplo; quem não tem, o Padrao. Não vira linha de escopos_registro: é o padrão do domínio («sem vendas.comissoes.todos ⇒
// comissões proprio»). As permissões «todos» continuam no catálogo e continuam valendo; na compilação, tê-las equivale a escopo loja.
type RegraLegada struct {
	Dominio Dominio
	Op      Operacao
	Amplas  []Acao // qualquer uma delas concede Amplo
	Amplo   Nivel
	Padrao  Nivel
	Texto   string // a regra de hoje em uma frase (documentação e tela)
}

// regrasLegadas é a tabela dos seis domínios. A ordem e os textos seguem permissoes-v2.md §1.4 e §9.2.
var regrasLegadas = []RegraLegada{
	{DomComissoes, OpVer, []Acao{"vendas.comissoes.todos"}, NivelLoja, NivelProprio,
		"Sem vendas.comissoes.todos, só a comissão do próprio funcionário; pedir outro vendedor dá 403."},
	{DomMetas, OpVer, []Acao{"vendas.comissoes.todos", "vendas.metas.editar"}, NivelLoja, NivelProprio,
		"Sem vendas.comissoes.todos nem vendas.metas.editar, só as metas do próprio funcionário."},
	{DomAgenda, OpVer, []Acao{"agenda.equipe.ver"}, NivelLoja, NivelProprio,
		"Sem agenda.equipe.ver, só a própria agenda (item de outra pessoa não é encontrado)."},
	{DomEntregas, OpVer, nil, NivelLoja, NivelLoja,
		"A lista não é restrita: quem tem a permissão de ver enxerga todas as cargas das suas lojas."},
	{DomEntregas, OpOperar, []Acao{"vendas.entregas.excluir"}, NivelLoja, NivelProprio,
		"Operar só a própria carga, salvo com vendas.entregas.excluir."},
	{DomVisitas, OpVer, []Acao{"rotas.ver"}, NivelLoja, NivelProprio,
		"Quem só tem rotas.visitar vê apenas a própria rota, mesmo na «Equipe»; rotas.ver vê todas."},
	{DomCarteiraCRM, OpVer, []Acao{"rotas.ver", "rotas.editar"}, NivelLoja, NivelProprio,
		"Sem rotas.ver nem rotas.editar, só a própria carteira de clientes (e o que for dela)."},
	// PERM-05: sem restrição por dono hoje (§1.4: quem tem a permissão de ver enxerga tudo das suas lojas). Só uma regra de escopos_registro,
	// com o módulo em modo «ativo», muda isto.
	// PERM-06: coletivos hoje, como clientes e vendas.
	{DomProspeccao, OpVer, nil, NivelLoja, NivelLoja, "Sem restrição por vendedor: quem pode ver prospecções enxerga todas as da empresa."},
	{DomCompras, OpVer, nil, NivelLoja, NivelLoja, "Sem restrição por comprador: quem pode ver compras enxerga todas as das suas lojas."},
	{DomCotacoes, OpVer, nil, NivelLoja, NivelLoja, "Sem restrição por comprador: quem pode ver cotações enxerga todas as das suas lojas."},
	{DomClientes, OpVer, nil, NivelLoja, NivelLoja, "Sem restrição por vendedor: quem pode ver clientes enxerga todos os cadastros da empresa."},
	{DomOrcamentos, OpVer, nil, NivelLoja, NivelLoja, "Sem restrição por vendedor: quem pode ver orçamentos enxerga todos os das suas lojas."},
	{DomVendas, OpVer, nil, NivelLoja, NivelLoja, "Sem restrição por vendedor: quem pode ver vendas enxerga todas as das suas lojas."},
	{DomDevolucoes, OpVer, nil, NivelLoja, NivelLoja, "Sem restrição por vendedor: quem pode ver devoluções enxerga todas as das suas lojas."},
	{DomReceber, OpVer, nil, NivelLoja, NivelLoja, "Sem restrição por vendedor: quem pode ver contas a receber enxerga todas as das suas lojas."},
}

// RegrasLegadas devolve a tabela do catálogo de domínios (cópia): a tela do editor e os testes a leem.
func RegrasLegadas() []RegraLegada {
	out := make([]RegraLegada, len(regrasLegadas))
	copy(out, regrasLegadas)
	return out
}

func regraLegada(d Dominio, op Operacao) (RegraLegada, bool) {
	for _, r := range regrasLegadas {
		if r.Dominio == d && r.Op == op {
			return r, true
		}
	}
	return RegraLegada{}, false
}

// nivelCom aplica a regra do catálogo com a função que diz se a pessoa tem uma ação.
func nivelCom(d Dominio, op Operacao, tem func(Acao) bool) Nivel {
	r, ok := regraLegada(d, op)
	if !ok {
		return NivelNada
	}
	for _, a := range r.Amplas {
		if tem(a) {
			return r.Amplo
		}
	}
	return r.Padrao
}

// NivelLegado é o escopo que o legado dava ao principal no domínio e operação. Puro: lê só as permissões. Domínio ou operação que
// não está no catálogo devolve NivelNada.
func NivelLegado(p authctx.Principal, d Dominio, op Operacao) Nivel {
	return nivelCom(d, op, func(a Acao) bool { return TemPerm(p, string(a)) })
}

// NivelDe é o escopo efetivo do principal do contexto no domínio e operação. Em modo compatível (o de todas as empresas hoje) é o
// NivelLegado, exatamente o que cada tela decidia sozinha; sem principal, NivelNada. Cada permissão amplas consultada passa por Pode,
// como o perms.Has que ela substitui (o observador da varredura de rotas continua vendo a consulta).
func NivelDe(ctx context.Context, d Dominio, op Operacao) Nivel {
	if _, ok := authctx.From(ctx); !ok {
		return NivelNada
	}
	return nivelCom(d, op, func(a Acao) bool { return Pode(ctx, a) })
}

// SoProprio diz se o principal fica restrito aos próprios registros no domínio e operação (nível abaixo de «loja»). É o
// `!perms.Has(ctx, "...todos")` que cada área escrevia à mão.
func SoProprio(ctx context.Context, d Dominio, op Operacao) bool {
	return NivelDe(ctx, d, op) < NivelLoja
}

// DominioDaEtapa é o domínio de escopo de registro do pedido: orçamento e venda são a mesma tabela, com a mesma regra de dono (§9.1).
func DominioDaEtapa(etapa string) Dominio {
	if etapa == "orcamento" {
		return DomOrcamentos
	}
	return DomVendas
}

// DominioDoLancamento é o domínio de escopo de registro do lançamento: só a conta a receber tem dono; a pagar devolve vazio.
func DominioDoLancamento(tipo string) Dominio {
	if tipo == "receber" {
		return DomReceber
	}
	return ""
}
