package pacote

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
)

type contagemIn struct {
	Mes     string   `query:"mes" pattern:"^\\d{4}-\\d{2}$" doc:"AAAA-MM"`
	LojaIDs []string `query:"loja_ids,explode" maxItems:"200" doc:"Vazio = todas as lojas a que você tem acesso"`
	NFe     bool     `query:"nfe" default:"true"`
	NFCe    bool     `query:"nfce" default:"true"`
	NFSe    bool     `query:"nfse" default:"true"`
	Receb   bool     `query:"recebidas" default:"true"`
	PDF     bool     `query:"resumo_pdf" default:"true"`
	CSV     bool     `query:"resumo_csv" default:"true"`
}

func (q contagemIn) conteudo() *Conteudo {
	return &Conteudo{NFe: q.NFe, NFCe: q.NFCe, NFSe: q.NFSe, Recebidas: q.Receb, ResumoPDF: q.PDF, ResumoCSV: q.CSV}
}

// lojas recusa o id ilegível: descartado, uma lista só com ele viraria «todas as lojas».
func (q contagemIn) lojas() ([]uuid.UUID, error) {
	f := apperr.Fields{}
	var out []uuid.UUID
	for _, s := range q.LojaIDs {
		if id, ok := db.IDFiltro(f, "loja_ids", s); ok {
			out = append(out, id)
		}
	}
	return out, f.Err()
}

type tokenIn struct {
	Token string `path:"token"`
}

// zipOut entrega o ZIP em fluxo, sem juntá-lo na memória. nosniff: o navegador não reinterpreta o tipo do arquivo.
func zipOut(a ArquivoPacoteFiscal) *huma.StreamResponse {
	return httpapi.ArquivoFluxo("application/zip", a.Nome, a.Tamanho, a.Corpo, nil)
}

func (s *Service) Register(api huma.API) {
	tag := []string{"Fiscal: pacote do contador"}
	reg := func(id, method, path, resumo string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: resumo, Tags: tag, Security: httpapi.Bearer}
	}
	type corpo[T any] = struct{ Body T }
	huma.Register(api, reg("contar-pacote-contador", http.MethodGet, "/fiscal/pacote-contador/contagem", "Contar o que entra no pacote do contador (mês e lojas)"),
		func(ctx context.Context, in *contagemIn) (*corpo[Contagem], error) {
			lojas, err := in.lojas()
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			r, err := s.Contar(ctx, in.Mes, lojas, in.conteudo())
			return &corpo[Contagem]{r}, httpapi.Err(ctx, err)
		})
	// exportar os XML é obrigação legal: continua com o teste da empresa vencido (EMP-04); o envio por e-mail não
	huma.Register(api, httpapi.SemGuardaPlano(reg("gerar-pacote-contador", http.MethodPost, "/fiscal/pacote-contador", "Gerar o pacote do contador em segundo plano (acompanhe pelo GET do pacote)")),
		func(ctx context.Context, in *corpo[EntradaPacote]) (*corpo[Pacote], error) {
			r, err := s.Gerar(ctx, in.Body)
			return &corpo[Pacote]{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("listar-pacotes-contador", http.MethodGet, "/fiscal/pacote-contador", "Histórico dos pacotes do contador (12 meses)"),
		func(ctx context.Context, _ *httpapi.Empty) (*corpo[[]Pacote], error) {
			r, err := s.Listar(ctx)
			return &corpo[[]Pacote]{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("ler-config-pacote-contador", http.MethodGet, "/fiscal/pacote-contador/config", "Configuração do envio automático do pacote do contador"),
		func(ctx context.Context, _ *httpapi.Empty) (*corpo[ConfigPacote], error) {
			r, err := s.LerConfig(ctx)
			return &corpo[ConfigPacote]{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("salvar-config-pacote-contador", http.MethodPut, "/fiscal/pacote-contador/config", "Ligar, desligar ou alterar o envio automático do pacote do contador"),
		func(ctx context.Context, in *corpo[EntradaConfig]) (*corpo[ConfigPacote], error) {
			r, err := s.SalvarConfig(ctx, in.Body)
			return &corpo[ConfigPacote]{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("ver-pacote-contador", http.MethodGet, "/fiscal/pacote-contador/{id}", "Ver um pacote do contador (progresso e situação)"),
		func(ctx context.Context, in *httpapi.IDPath) (*corpo[Pacote], error) {
			r, err := s.Obter(ctx, uuid.MustParse(in.ID))
			return &corpo[Pacote]{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.OperacaoArquivo(reg("baixar-pacote-contador", http.MethodGet, "/fiscal/pacote-contador/{id}/arquivo", "Baixar o ZIP de um pacote pronto"), "application/zip", "Arquivo ZIP do pacote"),
		func(ctx context.Context, in *httpapi.IDPath) (*huma.StreamResponse, error) {
			a, err := s.Baixar(ctx, uuid.MustParse(in.ID))
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return zipOut(a), nil
		})
	huma.Register(api, reg("enviar-pacote-contador", http.MethodPost, "/fiscal/pacote-contador/{id}/email", "Enviar por e-mail um pacote pronto"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body EntradaEnvio
		}) (*corpo[Pacote], error) {
			r, err := s.Enviar(ctx, uuid.MustParse(in.ID), in.Body)
			return &corpo[Pacote]{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, reg("reenviar-pacote-contador", http.MethodPost, "/fiscal/pacote-contador/{id}/reenviar", "Reenviar o pacote ao e-mail de destino"),
		func(ctx context.Context, in *httpapi.IDPath) (*corpo[Pacote], error) {
			r, err := s.Reenviar(ctx, uuid.MustParse(in.ID))
			return &corpo[Pacote]{r}, httpapi.Err(ctx, err)
		})
	// Link do e-mail dos pacotes grandes (sem login): o token assinado resolve a empresa e vale pelo prazo configurado.
	huma.Register(api, httpapi.OperacaoArquivo(huma.Operation{OperationID: "pacote-contador-publico", Method: http.MethodGet, Path: "/publico/pacote-contador/{token}", Summary: "Baixar o pacote do contador pelo link do e-mail", Tags: []string{"Fiscal: link público"}}, "application/zip", "Arquivo ZIP do pacote"),
		func(ctx context.Context, in *tokenIn) (*huma.StreamResponse, error) {
			a, err := s.BaixarPorLink(ctx, in.Token)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return zipOut(a), nil
		})
}

// RegisterTeste só é registrado em dev e test: roda o envio automático da empresa como se fosse o instante dado.
func (s *Service) RegisterTeste(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "executar-pacote-contador-teste", Method: http.MethodPost, Path: "/fiscal/pacote-contador/executar", Summary: "Executar o envio automático agora (só dev/test)", Tags: []string{"Fiscal: pacote do contador"}, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			Body struct {
				Agora string `json:"agora,omitempty" required:"false" doc:"RFC 3339; vazio = agora"`
			}
		}) (*struct{ Body struct{} }, error) {
			if _, err := s.LerConfig(ctx); err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			agora := s.agora()
			if in.Body.Agora != "" {
				if t, err := time.Parse(time.RFC3339, in.Body.Agora); err == nil {
					agora = t
				}
			}
			return &struct{ Body struct{} }{}, httpapi.Err(ctx, s.RodarEmpresaEm(ctx, agora))
		})
}
