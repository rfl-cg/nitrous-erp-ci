package acesso

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"nitrous/api/internal/platform/authctx"
)

// PERM-35: o catálogo comum da IA (permissões v2, §23.8). Toda ferramenta que a IA pode usar declara aqui o módulo de IA e a ação
// de permissão que o service confere: as ferramentas do MCP (e do Assistente, que usa as mesmas), as ferramentas da IA do atendimento,
// as propostas de `assistente.permitidas` e os comandos de `conversa.acoesIA`. É só o registro: nada aqui liga, desliga ou filtra
// ferramenta (isso é o perfil de IA, PERM-36). A listagem que cada canal oferece continua a de antes.

// ModuloIA é um módulo de IA: segue os módulos do dock, para o administrador reconhecer o que está ligando (§23.8).
type ModuloIA string

const (
	IACadastros  ModuloIA = "cadastros"
	IAItens      ModuloIA = "itens"
	IAEstoque    ModuloIA = "estoque"
	IAVendas     ModuloIA = "vendas"
	IAFinanceiro ModuloIA = "financeiro"
	IAFiscal     ModuloIA = "fiscal"
	IARelatorios ModuloIA = "relatorios"
	IACRM        ModuloIA = "crm"
	IAMarketing  ModuloIA = "marketing"
	IACanais     ModuloIA = "canais"
	IASistema    ModuloIA = "sistema"
	// IANucleo não se desliga e não devolve dado de negócio: é o que deixa a IA explicar o que ela não pode (§23.8, regra 3).
	IANucleo ModuloIA = "nucleo"
)

// ModuloIAInfo é um módulo do catálogo com o nome que a tela mostra.
type ModuloIAInfo struct {
	Chave ModuloIA
	Nome  string
	Fixo  bool // não se desliga (nucleo)
}

var modulosIA = []ModuloIAInfo{
	{IACadastros, "Cadastros", false},
	{IAItens, "Itens", false},
	{IAEstoque, "Estoque e compras", false},
	{IAVendas, "Vendas", false},
	{IAFinanceiro, "Financeiro", false},
	{IAFiscal, "Fiscal", false},
	{IARelatorios, "Relatórios", false},
	{IACRM, "CRM e agenda", false},
	{IAMarketing, "Marketing", false},
	{IACanais, "Canais e integrações", false},
	{IASistema, "Sistema", false},
	{IANucleo, "Núcleo", true},
}

// ModulosIA devolve os módulos de IA na ordem em que a tela os mostra.
func ModulosIA() []ModuloIAInfo { return append([]ModuloIAInfo(nil), modulosIA...) }

// Valido diz se o módulo existe no catálogo.
func (m ModuloIA) Valido() bool {
	for _, x := range modulosIA {
		if x.Chave == m {
			return true
		}
	}
	return false
}

// TipoIA separa as listas do catálogo: o mesmo nome pode existir em duas (buscar_produtos é do MCP e da IA do atendimento).
type TipoIA string

const (
	// IATipoFerramenta: ferramenta do MCP; o Assistente usa as de leitura, a conversa e o MCP externo usam as mesmas definições.
	IATipoFerramenta TipoIA = "ferramenta"
	// IATipoAtendimento: ferramenta da IA do atendimento (WhatsApp), de escopo fixado pelo servidor.
	IATipoAtendimento TipoIA = "atendimento"
	// IATipoProposta: escrita que o Assistente pode propor (assistente.permitidas e locais).
	IATipoProposta TipoIA = "proposta"
	// IATipoConversa: a ferramenta que o modelo vê na conversa que opera o ERP (traduzir_comandos).
	IATipoConversa TipoIA = "conversa"
	// IATipoComando: comando da conversa que opera o ERP (conversa.acoesIA).
	IATipoComando TipoIA = "comando"
)

// AcaoSemPermissao é a ação de quem não exige permissão própria (como em rotasAcoes: «qualquer pessoa autenticada»).
const AcaoSemPermissao = "*"

// EntradaIA é uma ferramenta, proposta ou comando com o módulo e a ação declarados.
type EntradaIA struct {
	Tipo   TipoIA
	Nome   string
	Modulo ModuloIA
	// Acao é a permissão que o service confere («a|b» = qualquer uma, «a&b» = todas) ou «*» (sem permissão própria). O motor
	// da IA por perfil (PERM-36) a usa fora do modo compatível; hoje só descreve.
	Acao string
}

// PseudoAcao é a ação gerada do catálogo (§23.7): `ia.ferramenta:<nome>` e `ia.propor:<modulo>.<nome>`. Nunca é concedida à mão: serve
// ao simulador, ao «explicar» e ao registro de acesso.
func (e EntradaIA) PseudoAcao() string {
	if e.Tipo == IATipoProposta {
		return "ia.propor:" + string(e.Modulo) + "." + e.Nome
	}
	return "ia.ferramenta:" + e.Nome
}

type chaveIA struct {
	tipo TipoIA
	nome string
}

var (
	iaMu       sync.RWMutex
	iaEntradas = map[chaveIA]EntradaIA{}
)

// RegistrarIA declara uma entrada. É o único caminho de registro: o `def` do MCP, `assistente.permitidas`, `conversa.acoesIA` e a IA
// do atendimento passam por aqui, e quem acrescenta uma ferramenta nova declara o módulo e a ação na mesma chamada (a varredura
// TestIAFerramentasDeclaradas reprova a que ficar sem). Registrar de novo o mesmo nome vale pela última declaração (o MCP é
// montado várias vezes nos testes).
func RegistrarIA(e EntradaIA) {
	iaMu.Lock()
	iaEntradas[chaveIA{e.Tipo, e.Nome}] = e
	iaMu.Unlock()
}

