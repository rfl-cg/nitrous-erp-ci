package acesso

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// PERM-19 (permissoes-v2.md §14): ações perigosas e confirmação reforçada (step-up).
//
// Este arquivo decide SE uma ação pede confirmação (modo do módulo, configuração da empresa, tipo de principal, sombra); o desafio, a
// prova e a conferência do código ficam no iam (que se registra aqui por RegistrarConfirmador, porque o acesso não pode importar o iam).
// Duas portas chamam a decisão, as duas pelo mesmo caminho: o HTTP (httpapi.authMiddleware, pela ação declarada da rota) e o MCP
// (mcpserver, pela permissão do pedido da ferramenta), onde a confirmação vira aprovação humana (aprovacaomcp).
// Em modo compat nada é lido nem exigido: é o comportamento de hoje.

// Métodos de confirmação (acoes_confirmacao.metodo). A força cresce na ordem: senha < codigo < app.
const (
	MetodoSenha         = "senha"
	MetodoCodigo        = "codigo"
	MetodoApp           = "app"
	MetodoSegundaPessoa = "segunda_pessoa"
)

// MetodoValido diz se é um dos quatro métodos do spec.
func MetodoValido(m string) bool {
	return m == MetodoSenha || m == MetodoCodigo || m == MetodoApp || m == MetodoSegundaPessoa
}

// Forca ordena os métodos que a própria pessoa prova (segunda_pessoa não entra: é de outra natureza). Zero = não comparável.
func Forca(m string) int {
	switch m {
	case MetodoSenha:
		return 1
	case MetodoCodigo:
		return 2
	case MetodoApp:
		return 3
	}
	return 0
}

// AcaoPerigosa é uma ação do catálogo sugerido (§14.1): a empresa liga, com o método que quiser; nada vem ligado.
type AcaoPerigosa struct {
	Acao           Acao
	Nome           string
	MetodoSugerido string
	Motivo         string
}

// acoesPerigosas é o catálogo do §14.1 traduzido para as permissões que existem hoje. Só entram chaves do catálogo de permissões, para a
// configuração ser conferida (AcaoPerigosaValida) e para a ação da rota e a permissão do pedido do MCP casarem pelo mesmo nome.
var acoesPerigosas = []AcaoPerigosa{
	{"config.grupos", "Alterar grupos, ajustes, limites e escopos; desativar o 2FA ou redefinir a senha de alguém", MetodoApp, "Escalada de privilégio e tomada de conta"},
	{"config.chaves_api", "Criar chave de API", MetodoApp, "Acesso de máquina"},
	{"config.mcp", "Alterar o que os agentes de IA (MCP) fazem automaticamente", MetodoApp, "Acesso de máquina"},
	{"fiscal.notas.cancelar", "Cancelar NF-e e NFC-e e inutilizar numeração", MetodoSenha, "Irreversível"},
	{"financeiro.baixar", "Dar baixa e estornar baixa de lançamento", MetodoSenha, "Financeiro"},
	{"estoque.ajustes.zerar", "Zerar o estoque da loja", MetodoSegundaPessoa, "Destrutivo"},
	{"config.fechamento.excecao", "Liberar exceção ao fechamento de período", MetodoApp, "Contábil"},
	{"config.contabilidade", "Convidar o contador e reabrir período", MetodoApp, "Contábil"},
	{"config.empresa", "Alterar dados da empresa (inclui a chave Pix e a conta)", MetodoApp, "Desvio de recebimentos"},
	{"cadastros.clientes.exportar", "Exportar a lista de clientes", MetodoCodigo, "Vazamento"},
}

// acoesDeLeitura são as ações do catálogo que também valem numa requisição de leitura (GET): quem EXPORTA leva dados embora. As demais
// protegem mudanças; a permissão delas também abre telas de consulta (listar chaves, ver grupos), que seguem sem pedir nada.
var acoesDeLeitura = map[Acao]bool{"cadastros.clientes.exportar": true}

// AcoesPerigosas devolve o catálogo sugerido (cópia).
func AcoesPerigosas() []AcaoPerigosa { return append([]AcaoPerigosa(nil), acoesPerigosas...) }

// AcaoPerigosaValida diz se a chave está no catálogo sugerido.
func AcaoPerigosaValida(a string) bool {
	for _, x := range acoesPerigosas {
		if string(x.Acao) == a {
			return true
		}
	}
	return false
}

// ConfigConfirmacao é a linha de acoes_confirmacao de uma ação.
type ConfigConfirmacao struct {
	Metodo    string
	JanelaMin int
}

