package preferencias

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

type chaveIn struct {
	Chave string `path:"chave" enum:"dock,visao_pedidos,visao_entregas,implantacao,tamanho_tela,aviso_notificacao,visoes_padrao" doc:"Preferência de tela (lista fechada)"`
}

// Register publica as rotas da pessoa logada. Ficam fora de /auth/ de propósito: lá o cliente web não renova a sessão
// vencida sozinho (401 sem nova tentativa), e a preferência do dock é gravada a qualquer momento do uso.
func (s *Service) Register(api huma.API) {
	tag := []string{"Preferências"}
	huma.Register(api, huma.Operation{OperationID: "ler-minhas-preferencias-ui", Method: "GET", Path: "/eu/preferencias", Summary: "Ler as preferências de tela do usuário conectado",
		Description: "Salvas na conta: valem em todos os aparelhos. Chave ausente = o padrão da tela.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PreferenciasUI }, error) {
			out, err := s.Listar(ctx)
			return &struct{ Body PreferenciasUI }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-minha-preferencia-ui", Method: "PUT", Path: "/eu/preferencias/{chave}", Summary: "Salvar uma preferência de tela",
		Description: "O corpo é o valor da chave. dock: {\"modo\": \"fixo|sempre_embaixo|esconde\", \"posicao\": \"esquerda|embaixo|direita\", \"rotulos\": \"nomes|icones\" (opcional)}. visao_pedidos: {\"vendas\": \"lista|quadro\", \"orcamentos\": \"lista|quadro\"}. visao_entregas: {\"visao\": \"lista|quadro\"}. implantacao: {\"oculta\": true|false}. tamanho_tela: {\"percentual\": 90|100|110|125|150|175}. aviso_notificacao: {\"ativo\": true|false}. visoes_padrao: {\"telas\": {\"<lista>\": \"<id da visão>\"}}. Devolve todas as preferências.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			Chave string `path:"chave" enum:"dock,visao_pedidos,visao_entregas,implantacao,tamanho_tela,aviso_notificacao,visoes_padrao" doc:"Preferência de tela (lista fechada)"`
			Body  map[string]any
		}) (*struct{ Body PreferenciasUI }, error) {
			out, err := s.Salvar(ctx, in.Chave, in.Body)
			return &struct{ Body PreferenciasUI }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "restaurar-minha-preferencia-ui", Method: "DELETE", Path: "/eu/preferencias/{chave}", Summary: "Voltar uma preferência de tela ao padrão",
		Description: "Devolve todas as preferências.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *chaveIn) (*struct{ Body PreferenciasUI }, error) {
			out, err := s.Restaurar(ctx, in.Chave)
			return &struct{ Body PreferenciasUI }{out}, httpapi.Err(ctx, err)
		})
	s.registrarVisoes(api)
}
