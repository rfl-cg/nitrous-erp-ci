package notificacoes

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
)

type listarIn struct {
	Categoria   string `query:"categoria" enum:"fiscal,estoque,financeiro,compras,vendas,sistema,agenda,comunicados," doc:"Vazio: todas"`
	Importancia string `query:"importancia" enum:"critica,atencao,info,"`
	LojaID      string `query:"loja_id" format:"uuid" doc:"Vazio: todas as lojas a que você tem acesso"`
	Lida        string `query:"lida" enum:"sim,nao," doc:"Vazio: todas"`
	Busca       string `query:"busca" doc:"Procura no título e no texto"`
	De          string `query:"de" doc:"AAAA-MM-DD. A partir deste dia (Brasília)"`
	Ate         string `query:"ate" doc:"AAAA-MM-DD. Até este dia, inclusive"`
	Ordem       string `query:"ordem" enum:"nao_lidas_primeiro,recentes," default:"nao_lidas_primeiro"`
	Page        int    `query:"page" default:"1" minimum:"1"`
	PerPage     int    `query:"per_page" default:"25" minimum:"1" maximum:"200"`
}

// NaoLidas é a resposta do selo do sino.
type NaoLidasOut struct {
	NaoLidas int `json:"nao_lidas" doc:"Até 100 (a tela mostra 99+ acima de 99)"`
}

type MarcarTodasIn struct {
	IDs []uuid.UUID `json:"ids,omitempty" required:"false" maxItems:"200" doc:"Apenas estes avisos. Vazio: todos os não lidos"`
}

type MarcadasOut struct {
	Marcadas int `json:"marcadas"`
}

type PreferenciasIn struct {
	Avisos []NotificacaoPreferenciaIn `json:"avisos" maxItems:"200"`
}

type PreferenciasOut struct {
	Avisos []NotificacaoPreferencia `json:"avisos"`
}

