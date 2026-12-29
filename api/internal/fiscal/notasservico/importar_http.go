package notasservico

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/httpapi"
)

// ArquivosNFSeIn recebe os XMLs ou .zip de NFS-e em multipart (campo «arquivos»).
type ArquivosNFSeIn struct {
	Sentido  string `query:"sentido" default:"auto" enum:"auto,tomada,emitida" doc:"auto: decide pelo CNPJ da loja (prestador = emitida; tomador = tomada); tomada: serviço contratado pela loja (Notas de compras); emitida: emitida pela loja em outro sistema (Notas de serviços)"`
	Clientes bool   `query:"clientes" default:"true" doc:"Cadastrar como cliente o tomador de uma NFS-e emitida que ainda não está cadastrado (como na importação de NF-e)"`
	RawBody  huma.MultipartFormFiles[struct {
		Arquivos []huma.FormFile `form:"arquivos" required:"true" doc:"Até 50 arquivos .xml ou .zip (cada XML de até 5 MB; o .zip de até 50 MB, com até 100 XMLs no total)"`
	}]
}

func lerArquivosNFSe(in ArquivosNFSeIn) ([]notas.ArquivoXML, error) {
	var out []notas.ArquivoXML
	for _, f := range in.RawBody.Data().Arquivos {
		// Um .zip pode ser maior que um XML; o limite do XML vale para o XML de dentro (e para o .xml avulso, no service).
		b, err := httpapi.LerUpload(f, MaxTamanhoZip)
		if err != nil {
			return nil, err
		}
		out = append(out, notas.ArquivoXML{Nome: f.Filename, Conteudo: b})
	}
	return out, nil
}

func (s *Service) registrarImportacao(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "importar-xml-nfse", Method: http.MethodPost, Path: "/fiscal/nfse/importar-xml", Tags: []string{"Fiscal: NFS-e"}, Security: httpapi.Bearer,
		Summary: "Importar XMLs de NFS-e (padrão nacional): serviços tomados e notas emitidas em outro sistema",
		Description: "Aceita XMLs avulsos, vários arquivos ou .zip (até 50 arquivos por envio e 100 XMLs no total). Cada arquivo tem o seu resultado: importada, duplicada (a chave de acesso já está na loja; idempotente) ou erro com o motivo. " +
			"Serviço tomado (o tomador é a loja) entra em Notas de compras com tipo NFS-e e exige fiscal.compras.importar; NFS-e emitida pela loja em outro sistema entra em Notas de serviços como aprovada e exige fiscal.nfse.criar. " +
			"A assinatura é verificada e o XSD oficial conferido: o resultado fica como selo e aviso, sem impedir a importação. Com «clientes» ativado (padrão), o tomador de uma NFS-e emitida que não está cadastrado é cadastrado como cliente, como na NF-e emitida. Não lança contas a pagar nem cria fornecedores.",
		Errors:       []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity},
		MaxBodyBytes: 64 << 20,
	}, func(ctx context.Context, in *ArquivosNFSeIn) (*httpapi.Corpo[ImportacaoNFSeResultado], error) {
		arqs, err := lerArquivosNFSe(*in)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		resultado, err := s.ImportarXMLNFSe(ctx, arqs, in.Sentido, ImportacaoNFSeOpcoes{Clientes: in.Clientes})
		return httpapi.Ok(ctx, resultado, err)
	})
}
