package canais

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
)

type repassesIn struct {
	ContaID uuid.UUID `query:"conta_id" doc:"Só os repasses desta conta"`
	Estado  string    `query:"estado" enum:"previsto,recebido,divergente,conciliado,a_conciliar" doc:"Visão da lista (a_conciliar = liberado e ainda sem conciliação)"`
	Busca   string    `query:"busca" maxLength:"100" doc:"Número do pedido, do pacote ou apelido do comprador"`
	De      string    `query:"de" pattern:"^\\d{4}-\\d{2}-\\d{2}$" doc:"Pedidos criados a partir desta data (AAAA-MM-DD)"`
	Ate     string    `query:"ate" pattern:"^\\d{4}-\\d{2}-\\d{2}$" doc:"Pedidos criados até esta data (AAAA-MM-DD)"`
	Page    int       `query:"page" default:"1" minimum:"1"`
	PerPage int       `query:"per_page" default:"25" minimum:"1" maximum:"200"`
}

type liberacoesIn struct {
	RawBody huma.MultipartFormFiles[struct {
		ContaBancariaID string        `form:"conta_bancaria_id" required:"true" format:"uuid" doc:"Conta bancária que recebe os repasses (a do Mercado Pago)"`
		Arquivo         huma.FormFile `form:"arquivo" required:"true" doc:"Relatório de liberações do Mercado Pago (CSV) de até 5 MB"`
	}]
}

type atualizarRepassesIn struct {
	ContaID uuid.UUID `json:"conta_id" doc:"Conta da qual refazer a consulta de tarifas e liberações"`
}

type atualizarRepassesOut struct {
	Consultados int `json:"consultados" doc:"Pedidos consultados no canal"`
}

