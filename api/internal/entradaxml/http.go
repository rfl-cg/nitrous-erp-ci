package entradaxml

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/entradaassinada"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/token"
)

// Cabeçalhos que o Worker envia. A assinatura é HMAC-SHA256 (hex) de «<carimbo>.<corpo>» com o segredo compartilhado.
const (
	CabecalhoCarimbo    = entradaassinada.CabecalhoCarimbo
	CabecalhoAssinatura = entradaassinada.CabecalhoAssinatura

	// JanelaCarimbo é a diferença máxima entre o carimbo e a hora do servidor (passado) — e 1 minuto para o futuro.
	JanelaCarimbo = entradaassinada.Janela

	// maxCorpo acomoda 40 MiB de anexos em base64 mais o envelope JSON.
	maxCorpo = 56 << 20
)

// Assinar calcula a assinatura de um corpo (usada pelo Worker de teste e pelos testes).
func Assinar(chave []byte, carimbo string, corpo []byte) string {
	return segredo.HMACHex(chave, []byte(carimbo), []byte("."), corpo)
}

func (s *Service) porta() entradaassinada.Porta {
	return entradaassinada.Porta{Segredo: s.cfg.Segredo, Agora: func() time.Time { return s.agora() }, PorIP: s.porIP, Corpos: s.corpos, MaxCorpo: maxCorpo,
		Ocupada: "Muitos e-mails chegando agora. Tente novamente em instantes."}
}

func (s *Service) assinaturaValida(carimbo, assinatura string, corpo []byte) bool {
	return s.porta().Confere(carimbo, assinatura, []byte(strings.TrimSpace(carimbo)), []byte("."), corpo)
}

type corpoEntrada struct {
	Para       string `json:"para"`
	De         string `json:"de"`
	Assunto    string `json:"assunto"`
	MensagemID string `json:"mensagem_id"`
	DMARC      string `json:"dmarc"`
	Anexos     []struct {
		Nome           string `json:"nome"`
		ConteudoBase64 string `json:"conteudo_base64"`
	} `json:"anexos"`
}

type entradaPublicaIn struct {
	Carimbo    string `header:"X-Nitrous-Timestamp"`
	Assinatura string `header:"X-Nitrous-Signature"`
	RawBody    []byte `contentType:"application/json"`
}

// RegisterPublico publica POST /v1/entrada/xml (só o Worker chama). Sem segredo configurado responde 404.
func (s *Service) RegisterPublico(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "entrada-xml-receber", Method: http.MethodPost, Path: "/entrada/xml", Tags: []string{"Entrada de XML por e-mail"},
		Summary: "Receber um e-mail com XMLs de compras (só o Worker do Cloudflare)",
		Description: "Corpo JSON: para (xml-<código>@<domínio>), de, assunto, mensagem_id e anexos [{nome, conteudo_base64}]. Cabeçalhos " + CabecalhoCarimbo +
			" (segundos Unix, até 5 minutos de diferença) e " + CabecalhoAssinatura + " (HMAC-SHA256 hex de «<carimbo>.<corpo>»). " +
			"Endereço inexistente, errado ou girado responde 404, igual. Cada anexo .xml ou .zip passa pelos importadores de Notas de compras (idempotentes pela chave de acesso).",
		MaxBodyBytes: maxCorpo, SkipValidateBody: true, Errors: []int{401, 404, 411, 413, 422, 429, 503},
		Middlewares: huma.Middlewares{s.porta().Antes(api)},
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/json": {Schema: &huma.Schema{Type: "object"}}}},
	}, func(ctx context.Context, in *entradaPublicaIn) (*httpapi.Corpo[EntradaXMLMensagem], error) {
		if !s.Ativo() {
			return nil, httpapi.Err(ctx, apperr.NotFound("Rota"))
		}
		if !s.assinaturaValida(in.Carimbo, in.Assinatura, in.RawBody) {
			slog.WarnContext(ctx, "entrada xml: chamada recusada (assinatura ou carimbo inválido)")
			return nil, httpapi.Err(ctx, apperr.Unauthorized("Assinatura inválida."))
		}
		var c corpoEntrada
		if err := json.Unmarshal(in.RawBody, &c); err != nil {
			return nil, httpapi.Err(ctx, apperr.InvalidMsg("Corpo JSON inválido."))
		}
		if len(c.Anexos) > MaxAnexos {
			return nil, httpapi.Err(ctx, apperr.InvalidMsg("Anexos demais."))
		}
		e := Entrada{Para: c.Para, De: c.De, Assunto: c.Assunto, MensagemID: strings.TrimSpace(c.MensagemID), DMARC: c.DMARC}
		if e.MensagemID == "" { // sem Message-ID: o mesmo corpo reenviado vale uma vez só
			e.MensagemID = "sha256:" + token.HashHexDe(in.RawBody)
		}
		total := 0
		for _, a := range c.Anexos {
			b, err := base64.StdEncoding.DecodeString(a.ConteudoBase64)
			if err != nil {
				return nil, httpapi.Err(ctx, apperr.InvalidMsg("Anexo com base64 inválido."))
			}
			if total += len(b); total > MaxBytesAnexos {
				return nil, httpapi.Err(ctx, apperr.InvalidMsg("Anexos grandes demais."))
			}
			e.Anexos = append(e.Anexos, Anexo{Nome: a.Nome, Conteudo: b})
		}
		m, err := s.Receber(ctx, e)
		return httpapi.Ok(ctx, m, err)
	})
}

