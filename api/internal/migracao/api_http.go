package migracao

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

// ---------- Histórico importado (só leitura) ----------

type HistoricoGC struct {
	ID           uuid.UUID  `json:"id"`
	Tipo         string     `json:"tipo" enum:"venda,orcamento,compra,nfe,nfce,nfse,nfe_entrada,recebimento,pagamento,receber_aberto,pagar_aberto"`
	ExternoID    string     `json:"externo_id" doc:"id no GestãoClick"`
	LojaID       *uuid.UUID `json:"loja_id"`
	LojaNome     string     `json:"loja_nome"`
	PessoaID     *uuid.UUID `json:"pessoa_id" doc:"A pessoa do Nitrous, se o cadastro foi migrado"`
	PessoaNome   string     `json:"pessoa_nome"`
	Numero       string     `json:"numero"`
	Data         *string    `json:"data" doc:"AAAA-MM-DD"`
	ValorTotal   string     `json:"valor_total"`
	Situacao     string     `json:"situacao"`
	Chave        string     `json:"chave" doc:"Chave de acesso (notas)"`
	Descricao    string     `json:"descricao"`
	NotaID       *uuid.UUID `json:"nota_id" doc:"Nota emitida com a mesma chave já importada no Fiscal (o XML)"`
	NotaCompraID *uuid.UUID `json:"nota_compra_id" doc:"Nota de compra com a mesma chave já importada no Fiscal (o XML)"`
}

type FiltroHistoricoGC struct {
	httpapi.ListParams
	Tipo     string `query:"tipo" enum:"venda,orcamento,compra,nfe,nfce,nfse,nfe_entrada,recebimento,pagamento,receber_aberto,pagar_aberto," doc:"Vazio: todos"`
	PessoaID string `query:"pessoa_id" format:"uuid" doc:"Apenas os documentos desta pessoa"`
	De       string `query:"de" doc:"AAAA-MM-DD"`
	Ate      string `query:"ate" doc:"AAAA-MM-DD"`
}

// ---------- Rotas ----------

type ConexaoGCOut struct{ Body ConexaoGC }
type ExecucaoGCOut struct{ Body ExecucaoGC }