func (s *Service) Register(api huma.API) {
	tag := []string{"Notificações"}
	huma.Register(api, huma.Operation{OperationID: "listar-pessoas-mencionaveis", Method: "GET", Path: "/anotacoes/mencionaveis", Summary: "Listar quem pode ser citado com @ nas anotações de uma venda, orçamento ou conta",
		Description: "Apenas quem pode abrir o registro (permissão, loja e escopo), exceto o solicitante.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			Entidade string `query:"entidade" enum:"pedido,lancamento" required:"true" doc:"pedido: venda ou orçamento; lancamento: conta a pagar ou a receber"`
			ID       string `query:"id" format:"uuid" required:"true"`
		}) (*struct{ Body []PessoaMencionavel }, error) {
			id, err := uuid.Parse(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, apperr.Invalid(map[string]string{"id": "Informe um id válido."}))
			}
			out, err := s.PessoasMencionaveis(ctx, in.Entidade, id)
			return &struct{ Body []PessoaMencionavel }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-notificacoes", Method: "GET", Path: "/notificacoes", Summary: "Listar os avisos do sino do usuário conectado",
		Description: "Apenas o que as permissões e lojas do usuário liberam, mantido por 90 dias. Não lidos primeiro (ordem=recentes para a ordem cronológica).", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *listarIn) (*struct{ Body NotificacaoPagina }, error) {
			out, err := s.Listar(ctx, NotificacaoFiltro{Categoria: in.Categoria, Importancia: in.Importancia, LojaID: in.LojaID, Lida: in.Lida, Busca: in.Busca,
				De: in.De, Ate: in.Ate, Ordem: in.Ordem, Page: in.Page, PerPage: in.PerPage})
			return &struct{ Body NotificacaoPagina }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "contar-notificacoes-nao-lidas", Method: "GET", Path: "/notificacoes/nao-lidas", Summary: "Contar os avisos não lidos (o selo do sino)",
		Description: "Consulta leve; a tela repete a cada 60 s e ao voltar para a aba.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body NaoLidasOut }, error) {
			n, err := s.NaoLidas(ctx)
			return &struct{ Body NaoLidasOut }{NaoLidasOut{n}}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "marcar-notificacoes-lidas", Method: "POST", Path: "/notificacoes/lidas", Summary: "Marcar como lidos todos os avisos não lidos (ou apenas os informados)", Tags: tag, Security: httpapi.Bearer, Metadata: map[string]any{httpapi.MetaSemGuardaPlano: true}},
		func(ctx context.Context, in *struct{ Body MarcarTodasIn }) (*struct{ Body MarcadasOut }, error) {
			n, err := s.MarcarTodas(ctx, in.Body.IDs)
			return &struct{ Body MarcadasOut }{MarcadasOut{n}}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "marcar-notificacao-lida", Method: "POST", Path: "/notificacoes/{id}/lida", Summary: "Marcar um aviso como lido", Tags: tag, Security: httpapi.Bearer, Metadata: map[string]any{httpapi.MetaSemGuardaPlano: true}, DefaultStatus: 204},
		func(ctx context.Context, in *struct {
			ID uuid.UUID `path:"id"`
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.MarcarLida(ctx, in.ID))
		})
	huma.Register(api, huma.Operation{OperationID: "ler-preferencias-notificacoes", Method: "GET", Path: "/notificacoes/preferencias", Summary: "Ler as preferências de avisos do usuário conectado",
		Description: "Apenas os tipos de aviso que a permissão do usuário libera. Padrão: tudo ativado; os críticos não podem ser desativados.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PreferenciasOut }, error) {
			out, err := s.Preferencias(ctx)
			return &struct{ Body PreferenciasOut }{PreferenciasOut{out}}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-preferencias-notificacoes", Method: "PUT", Path: "/notificacoes/preferencias", Summary: "Salvar as preferências de avisos", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body PreferenciasIn }) (*struct{ Body PreferenciasOut }, error) {
			out, err := s.SalvarPreferencias(ctx, in.Body.Avisos)
			return &struct{ Body PreferenciasOut }{PreferenciasOut{out}}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "restaurar-preferencias-notificacoes", Method: "DELETE", Path: "/notificacoes/preferencias", Summary: "Restaurar o padrão das preferências de avisos", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PreferenciasOut }, error) {
			out, err := s.RestaurarPreferencias(ctx)
			return &struct{ Body PreferenciasOut }{PreferenciasOut{out}}, httpapi.Err(ctx, err)
		})
}

// RegisterPush (LX-12): consentimento do Web Push por aparelho e por categoria.
func (s *Service) RegisterPush(api huma.API) {
	tag := []string{"Notificações"}
	huma.Register(api, huma.Operation{OperationID: "ler-push-notificacoes", Method: "GET", Path: "/notificacoes/push", Summary: "Ler o estado do push (chave, categorias e aparelhos do usuário conectado)",
		Description: "Com `ativo` falso o servidor não tem chaves VAPID e nenhum push é enviado.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PushEstado }, error) {
			out, err := s.Push(ctx)
			return &struct{ Body PushEstado }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "assinar-push-notificacoes", Method: "PUT", Path: "/notificacoes/push/aparelho", Summary: "Dar ou ajustar o consentimento de push deste aparelho",
		Description: "Cadastra o aparelho (a PushSubscription do navegador) com as categorias aceitas. O mesmo endereço atualiza a escolha.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body PushAssinarIn }) (*struct{ Body PushAparelho }, error) {
			out, err := s.AssinarPush(ctx, in.Body)
			return &struct{ Body PushAparelho }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "cancelar-push-notificacoes", Method: "DELETE", Path: "/notificacoes/push/aparelho", Summary: "Remover um aparelho do push (por id ou por endereço)",
		Description: "Informe `id` (tela de preferências) ou `endpoint` (ao sair da conta). Idempotente.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204},
		func(ctx context.Context, in *struct {
			ID       string `query:"id" format:"uuid"`
			Endpoint string `query:"endpoint" maxLength:"2000"`
		}) (*struct{}, error) {
			id, _ := uuid.Parse(in.ID)
			return nil, httpapi.Err(ctx, s.CancelarPush(ctx, id, in.Endpoint))
		})
}