type EntradaXMLRemetentesIn struct {
	Remetentes []string `json:"remetentes" maxItems:"100" doc:"E-mails ou @domínios confiáveis. Vazio: todo e-mail aguarda a sua conferência; apenas remetentes da lista importam diretamente"`
}

type listaIn struct {
	Page    int `query:"page" default:"1" minimum:"1"`
	PerPage int `query:"per_page" default:"20" minimum:"1" maximum:"100"`
}

// Register publica as rotas autenticadas (tela de Notas de compras e agentes).
func (s *Service) Register(api huma.API) {
	tag := []string{"Entrada de XML por e-mail"}
	op := func(id, metodo, caminho, resumo string) huma.Operation {
		return huma.Operation{OperationID: id, Method: metodo, Path: caminho, Summary: resumo, Tags: tag, Security: httpapi.Bearer,
			Errors: []int{401, 403, 404, 409, 422}}
	}
	huma.Register(api, op("consultar-entrada-xml", http.MethodGet, "/fiscal/entrada-xml", "Ver o endereço de e-mail para encaminhar XMLs de compras"),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[EntradaXMLConfig], error) {
			r, err := s.Consultar(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("gerar-entrada-xml", http.MethodPost, "/fiscal/entrada-xml/endereco", "Gerar o endereço ou girar o código (o endereço antigo perde a validade)"),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[EntradaXMLConfig], error) {
			r, err := s.Gerar(ctx)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("definir-remetentes-entrada-xml", http.MethodPut, "/fiscal/entrada-xml/remetentes", "Definir os remetentes confiáveis"),
		func(ctx context.Context, in *httpapi.Corpo[EntradaXMLRemetentesIn]) (*httpapi.Corpo[EntradaXMLConfig], error) {
			r, err := s.DefinirRemetentes(ctx, in.Body.Remetentes)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("listar-mensagens-entrada-xml", http.MethodGet, "/fiscal/entrada-xml/mensagens", "Histórico dos e-mails recebidos"),
		func(ctx context.Context, in *listaIn) (*httpapi.Corpo[EntradaXMLPagina], error) {
			r, err := s.Listar(ctx, in.Page, in.PerPage)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("confirmar-mensagem-entrada-xml", http.MethodPost, "/fiscal/entrada-xml/mensagens/{id}/confirmar", "Importar os XMLs de um e-mail que aguardava confirmação"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[EntradaXMLMensagem], error) {
			r, err := s.Confirmar(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("descartar-mensagem-entrada-xml", http.MethodPost, "/fiscal/entrada-xml/mensagens/{id}/descartar", "Descartar um e-mail que aguardava confirmação"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.Descartar(ctx, uuid.MustParse(in.ID)))
		})
}