func (s *Service) RegisterAPI(api huma.API) {
	sec := httpapi.Bearer
	tag := []string{"Migração do GestãoClick"}
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/migracao-gestaoclick/api" + path, Summary: summary, Tags: tag, Security: sec}
	}
	huma.Register(api, op("obter-conexao-gestaoclick", http.MethodGet, "/conexao", "Ver a conexão com a API do GestãoClick (os tokens nunca são devolvidos)"),
		func(ctx context.Context, _ *httpapi.Empty) (*ConexaoGCOut, error) {
			c, err := s.ObterConexaoGC(ctx)
			return &ConexaoGCOut{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("salvar-conexao-gestaoclick", http.MethodPut, "/conexao", "Salvar os tokens da API do GestãoClick (cifrados; substituem os anteriores)"),
		func(ctx context.Context, in *struct{ Body ConexaoGCInput }) (*ConexaoGCOut, error) {
			c, err := s.SalvarConexaoGC(ctx, in.Body)
			return &ConexaoGCOut{c}, httpapi.Err(ctx, err)
		})
	o := op("remover-conexao-gestaoclick", http.MethodDelete, "/conexao", "Excluir os tokens armazenados (os dados migrados são mantidos)")
	o.DefaultStatus = 204
	huma.Register(api, o, func(ctx context.Context, _ *httpapi.Empty) (*struct{}, error) {
		return nil, httpapi.Err(ctx, s.RemoverConexaoGC(ctx))
	})
	huma.Register(api, op("testar-conexao-gestaoclick", http.MethodPost, "/conexao/testar", "Testar a conexão: lê as lojas que os tokens acessam no GestãoClick"),
		func(ctx context.Context, _ *httpapi.Empty) (*ConexaoGCOut, error) {
			c, err := s.TestarConexaoGC(ctx)
			return &ConexaoGCOut{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("salvar-mapa-lojas-gestaoclick", http.MethodPut, "/conexao/lojas", "Vincular cada loja do GestãoClick a uma loja do Nitrous"),
		func(ctx context.Context, in *struct{ Body MapaLojasInput }) (*ConexaoGCOut, error) {
			c, err := s.SalvarMapaLojasGC(ctx, in.Body)
			return &ConexaoGCOut{c}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("recursos-migracao-gestaoclick", http.MethodGet, "/recursos", "Recursos disponíveis para migração pela API, na ordem de execução"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []RecursoGC }, error) {
			if err := perms.Require(ctx, "migracao.executar"); err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &struct{ Body []RecursoGC }{s.RecursosGC()}, nil
		})
	huma.Register(api, op("contagens-migracao-gestaoclick-api", http.MethodGet, "/contagens", "Quantidade de cada recurso no GestãoClick (somente leitura; lojas vinculadas)"),
		func(ctx context.Context, in *struct {
			Recursos   []string `query:"recursos" maxItems:"500" doc:"Chaves dos recursos; vazio: todos"`
			SoEditados bool     `query:"so_editados" doc:"Em vez de contar no GestãoClick, conta o que já foi migrado e está alterado ou excluído aqui"`
		}) (*struct{ Body TotaisGC }, error) {
			contar := s.ContarGC
			if in.SoEditados {
				contar = s.ContarEditadosGC
			}
			t, err := contar(ctx, in.Recursos)
			return &struct{ Body TotaisGC }{t}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("previa-migracao-gestaoclick-api", http.MethodPost, "/previa", "Prévia: conta o que há no GestãoClick e confere a primeira página de cada recurso, sem gravar nada"),
		func(ctx context.Context, in *struct{ Body ExecucaoGCInput }) (*struct{ Body PreviaGC }, error) {
			p, err := s.PreviaGC(ctx, in.Body)
			return &struct{ Body PreviaGC }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("ver-previa-migracao-gestaoclick-api", http.MethodGet, "/previa", "A última prévia: andamento enquanto lê o GestãoClick, resultado quando termina"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PreviaGC }, error) {
			p, err := s.ObterPreviaGC(ctx, uuid.Nil)
			return &struct{ Body PreviaGC }{p}, httpapi.Err(ctx, err)
		})
	o = op("iniciar-migracao-gestaoclick-api", http.MethodPost, "/execucoes", "Iniciar a migração em segundo plano (uma por vez na empresa)")
	o.DefaultStatus = 202
	huma.Register(api, o, func(ctx context.Context, in *struct{ Body ExecucaoGCInput }) (*ExecucaoGCOut, error) {
		x, err := s.IniciarExecucaoGC(ctx, in.Body)
		return &ExecucaoGCOut{x}, httpapi.Err(ctx, err)
	})
	huma.Register(api, op("listar-migracoes-gestaoclick-api", http.MethodGet, "/execucoes", "Últimas migrações pela API"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []ExecucaoGC }, error) {
			l, err := s.ListarExecucoesGC(ctx)
			return &struct{ Body []ExecucaoGC }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("obter-migracao-gestaoclick-api", http.MethodGet, "/execucoes/{id}", "Ver o andamento de uma migração"),
		func(ctx context.Context, in *httpapi.IDPath) (*ExecucaoGCOut, error) {
			x, err := s.ObterExecucaoGC(ctx, uuid.MustParse(in.ID))
			return &ExecucaoGCOut{x}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("cancelar-migracao-gestaoclick-api", http.MethodPost, "/execucoes/{id}/cancelar", "Cancelar: a página em andamento termina e a migração para"),
		func(ctx context.Context, in *httpapi.IDPath) (*ExecucaoGCOut, error) {
			x, err := s.CancelarExecucaoGC(ctx, uuid.MustParse(in.ID))
			return &ExecucaoGCOut{x}, httpapi.Err(ctx, err)
		})
	o = op("retomar-migracao-gestaoclick-api", http.MethodPost, "/execucoes/{id}/retomar", "Retomar uma migração interrompida da página em que parou")
	o.DefaultStatus = 202
	huma.Register(api, o, func(ctx context.Context, in *httpapi.IDPath) (*ExecucaoGCOut, error) {
		x, err := s.RetomarExecucaoGC(ctx, uuid.MustParse(in.ID))
		return &ExecucaoGCOut{x}, httpapi.Err(ctx, err)
	})
	huma.Register(api, op("relatorio-migracao-gestaoclick-api", http.MethodGet, "/execucoes/{id}/relatorio", "Baixar o relatório de erros da migração (CSV)"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.FileOutput, error) {
			b, nome, err := s.RelatorioExecucaoGC(ctx, uuid.MustParse(in.ID))
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &httpapi.FileOutput{ContentType: "text/csv; charset=utf-8",
				ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}, nil
		})
	s.registrarConferencia(api, op)
	s.registrarDesfazer(api, op)
	huma.Register(api, op("listar-historico-gestaoclick", http.MethodGet, "/historico", "Histórico importado do GestãoClick (vendas, orçamentos, compras, notas e financeiro quitado), somente para consulta"),
		func(ctx context.Context, in *FiltroHistoricoGC) (*httpapi.PageOutput[HistoricoGC], error) {
			p, err := s.ListarHistoricoGC(ctx, *in)
			return &httpapi.PageOutput[HistoricoGC]{Body: p}, httpapi.Err(ctx, err)
		})
}

type DesfazimentoGCOut struct{ Body DesfazimentoGC }

// registrarDesfazer são as rotas de «Desfazer a importação».
func (s *Service) registrarDesfazer(api huma.API, op func(id, method, path, summary string) huma.Operation) {
	huma.Register(api, op("previa-desfazer-migracao-gestaoclick", http.MethodGet, "/desfazer/previa", "Prévia de «Desfazer a importação» de estoque ou contas numa loja: quantos registros serão desfeitos, quantos não e por quê, sem gravar nada"),
		func(ctx context.Context, in *struct {
			Recurso string `query:"recurso" enum:"estoque,contas_receber,contas_pagar" required:"true"`
			LojaID  string `query:"loja_id" format:"uuid" required:"true"`
		}) (*struct{ Body DesfazerPrevia }, error) {
			p, err := s.PreviaDesfazer(ctx, DesfazerAlvo{Recurso: in.Recurso, LojaID: uuid.MustParse(in.LojaID)})
			return &struct{ Body DesfazerPrevia }{p}, httpapi.Err(ctx, err)
		})
	o := op("desfazer-migracao-gestaoclick", http.MethodPost, "/desfazer", "Desfazer a importação de estoque ou contas numa loja, em segundo plano (confirmação pelo nome da loja e motivo)")
	o.DefaultStatus = 202
	huma.Register(api, o, func(ctx context.Context, in *struct{ Body DesfazerInput }) (*DesfazimentoGCOut, error) {
		x, err := s.IniciarDesfazer(ctx, in.Body)
		return &DesfazimentoGCOut{x}, httpapi.Err(ctx, err)
	})
	huma.Register(api, op("listar-desfazimentos-migracao-gestaoclick", http.MethodGet, "/desfazimentos", "Últimas operações de «Desfazer a importação»"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []DesfazimentoGC }, error) {
			l, err := s.ListarDesfazimentos(ctx)
			return &struct{ Body []DesfazimentoGC }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("obter-desfazimento-migracao-gestaoclick", http.MethodGet, "/desfazimentos/{id}", "Ver o andamento de «Desfazer a importação» e o que não foi desfeito"),
		func(ctx context.Context, in *httpapi.IDPath) (*DesfazimentoGCOut, error) {
			x, err := s.ObterDesfazimento(ctx, uuid.MustParse(in.ID))
			return &DesfazimentoGCOut{x}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("cancelar-desfazimento-migracao-gestaoclick", http.MethodPost, "/desfazimentos/{id}/cancelar", "Cancelar: o bloco em andamento termina e a operação para"),
		func(ctx context.Context, in *httpapi.IDPath) (*DesfazimentoGCOut, error) {
			x, err := s.CancelarDesfazimento(ctx, uuid.MustParse(in.ID))
			return &DesfazimentoGCOut{x}, httpapi.Err(ctx, err)
		})
	o = op("retomar-desfazimento-migracao-gestaoclick", http.MethodPost, "/desfazimentos/{id}/retomar", "Retomar «Desfazer a importação» interrompido")
	o.DefaultStatus = 202
	huma.Register(api, o, func(ctx context.Context, in *httpapi.IDPath) (*DesfazimentoGCOut, error) {
		x, err := s.RetomarDesfazimento(ctx, uuid.MustParse(in.ID))
		return &DesfazimentoGCOut{x}, httpapi.Err(ctx, err)
	})
}
