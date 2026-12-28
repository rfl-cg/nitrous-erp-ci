package catalogo

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
)

// CatalogoArquivoOut é o PDF: no navegador do cliente nada fica em cache (o link pode ser revogado a qualquer hora).
type CatalogoArquivoOut struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	CacheControl       string `header:"Cache-Control"`
	XRobotsTag         string `header:"X-Robots-Tag"`
	ReferrerPolicy     string `header:"Referrer-Policy"`
	Body               []byte
}

type CatalogoPublicoOut struct {
	CacheControl   string `header:"Cache-Control"`
	XRobotsTag     string `header:"X-Robots-Tag"`
	ReferrerPolicy string `header:"Referrer-Policy"`
	Body           CatalogoPublico
}

// CatalogoFotoOut é a miniatura (JPEG). A foto nova de um produto é outro anexo (outro id), então o cache é longo; o acesso
// continua exigindo o token vivo.
type CatalogoFotoOut struct {
	Status         int
	ContentType    string `header:"Content-Type"`
	CacheControl   string `header:"Cache-Control"`
	ETag           string `header:"ETag"`
	XRobotsTag     string `header:"X-Robots-Tag"`
	ReferrerPolicy string `header:"Referrer-Policy"`
	Body           []byte
}

// CatalogoTokenPath é o {token} das rotas públicas (exportado: o Huma não preenche campos de tipo embutido não exportado).
type CatalogoTokenPath struct {
	Token string `path:"token" minLength:"8" maxLength:"64"`
}

func pdfOut(b []byte) *CatalogoArquivoOut {
	return &CatalogoArquivoOut{ContentType: "application/pdf", ContentDisposition: httpapi.Disposicao("inline", "catalogo.pdf"), CacheControl: "no-store", XRobotsTag: "noindex, nofollow", ReferrerPolicy: "no-referrer", Body: b}
}

// parseFiltros lê os ids em texto das rotas de leitura (query).
func parseFiltros(tabela, grupo, loja string, soComSaldo bool) (CatalogoFiltros, error) {
	f := apperr.Fields{}
	out := CatalogoFiltros{SoComSaldo: soComSaldo}
	for campo, p := range map[string]struct {
		txt string
		dst **uuid.UUID
	}{"tabela_id": {tabela, &out.TabelaID}, "grupo_id": {grupo, &out.GrupoID}, "loja_id": {loja, &out.LojaID}} {
		if strings.TrimSpace(p.txt) == "" {
			continue
		}
		u, err := uuid.Parse(strings.TrimSpace(p.txt))
		if err != nil {
			f.Add(campo, "Id inválido.")
			continue
		}
		*p.dst = &u
	}
	return out, f.Err()
}

func (s *Service) Register(api huma.API) {
	tag := []string{"Catálogo público"}
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: tag, Security: httpapi.Bearer}
	}

	huma.Register(api, op("listar-catalogos", http.MethodGet, "/catalogos", "Listar os links de catálogo gerados"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []CatalogoLink }, error) {
			v, err := s.Listar(ctx)
			return &struct{ Body []CatalogoLink }{v}, httpapi.Err(ctx, err)
		})
	criar := op("criar-catalogo", http.MethodPost, "/catalogos", "Gerar o link público (com QR) de um catálogo de produtos. O token só aparece nesta resposta")
	criar.DefaultStatus = 201
	huma.Register(api, criar, func(ctx context.Context, in *struct{ Body CatalogoCriarIn }) (*struct{ Body CatalogoCriado }, error) {
		v, err := s.Criar(ctx, in.Body)
		return &struct{ Body CatalogoCriado }{v}, httpapi.Err(ctx, err)
	})
	huma.Register(api, op("revogar-catalogo", http.MethodPost, "/catalogos/{id}/revogar", "Revogar o link: quem o tem passa a receber «não encontrado»"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body CatalogoLink }, error) {
			v, err := s.Revogar(ctx, uuid.MustParse(in.ID))
			return &struct{ Body CatalogoLink }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("catalogo-pdf", http.MethodGet, "/catalogos/pdf", "Baixar o catálogo de produtos em PDF (sem gerar link)"),
		func(ctx context.Context, in *struct {
			TabelaID   string `query:"tabela_id" doc:"Tabela de preço; vazio: a padrão"`
			GrupoID    string `query:"grupo_id"`
			LojaID     string `query:"loja_id"`
			SoComSaldo bool   `query:"so_com_saldo"`
			ComContato bool   `query:"com_contato" doc:"Mostra o nome da loja e o WhatsApp"`
		}) (*CatalogoArquivoOut, error) {
			f, err := parseFiltros(in.TabelaID, in.GrupoID, in.LojaID, in.SoComSaldo)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			b, err := s.PDF(ctx, f, in.ComContato)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return pdfOut(b), nil
		})

	// Link público (sem login). Os três falham com 404 quando o link foi revogado, expirou ou não existe.
	pub := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/publico/catalogo/{token}" + path, Summary: summary, Tags: []string{"Catálogo: link público"}}
	}
	huma.Register(api, pub("catalogo-publico", http.MethodGet, "", "Catálogo pelo link enviado ao cliente (sem custo nem saldo exato)"),
		func(ctx context.Context, in *CatalogoTokenPath) (*CatalogoPublicoOut, error) {
			v, err := s.PublicoPorToken(ctx, in.Token)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &CatalogoPublicoOut{CacheControl: "no-store", XRobotsTag: "noindex, nofollow", ReferrerPolicy: "no-referrer", Body: v}, nil
		})
	huma.Register(api, pub("catalogo-publico-pdf", http.MethodGet, "/pdf", "Catálogo do link em PDF (com o QR do link)"),
		func(ctx context.Context, in *CatalogoTokenPath) (*CatalogoArquivoOut, error) {
			b, err := s.PDFPorToken(ctx, in.Token)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return pdfOut(b), nil
		})
	huma.Register(api, pub("catalogo-publico-foto", http.MethodGet, "/foto/{foto_id}", "Miniatura (JPEG) da foto de um produto do catálogo"),
		func(ctx context.Context, in *struct {
			CatalogoTokenPath
			FotoID      uuid.UUID `path:"foto_id"`
			W           int       `query:"w" default:"160" minimum:"1" maximum:"1024" doc:"Largura máxima em pixels (48 a 640; é ajustada a um múltiplo de 16)"`
			IfNoneMatch string    `header:"If-None-Match"`
		}) (*CatalogoFotoOut, error) {
			b, etag, err := s.FotoPublica(ctx, in.Token, in.FotoID, in.W, in.IfNoneMatch)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			// no-cache: o navegador sempre pergunta (If-None-Match) e a rota confere o link; link revogado deixa de servir a foto na hora
			out := &CatalogoFotoOut{Status: http.StatusOK, ETag: etag, CacheControl: "private, no-cache", XRobotsTag: "noindex, nofollow", ReferrerPolicy: "no-referrer"}
			if b == nil {
				out.Status = http.StatusNotModified
				return out, nil
			}
			out.ContentType, out.Body = "image/jpeg", b
			return out, nil
		})
}
