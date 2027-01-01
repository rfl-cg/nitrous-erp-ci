package entradaxml

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/token"
)

// Cabeçalhos que o Worker envia. A assinatura é HMAC-SHA256 (hex) de «<carimbo>.<corpo>» com o segredo compartilhado.
const (
	CabecalhoCarimbo    = "X-Nitrous-Timestamp"
	CabecalhoAssinatura = "X-Nitrous-Signature"

	// JanelaCarimbo é a diferença máxima entre o carimbo e a hora do servidor (passado) — e 1 minuto para o futuro.
	JanelaCarimbo = 5 * time.Minute

	// maxCorpo acomoda 40 MiB de anexos em base64 mais o envelope JSON.
	maxCorpo = 56 << 20

	// Quem não tem o segredo também chega a fazer a API ler o corpo: só poucos por vez, os demais esperam na fila sem ocupar memória.
	corposSimultaneos = 3
	esperaPorVaga     = 30 * time.Second
)

// Assinar calcula a assinatura de um corpo (usada pelo Worker de teste e pelos testes).
func Assinar(chave []byte, carimbo string, corpo []byte) string {
	return segredo.HMACHex(chave, []byte(carimbo), []byte("."), corpo)
}

func (s *Service) carimboValido(carimbo string) bool {
	n, err := strconv.ParseInt(strings.TrimSpace(carimbo), 10, 64)
	if err != nil {
		return false
	}
	dif := s.agora().Sub(time.Unix(n, 0))
	return dif <= JanelaCarimbo && dif >= -time.Minute
}

func hexValido(h string) bool {
	b, err := hex.DecodeString(strings.TrimSpace(h))
	return err == nil && len(b) == sha256.Size
}

func (s *Service) assinaturaValida(carimbo, assinatura string, corpo []byte) bool {
	return s.carimboValido(carimbo) && segredo.HMACHexIgual(s.cfg.Segredo, strings.TrimSpace(assinatura), []byte(strings.TrimSpace(carimbo)), []byte("."), corpo)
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
		Middlewares: huma.Middlewares{func(ctx huma.Context, next func(huma.Context)) {
			// Antes de ler o corpo (até 56 MiB na memória): só passa quem manda carimbo válido, assinatura em hexadecimal e Content-Length dentro
			// do teto, dentro do limite por IP. A assinatura em si só dá para conferir com o corpo inteiro (o Huma entrega o corpo já lido).
			erro := func(status int, msg string) { _ = huma.WriteErr(api, ctx, status, msg) }
			switch {
			case !s.Ativo():
				erro(http.StatusNotFound, "Rota não encontrada.")
				return
			case func() bool { _, ok := s.porIP.Permitir(limite.ChaveIP(ctx.RemoteAddr())); return !ok }():
				erro(http.StatusTooManyRequests, "Muitas chamadas. Tente novamente em instantes.")
				return
			case !s.carimboValido(ctx.Header(CabecalhoCarimbo)) || !hexValido(ctx.Header(CabecalhoAssinatura)):
				erro(http.StatusUnauthorized, "Assinatura inválida.")
				return
			}
			if cl := strings.TrimSpace(ctx.Header("Content-Length")); cl == "" {
				erro(http.StatusLengthRequired, "Informe o Content-Length.")
				return
			} else if n, err := strconv.ParseInt(cl, 10, 64); err != nil || n < 0 || n > maxCorpo {
				erro(http.StatusRequestEntityTooLarge, "Corpo grande demais.")
				return
			}
			espera, cancelar := context.WithTimeout(ctx.Context(), esperaPorVaga)
			defer cancelar()
			liberar, err := s.corpos.Adquirir(espera)
			if err != nil {
				httpapi.MarcarPrevisto(ctx.Context()) // freio de carga, não é o sistema fora
				erro(http.StatusServiceUnavailable, "Muitos e-mails chegando agora. Tente novamente em instantes.")
				return
			}
			defer liberar()
			next(ctx)
		}},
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
