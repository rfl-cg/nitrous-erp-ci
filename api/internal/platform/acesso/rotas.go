package acesso

import (
	"context"
	"maps"
	"sort"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// MetaAcao é a chave do metadado da operação Huma que declara a ação (ou «a|b», alternativas) que a rota exige.
// O metadado não entra no OpenAPI (huma.Operation.Metadata é interno).
const MetaAcao = "acao"

// MetaConfirmacao diz sob qual ação (ou «a|b») a confirmação reforçada (PERM-19) é pedida quando ela difere da permissão da rota: a
// autorização continua sendo a de MetaAcao. Ex.: bloquear o aparelho de outra pessoa exige «usuarios.sessoes» e confirma também sob
// «config.grupos».
const MetaConfirmacao = "confirmacao"

// Declarar devolve o metadado de uma rota para quem a registra: op.Metadata = acesso.Declarar(op.Metadata, "vendas.vendas.ver").
// É a declaração explícita; rota sem ela recebe, em AplicarMetadados, a ação derivada do perms.Require que o service faz (rotas_acoes.go).
func Declarar(meta map[string]any, acao string) map[string]any {
	if meta == nil {
		meta = map[string]any{}
	}
	meta[MetaAcao] = acao
	return meta
}

// AplicarMetadados completa o metadado de ação de toda operação já registrada: a declaração explícita (Declarar) vence; na falta,
// vale a tabela derivada em rotas_acoes.go. Chamada uma vez, depois que todos os módulos registraram as rotas, para que quem acrescenta
// uma rota não precise mexer num arquivo central. TestAcessoRotasDeclaradas lista as rotas que ficaram sem ação.
func AplicarMetadados(api huma.API) {
	for _, item := range api.OpenAPI().Paths {
		//storage:ok item.Delete é a operação DELETE do huma.PathItem, não o armazenamento
		for _, op := range []*huma.Operation{item.Get, item.Post, item.Put, item.Patch, item.Delete} {
			if op == nil {
				continue
			}
			if operacoesCampo[op.OperationID] {
				op.Metadata = maps.Clone(op.Metadata)
				if op.Metadata == nil {
					op.Metadata = map[string]any{}
				}
				op.Metadata[MetaApp] = "campo"
			}
			if _, ok := op.Metadata[MetaAcao]; ok {
				continue
			}
			if acao, ok := rotasAcoes[op.OperationID]; ok {
				op.Metadata = Declarar(op.Metadata, acao)
			}
		}
	}
}

// AcaoDaRota devolve a ação derivada (tabela gerada) de uma operação.
func AcaoDaRota(operationID string) (string, bool) {
	a, ok := rotasAcoes[operationID]
	return a, ok
}

// IDsDaTabela devolve as operações da tabela gerada, em ordem (para o teste que a confere).
func IDsDaTabela() []string {
	ids := make([]string, 0, len(rotasAcoes))
	for id := range rotasAcoes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

type rotaKey struct{}

// ComRota guarda no contexto a operação em atendimento; o motor a usa para ligar cada decisão à rota (explicação, log e testes).
func ComRota(ctx context.Context, operationID string) context.Context {
	return context.WithValue(ctx, rotaKey{}, operationID)
}

// RotaDe devolve a operação em atendimento, se o contexto veio de uma rota HTTP.
func RotaDe(ctx context.Context) string { s, _ := ctx.Value(rotaKey{}).(string); return s }

// MetaApp marca as operações do Modo vendedor. A lista fechada inclui as operações compartilhadas
// com a web e a sincronização do aparelho. Rotas novas ficam de fora até serem classificadas.
const MetaApp = "app"

var operacoesCampo = map[string]bool{
	"abrir-contagem":               true,
	"adiar-parada-entrega":         true,
	"adicionar-visita-roteiro":     true,
	"apagar-perfil-percentuais":    true,
	"apagar-prospeccao":            true,
	"assinar-presencial-orcamento": true,
	"assinar-presencial-venda":     true,
	"cadastrar-cliente-campo":      true,
	"catalogo-campo":               true,
	"checkout-visita-campo":        true,
	"chegou-parada-entrega":        true,
	"cliente-360":                  true,
	"clientes-campo":               true,
	"clientes-nao-cobertos":        true,
	"comparar-precos-concorrentes": true,
	"concluir-agenda-item":         true,
	"conferir-pedido-campo":        true,
	"contagens-abertas":            true,
	"converter-prospeccao":         true,
	"criar-embalagem-produto":      true,
	"criar-entrega":                true,
	"criar-oportunidade":           true,
	"criar-orcamento":              true,
	"criar-prospeccao":             true,
	"criar-venda":                  true,
	"detalhe-prospeccao":           true,
	"encaminhar-prospeccao":        true,
	"entregar-parada-entrega":      true,
	"entregas-elegiveis":           true,
	"enviar-foto-execucao-pdv":     true,
	"etapas-oportunidade":          true,
	"explicar-meu-acesso":          true,
	"foto-prospeccao":              true,
	"gerar-roteiro-semana-visita":  true,
	"inscrever-em-cadencia":        true,
	"ler-fachada-prospeccao":       true,
	"lista-separacao-entrega":      true,
	"listar-agenda":                true,
	"listar-cadencias":             true,
	"listar-clientes":              true,
	"listar-entregas":              true,
	"listar-formas-pagamento":      true,
	"listar-inscricoes-cadencia":   true,
	"listar-oportunidades":         true,
	"listar-orcamentos":            true,
	"listar-perfis-percentuais":    true,
	"listar-prospeccoes":           true,
	"listar-vendas":                true,
	"mapa-prospeccao":              true,
	"me":                           true,
	"metas-ranking-campo":          true,
	"minhas-leituras-contagem":     true,
	"miniatura-foto-campo":         true,
	"motivos-perda-oportunidade":   true,
	"mover-oportunidade":           true,
	"nao-entregue-parada-entrega":  true,
	"obter-clientes":               true,
	"obter-entrega":                true,
	"obter-meu-acesso":             true,
	"obter-orcamento":              true,
	"positivacao-cobertura":        true,
	"produto-para-contar":          true,
	"prospeccoes-proximas":         true,
	"registrar-leitura-contagem":   true,
	"registrar-visita-campo":       true,
	"regras-campo":                 true,
	"reordenar-entrega":            true,
	"reordenar-rota-visita":        true,
	"resumo-oportunidades":         true,
	"rota-do-campo":                true,
	"sair-entrega":                 true,
	"salvar-execucao-pdv":          true,
	"salvar-oportunidade":          true,
	"salvar-perfil-percentuais":    true,
	"separar-entrega":              true,
	"simular-conta-item":           true,
	"situacao-prospeccao":          true,
	"sugestao-pedido-cliente":      true,
	"sugestoes-visita":             true,
	"trocar-minha-senha":           true,
	"vendedores-prospeccao":        true,
	"visita-ditada-campo":          true,
}

// AcaoCampo consulta a mesma lista no simulador.
func AcaoCampo(acao string) bool {
	for id := range operacoesCampo {
		for _, a := range strings.Split(rotasAcoes[id], "|") {
			if a == acao {
				return true
			}
		}
	}
	return false
}
