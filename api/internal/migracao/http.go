package migracao

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type UploadMigracaoIn struct {
	Tipo             string `query:"tipo" enum:"pessoas,itens,saldos,contas" doc:"Conteúdo da planilha"`
	Papel            string `query:"papel" enum:"cliente,fornecedor,transportadora," doc:"Pessoas: clientes, fornecedores ou transportadoras"`
	TipoItem         string `query:"tipo_item" enum:"produto,servico," doc:"Itens: produtos ou serviços"`
	LojaID           string `query:"loja_id" format:"uuid" doc:"Saldos: a loja que recebe o estoque (vazio: a loja ativa)"`
	TipoConta        string `query:"tipo_conta" enum:"receber,pagar," doc:"Contas: a receber ou a pagar"`
	ContaBancariaID  string `query:"conta_bancaria_id" format:"uuid"`
	FormaPagamentoID string `query:"forma_pagamento_id" format:"uuid"`
	PlanoContaID     string `query:"plano_conta_id" format:"uuid"`
	RawBody          huma.MultipartFormFiles[struct {
		Arquivo huma.FormFile `form:"arquivo" required:"true"`
	}]
}

// uuidPtr não devolve erro de propósito: os campos têm format:"uuid" e o Huma recusa o
// malformado antes de chegar aqui, então só o vazio vira nil. No MCP, o mesmo campo
// passa por mcpserver.uidPonteiro, que recusa o malformado (DUP-97).
func uuidPtr(s string) *uuid.UUID {
	if id, err := uuid.Parse(s); err == nil {
		return &id
	}
	return nil
}

func (in UploadMigracaoIn) parametros() ParametrosMigracao {
	return ParametrosMigracao{Papel: in.Papel, TipoItem: in.TipoItem, LojaID: uuidPtr(in.LojaID), TipoConta: in.TipoConta, ContaBancariaID: uuidPtr(in.ContaBancariaID),
		FormaPagamentoID: uuidPtr(in.FormaPagamentoID), PlanoContaID: uuidPtr(in.PlanoContaID)}
}

type PreviaMigracaoIn struct {
	Mapeamento map[string]string   `json:"mapeamento,omitempty" required:"false" doc:"coluna da planilha → campo do Nitrous. Vazio: o que está salvo no lote"`
	Parametros *ParametrosMigracao `json:"parametros,omitempty" required:"false" doc:"Escolhas do lote. Vazio: as salvas no lote"`
}

func (s *Service) Register(api huma.API) {
	s.RegisterAPI(api) // I-21: migração pela API oficial do GestãoClick
	sec := httpapi.Bearer
	tag := []string{"Migração do GestãoClick"}
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/migracao-gestaoclick" + path, Summary: summary, Tags: tag, Security: sec}
	}
	huma.Register(api, op("listar-lotes-migracao", http.MethodGet, "/lotes", "Últimos lotes da migração"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []LoteMigracao }, error) {
			l, err := s.Listar(ctx)
			return &struct{ Body []LoteMigracao }{l}, httpapi.Err(ctx, err)
		})
	o := op("enviar-lote-migracao", http.MethodPost, "/lotes", "Enviar a planilha (passo 1): lê o arquivo e sugere o mapeamento das colunas. Não salva nos cadastros.")
	o.DefaultStatus = 201
	o.MaxBodyBytes = maxBytes + 1<<20 // o Huma não limita o multipart por padrão
	huma.Register(api, o, func(ctx context.Context, in *UploadMigracaoIn) (*struct{ Body LoteMigracao }, error) {
		f := in.RawBody.Data().Arquivo
		b, err := httpapi.LerUpload(f, maxBytes)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		l, err := s.Iniciar(ctx, Tipo(in.Tipo), f.Filename, b, in.parametros())
		return &struct{ Body LoteMigracao }{l}, httpapi.Err(ctx, err)
	})
	huma.Register(api, op("obter-lote-migracao", http.MethodGet, "/lotes/{id}", "Ver o lote"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body LoteMigracao }, error) {
			l, err := s.Obter(ctx, uuid.MustParse(in.ID))
			return &struct{ Body LoteMigracao }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("previa-lote-migracao", http.MethodPost, "/lotes/{id}/previa", "Prévia (passo 2): quantas linhas serão incluídas, quantas atualizadas e quais têm erro. Não salva nos cadastros."),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body PreviaMigracaoIn
		}) (*struct{ Body PreviaMigracao }, error) {
			p, err := s.Previa(ctx, uuid.MustParse(in.ID), in.Body.Mapeamento, in.Body.Parametros)
			return &struct{ Body PreviaMigracao }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("confirmar-lote-migracao", http.MethodPost, "/lotes/{id}/confirmar", "Importar (passo 3): grava o lote em blocos, com o progresso registrado"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body LoteMigracao }, error) {
			l, err := s.Confirmar(ctx, uuid.MustParse(in.ID))
			return &struct{ Body LoteMigracao }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("relatorio-lote-migracao", http.MethodGet, "/lotes/{id}/relatorio", "Baixar o relatório de erros do lote (CSV)"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.FileOutput, error) {
			b, nome, err := s.Relatorio(ctx, uuid.MustParse(in.ID))
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &httpapi.FileOutput{ContentType: "text/csv; charset=utf-8",
				ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}, nil
		})
}