// EntradaDaIA devolve uma entrada do catálogo.
func EntradaDaIA(tipo TipoIA, nome string) (EntradaIA, bool) {
	iaMu.RLock()
	defer iaMu.RUnlock()
	e, ok := iaEntradas[chaveIA{tipo, nome}]
	return e, ok
}

// EntradasIA devolve as entradas de um tipo, em ordem de nome.
func EntradasIA(tipo TipoIA) []EntradaIA {
	iaMu.RLock()
	var out []EntradaIA
	for k, e := range iaEntradas {
		if k.tipo == tipo {
			out = append(out, e)
		}
	}
	iaMu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Nome < out[j].Nome })
	return out
}

// ProblemasIA confere tudo o que está no catálogo dos tipos dados (ver ProblemasDe).
func ProblemasIA(tipos ...TipoIA) []string {
	var es []EntradaIA
	for _, t := range tipos {
		es = append(es, EntradasIA(t)...)
	}
	return ProblemasDe(es...)
}

// ProblemasDe confere as entradas dadas e devolve uma frase por falha: módulo ausente ou desconhecido, ação ausente ou fora do catálogo de
// permissões. Vazio = tudo declarado. Os testes de varredura escolhem as entradas que montaram (o registro é global e outros testes
// registram ferramentas de brinquedo).
func ProblemasDe(entradas ...EntradaIA) []string {
	var ps []string
	for _, e := range entradas {
		if !e.Modulo.Valido() {
			ps = append(ps, fmt.Sprintf("%s %s: módulo de IA ausente ou desconhecido (%q)", e.Tipo, e.Nome, e.Modulo))
		}
		if e.Acao == "" {
			ps = append(ps, fmt.Sprintf("%s %s: ação ausente (use %q se não exige permissão)", e.Tipo, e.Nome, AcaoSemPermissao))
			continue
		}
		for _, a := range PartesDaAcao(e.Acao) {
			if a == AcaoSemPermissao || len(Catalogo()) == 0 {
				continue
			}
			if _, ok := Info(Acao(a)); !ok {
				ps = append(ps, fmt.Sprintf("%s %s: a ação %q não está no catálogo de permissões", e.Tipo, e.Nome, a))
			}
		}
	}
	return ps
}

// TemAcaoDeEscrita diz se a ação declarada exige alguma permissão que não é só de leitura (verbo «ver») nem «*». Uma ferramenta que grava
// com só «ver» declarado quase sempre guardou a primeira consulta do service (a leitura prévia) no lugar da permissão de gravar.
func TemAcaoDeEscrita(acao string) bool {
	for _, p := range PartesDaAcao(acao) {
		if p != AcaoSemPermissao && !strings.HasSuffix(p, ".ver") {
			return true
		}
	}
	return false
}

// PartesDaAcao separa «a|b» e «a&b» nas ações simples.
func PartesDaAcao(acao string) []string {
	return strings.FieldsFunc(acao, func(r rune) bool { return r == '|' || r == '&' })
}

// PodeAcao diz se o principal do contexto atende à expressão de ação do catálogo da IA («a|b» = qualquer uma, «a&b» = todas, «*» = sem permissão própria).
func PodeAcao(ctx context.Context, acao string) bool {
	if acao == AcaoSemPermissao {
		return true
	}
	if acao == "" {
		return false
	}
	for _, parte := range strings.Split(acao, "&") {
		tem := false
		for _, a := range strings.Split(parte, "|") {
			tem = tem || Pode(ctx, Acao(a))
		}
		if !tem {
			return false
		}
	}
	return true
}

type ferramentaKey struct{}

// ComFerramenta guarda no contexto a ferramenta em execução; o motor a usa para ligar cada decisão à ferramenta (explicação, log e a
// varredura que deriva a ação). Hoje só observa: nenhuma decisão muda.
func ComFerramenta(ctx context.Context, nome string) context.Context {
	return context.WithValue(ctx, ferramentaKey{}, nome)
}

// FerramentaDe devolve a ferramenta em execução, se o contexto veio de uma.
func FerramentaDe(ctx context.Context) string { s, _ := ctx.Value(ferramentaKey{}).(string); return s }

// PessoaNaTela diz se quem pede é a própria pessoa usando o sistema: nem o assistente, nem um agente (MCP), nem uma chave.
func PessoaNaTela(ctx context.Context) bool {
	p := authctx.Atual(ctx)
	return p.Tipo == "usuario" && p.Canal != "ia" && p.Canal != CanalMCP && FerramentaDe(ctx) == ""
}

// AcaoDaFerramenta devolve a ação derivada (tabela gerada em ferramentas_acoes.go) de uma ferramenta do MCP.
func AcaoDaFerramenta(nome string) (string, bool) {
	a, ok := ferramentasAcoes[nome]
	return a, ok
}

// NomesDaTabelaDeFerramentas devolve as ferramentas da tabela gerada, em ordem (para o teste que a confere).
func NomesDaTabelaDeFerramentas() []string {
	nomes := make([]string, 0, len(ferramentasAcoes))
	for n := range ferramentasAcoes {
		nomes = append(nomes, n)
	}
	sort.Strings(nomes)
	return nomes
}