// Exigencia é o que o iam confere: a ação, o alvo e os argumentos a que a prova precisa estar vinculada.
type Exigencia struct {
	Acao      Acao
	Config    ConfigConfirmacao
	RecursoID uuid.UUID
	ArgsHash  []byte
	Prova     string // o cabeçalho X-Prova-Acesso, ou vazio
}

// Confirmador é quem guarda os desafios (o iam.Service).
type Confirmador interface {
	// ConfigConfirmacao lê as ações com confirmação ligada da empresa do principal do contexto.
	ConfigConfirmacao(ctx context.Context) (map[string]ConfigConfirmacao, error)
	// ConferirConfirmacao aceita a prova (e a consome) ou devolve *ErroConfirmacao com um desafio novo.
	ConferirConfirmacao(ctx context.Context, e Exigencia) error
}

var confirmador atomic.Pointer[Confirmador]

// RegistrarConfirmador liga a confirmação reforçada (a montagem do app chama); nil desliga.
func RegistrarConfirmador(c Confirmador) {
	if c == nil {
		confirmador.Store(nil)
		return
	}
	confirmador.Store(&c)
}

// ErroConfirmacao é o «403 confirmacao_necessaria» do §14.2: a ação existe, a pessoa pode, mas falta a prova. Carrega o desafio que a
// tela resolve em POST /auth/confirmar.
type ErroConfirmacao struct {
	Desafio   uuid.UUID
	Acao      Acao
	Metodos   []string
	ValidadeS int
	Msg       string
}

func (e *ErroConfirmacao) Error() string { return e.Msg }

// CodigoConfirmacaoNecessaria é o tipo do problema (`/problemas/confirmacao-necessaria`) que a tela reconhece.
const CodigoConfirmacaoNecessaria = "confirmacao-necessaria"

// CodigoConfirmacaoHumana é o 403 de quem não é pessoa (chave de API, OAuth): agente não confirma, pede aprovação pelo MCP.
const CodigoConfirmacaoHumana = "confirmacao-humana"

// MsgConfirmacaoHumana é a recusa de uma chave de API ou do OAuth numa rota que exige confirmação de uma pessoa.
const MsgConfirmacaoHumana = "Esta ação exige a confirmação de um usuário e não pode ser executada por chave de API ou agente. Solicite a um usuário que a execute pela tela (no MCP, a ação gera um pedido de aprovação)."

// MotivoSombraConfirmacao é o motivo da divergência da sombra: a configuração nova exigiria confirmação e a compat deixa passar.
const MotivoSombraConfirmacao = "sombra.confirmacao_exigida"

// modoDoPrincipal é o modo do módulo na empresa do principal (o do módulo, senão o «*», senão compat).
func modoDoPrincipal(p authctx.Principal, modulo string) Modo {
	if len(p.AcessoModos) == 0 || forcarCompat.Load() {
		return ModoCompat
	}
	if m := Modo(p.AcessoModos[modulo]); m.Valido() {
		return m
	}
	if m := Modo(p.AcessoModos["*"]); m.Valido() {
		return m
	}
	return ModoCompat
}

// ---- Cache da configuração por empresa ----

type entradaConfig struct {
	versao int64
	m      map[string]ConfigConfirmacao
}

var cacheConfirmacao sync.Map // tenant uuid.UUID → *entradaConfig

// LimparCacheConfirmacao esvazia o cache (testes).
func LimparCacheConfirmacao() { cacheConfirmacao.Clear() }

// configDaEmpresa devolve as ações com confirmação ligada. O cache vale pela versão da política da empresa (o gatilho de acoes_confirmacao a
// sobe a cada mudança): principal montado à mão (versão 0) não usa o cache.
func configDaEmpresa(ctx context.Context, c Confirmador, p authctx.Principal) (map[string]ConfigConfirmacao, error) {
	if p.PoliticaVersao > 0 {
		if v, ok := cacheConfirmacao.Load(p.TenantID); ok {
			if e := v.(*entradaConfig); e.versao == p.PoliticaVersao {
				return e.m, nil
			}
		}
	}
	m, err := c.ConfigConfirmacao(ctx)
	if err != nil {
		return nil, err
	}
	if p.PoliticaVersao > 0 {
		cacheConfirmacao.Store(p.TenantID, &entradaConfig{versao: p.PoliticaVersao, m: m})
	}
	return m, nil
}

// permsDaExpressao separa «a|b», «a&b» e «a|b&c» nas permissões citadas.
func permsDaExpressao(expr string) []string {
	return strings.FieldsFunc(expr, func(r rune) bool { return r == '|' || r == '&' })
}