// registrarRepasses expõe as tarifas e os repasses dos canais (CV-11).
func (s *Service) registrarRepasses(api huma.API) {
	tag := []string{"Canais de venda"}
	huma.Register(api, huma.Operation{OperationID: "listar-repasses-canais", Method: http.MethodGet, Path: "/canais/repasses", Summary: "Listar as tarifas e os repasses dos pedidos dos canais",
		Description: "Um repasse por pedido: o líquido previsto, o que o canal liberou, a diferença e se já foi conciliado. Filtros: conta, estado, busca e período. Requer canais.repasses.ver.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *repassesIn) (*struct{ Body PaginaRepasses }, error) {
			out, err := s.ListarRepasses(ctx, FiltroRepasses{ContaID: in.ContaID, Estado: in.Estado, Busca: in.Busca, De: in.De, Ate: in.Ate, Page: in.Page, PerPage: in.PerPage})
			return &struct{ Body PaginaRepasses }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "resumo-repasses-canais", Method: http.MethodGet, Path: "/canais/repasses/resumo", Summary: "Somar as tarifas e o estado dos repasses",
		Description: "Comissão, tarifa fixa e frete do vendedor do período, quanto falta liberar, quanto foi recebido, as diferenças e quanto está a conciliar. Requer canais.repasses.ver.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ContaID uuid.UUID `query:"conta_id"`
			De      string    `query:"de" pattern:"^\\d{4}-\\d{2}-\\d{2}$"`
			Ate     string    `query:"ate" pattern:"^\\d{4}-\\d{2}-\\d{2}$"`
		}) (*struct{ Body ResumoRepasses }, error) {
			out, err := s.ResumoRepasses(ctx, FiltroRepasses{ContaID: in.ContaID, De: in.De, Ate: in.Ate})
			return &struct{ Body ResumoRepasses }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-repasse-canal", Method: http.MethodGet, Path: "/canais/repasses/{id}", Summary: "Ver um repasse",
		Tags: tag, Security: httpapi.Bearer, Description: "Requer canais.repasses.ver."},
		func(ctx context.Context, in *idPath) (*struct{ Body RepasseCanal }, error) {
			out, err := s.ObterRepasse(ctx, in.ID)
			return &struct{ Body RepasseCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "conciliar-repasse-canal", Method: http.MethodPost, Path: "/canais/repasses/{id}/conciliar", Summary: "Conciliar o repasse com o extrato",
		Description: "Dá a baixa da conta a receber da venda com o valor cheio e leva a diferença para a tarifa da baixa (plano de contas da conta do canal), casando com a linha de crédito do extrato. Desfazer na Conciliação estorna tudo. Requer canais.repasses.conciliar e financeiro.baixar.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body ConciliarRepasseIn
		}) (*struct{ Body RepasseCanal }, error) {
			out, err := s.ConciliarRepasse(ctx, in.ID, in.Body)
			return &struct{ Body RepasseCanal }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "atualizar-repasses-canais", Method: http.MethodPost, Path: "/canais/repasses/atualizar", Summary: "Consultar no canal as tarifas e liberações pendentes",
		Description: "Para canais que informam o detalhe de pagamento (Shopee): refaz a consulta dos pedidos ainda sem liberação (40 por vez). No Mercado Livre, use a importação do relatório de liberações. Requer canais.repasses.conciliar.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body atualizarRepassesIn }) (*struct{ Body atualizarRepassesOut }, error) {
			n, err := s.AtualizarRepasses(ctx, in.Body.ContaID)
			return &struct{ Body atualizarRepassesOut }{atualizarRepassesOut{Consultados: n}}, httpapi.Err(ctx, err)
		})
	importar := huma.Operation{OperationID: "importar-liberacoes-canais", Method: http.MethodPost, Path: "/canais/repasses/liberacoes", Summary: "Importar o relatório de liberações do Mercado Pago",
		Description: "Recebe a planilha CSV do relatório de liberações (o Mercado Livre paga pelo Mercado Pago). As linhas entram no extrato da conta bancária escolhida (a Conciliação) e cada liberação é ligada ao repasse do pedido pelo id do pagamento ou pelo número do pedido. Reenviar o mesmo arquivo não duplica nada. Requer canais.repasses.conciliar e as permissões de importar extrato.",
		Tags:        tag, Security: httpapi.Bearer, DefaultStatus: http.StatusCreated, MaxBodyBytes: maxRelatorioBytes + 1<<20}
	huma.Register(api, importar, func(ctx context.Context, in *liberacoesIn) (*struct{ Body RelatorioLiberacoes }, error) {
		d := in.RawBody.Data()
		conta, err := uuid.Parse(d.ContaBancariaID)
		if err != nil {
			d.Arquivo.Close()
			return nil, httpapi.Err(ctx, apperr.Invalid(map[string]string{"conta_bancaria_id": "Escolha a conta bancária."}))
		}
		b, err := httpapi.LerUpload(d.Arquivo, maxRelatorioBytes)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		out, err := s.ImportarLiberacoes(ctx, ImportarLiberacoesIn{ContaBancariaID: conta, Nome: d.Arquivo.Filename, Conteudo: b})
		return &struct{ Body RelatorioLiberacoes }{out}, httpapi.Err(ctx, err)
	})
	huma.Register(api, huma.Operation{OperationID: "obter-config-tarifas-canal", Method: http.MethodGet, Path: "/canais/contas/{id}/config-tarifas", Summary: "Ver a conta do plano das tarifas e a conta bancária dos repasses",
		Tags: tag, Security: httpapi.Bearer, Description: "Requer canais.ver."},
		func(ctx context.Context, in *idPath) (*struct{ Body ConfigTarifas }, error) {
			out, err := s.ObterConfigTarifas(ctx, in.ID)
			return &struct{ Body ConfigTarifas }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-config-tarifas-canal", Method: http.MethodPut, Path: "/canais/contas/{id}/config-tarifas", Summary: "Salvar a conta do plano das tarifas e a conta bancária dos repasses",
		Description: "Vazio volta ao padrão («Comissões de marketplace», se existir, ou a categoria padrão da DRE). Requer canais.configurar.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body ConfigTarifas
		}) (*struct{ Body ConfigTarifas }, error) {
			out, err := s.SalvarConfigTarifas(ctx, in.ID, in.Body)
			return &struct{ Body ConfigTarifas }{out}, httpapi.Err(ctx, err)
		})
}
