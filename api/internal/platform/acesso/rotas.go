package acesso

import (
	"context"
	"sort"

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
