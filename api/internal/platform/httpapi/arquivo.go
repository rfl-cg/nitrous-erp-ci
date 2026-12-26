package httpapi

import (
	"io"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// ArquivoOut é a resposta única de download de arquivo ou imagem. Os cabeçalhos vazios não são escritos (o Huma pula
// string vazia), então cada rota preenche só os que precisa. Para o que não tem política de cache, use FileOutput.
//
// Não leva o campo Status: o Huma o lê como o código da resposta e zero viraria status 0 (a rota que muda o status,
// como a miniatura com 304, mantém o próprio tipo).
type ArquivoOut struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	CacheControl       string `header:"Cache-Control"`
	ReferrerPolicy     string `header:"Referrer-Policy"`
	CSP                string `header:"Content-Security-Policy"`
	NoSniff            string `header:"X-Content-Type-Options"`
	Robots             string `header:"X-Robots-Tag"`
	ETag               string `header:"ETag"`
	Body               []byte
}

// ArquivoSeguro é a resposta do download de um arquivo que alguém enviou. Só imagem (PNG, JPEG, GIF, WebP) e PDF abrem no navegador; o
// resto vai como download, com nosniff e um CSP que não deixa nada rodar. O mime é o que o servidor tirou do conteúdo, nunca o de quem enviou.
func ArquivoSeguro(b []byte, nome, mime string) *ArquivoOut {
	tipo := "attachment"
	base, _, _ := strings.Cut(mime, ";")
	switch strings.TrimSpace(base) {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "application/pdf":
		tipo = "inline"
	default:
		mime = "application/octet-stream"
	}
	return &ArquivoOut{ContentType: mime, ContentDisposition: Disposicao(tipo, nome), NoSniff: "nosniff", CSP: "sandbox; default-src 'none'", Body: b}
}

// CacheNunca é a política de cache de documentos e imagens de uma pessoa ou empresa: nada fica guardado.
const CacheNunca = "private, no-store"

// Arquivo devolve um download (attachment) sem cache, com o nome escapado por Disposicao.
func Arquivo(tipo, nome string, dados []byte) *ArquivoOut {
	return &ArquivoOut{ContentType: tipo, ContentDisposition: Disposicao("attachment", nome), CacheControl: CacheNunca, Body: dados}
}

// ArquivoFluxo entrega um arquivo grande (ZIP de exportação, pacote) em fluxo, sem juntá-lo na memória: attachment sem cache, nosniff, e o
// tamanho no Content-Length quando se sabe. Fecha o corpo no fim. extras são cabeçalhos a mais (a impressão SHA-256, por exemplo).
func ArquivoFluxo(tipo, nome string, tamanho int64, corpo io.ReadCloser, extras map[string]string) *huma.StreamResponse {
	return &huma.StreamResponse{Body: func(ctx huma.Context) {
		defer corpo.Close()
		ctx.SetHeader("Content-Type", tipo)
		ctx.SetHeader("Content-Disposition", Disposicao("attachment", nome))
		ctx.SetHeader("Cache-Control", CacheNunca)
		ctx.SetHeader("X-Content-Type-Options", "nosniff")
		for k, v := range extras {
			if v != "" {
				ctx.SetHeader(k, v)
			}
		}
		if tamanho > 0 {
			ctx.SetHeader("Content-Length", strconv.FormatInt(tamanho, 10))
		}
		_, _ = io.Copy(ctx.BodyWriter(), corpo)
	}}
}

// Imagem devolve uma imagem para exibir (sem Content-Disposition), com a política de cache dada.
func Imagem(tipo string, dados []byte, cache string) *ArquivoOut {
	return &ArquivoOut{ContentType: tipo, CacheControl: cache, Body: dados}
}

// OperacaoArquivo declara no OpenAPI que a resposta 200 da operação é um arquivo binário do tipo mime (par do ArquivoOut;
// as rotas de download usam esta função, e não a montam na mão).
func OperacaoArquivo(op huma.Operation, mime, descricao string) huma.Operation {
	op.Responses = map[string]*huma.Response{"200": {
		Description: descricao,
		Content:     map[string]*huma.MediaType{mime: {Schema: &huma.Schema{Type: "string", Format: "binary"}}},
	}}
	return op
}