// aplicavel devolve, da expressão de ações da rota ou da ferramenta, a primeira que a pessoa tem E a empresa protege com o módulo em «ativo».
// As protegidas com o módulo em «sombra» só registram a divergência (a compat aplica), e o resto não é lido. O principal sem nenhuma das
// ações não é perguntado: quem vai ser recusado pela permissão não recebe pedido de código.
func aplicavel(ctx context.Context, p authctx.Principal, expr string, leitura bool) (Acao, ConfigConfirmacao, bool, error) {
	c := confirmador.Load()
	if c == nil || len(p.AcessoModos) == 0 || forcarCompat.Load() {
		return "", ConfigConfirmacao{}, false, nil
	}
	tokens := permsDaExpressao(expr)
	if leitura { // GET/HEAD: só as ações de exportação valem
		var so []string
		for _, t := range tokens {
			if acoesDeLeitura[Acao(t)] {
				so = append(so, t)
			}
		}
		tokens = so
	}
	// o caminho barato: nenhum módulo da expressão fora do compat (a empresa que nunca mexeu nem chega ao banco)
	fora := false
	for _, t := range tokens {
		if modoDoPrincipal(p, ModuloDe(Acao(t))) != ModoCompat {
			fora = true
			break
		}
	}
	if !fora {
		return "", ConfigConfirmacao{}, false, nil
	}
	cfg, err := configDaEmpresa(ctx, *c, p)
	if err != nil {
		return "", ConfigConfirmacao{}, false, err
	}
	if len(cfg) == 0 {
		return "", ConfigConfirmacao{}, false, nil
	}
	comp := compiladaDe(p)
	var achada Acao
	var cfgAchada ConfigConfirmacao
	for _, t := range tokens {
		x, ok := cfg[t]
		if !ok || !comp.Pode(t) {
			continue
		}
		modulo := ModuloDe(Acao(t))
		switch modoDoPrincipal(p, modulo) {
		case ModoSombra:
			registrarDivergencia(p, modulo, Acao(t), true, false, MotivoSombraConfirmacao)
		case ModoAtivo:
			if achada == "" {
				achada, cfgAchada = Acao(t), x
			}
		}
	}
	return achada, cfgAchada, achada != "", nil
}

// PedidoRota é o que o HTTP sabe da requisição para vincular a prova a ela.
type PedidoRota struct {
	Prova     string
	RecursoID uuid.UUID
	// Leitura é a requisição GET/HEAD: só as ações de exportação (acoesDeLeitura) pedem prova; consultar nunca pede.
	Leitura bool
	// ArgsHash é chamado só se a ação pede confirmação (lê o corpo da requisição); nil = sem argumentos.
	ArgsHash func() ([]byte, error)
}

// ConfirmarRota é a porta do HTTP: expr é a ação declarada da rota (MetaAcao). Devolve nil quando nada é exigido (compat, sombra, ação não
// protegida, prova válida), *ErroConfirmacao quando falta a prova, e um apperr.Forbidden para quem não é pessoa.
func ConfirmarRota(ctx context.Context, p authctx.Principal, expr string, r PedidoRota) error {
	acao, cfg, exigida, err := aplicavel(ctx, p, expr, r.Leitura)
	if err != nil || !exigida {
		return err
	}
	if p.Tipo != "usuario" {
		return apperr.ForbiddenCode(CodigoConfirmacaoHumana, MsgConfirmacaoHumana)
	}
	var h []byte
	if r.ArgsHash != nil {
		if h, err = r.ArgsHash(); err != nil {
			return err
		}
	}
	return (*confirmador.Load()).ConferirConfirmacao(ctx, Exigencia{Acao: acao, Config: cfg, RecursoID: r.RecursoID, ArgsHash: h, Prova: r.Prova})
}

// ConfirmacaoDoAgente é a porta do MCP: expr é a permissão do pedido da ferramenta de escrita. Diz se a ação exige confirmação de uma
// pessoa; quem chama transforma o pedido do agente numa aprovação humana (aprovacaomcp), mesmo que a classe da ferramenta liberasse.
// Erro de leitura da configuração recusa por segurança (quem chama devolve o erro ao agente).
func ConfirmacaoDoAgente(ctx context.Context, expr string) (Acao, bool, error) {
	p, ok := authctx.From(ctx)
	if !ok {
		return "", false, nil
	}
	acao, _, exigida, err := aplicavel(ctx, p, expr, false)
	return acao, exigida, err
}
