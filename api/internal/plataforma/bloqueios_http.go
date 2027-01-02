package plataforma

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type protecaoOut struct{ Body Protecao }
type prazosOut struct{ Body []Prazo }

// registrarProtecao expõe a proteção (CD-45) e os prazos (chaves e obrigações). Só o dono; fora do MCP.
func (s *Service) registrarProtecao(api huma.API) {
	huma.Register(api, opDono("plataforma-protecao", http.MethodGet, "/protecao", "CD-45: endereços bloqueados e somente leitura de emergência"),
		func(ctx context.Context, _ *httpapi.Empty) (*protecaoOut, error) {
			v, err := s.Protecao(ctx)
			return &protecaoOut{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-protecao-previa", http.MethodGet, "/protecao/bloqueios/previa", "CD-45: sessões e empresas que a rede alcançaria, antes de bloquear"),
		func(ctx context.Context, in *struct {
			Endereco string `query:"endereco" maxLength:"60"`
		}) (*struct{ Body AlcanceDoBloqueio }, error) {
			v, err := s.AlcanceDeRede(ctx, in.Endereco)
			return &struct{ Body AlcanceDoBloqueio }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-protecao-bloquear", http.MethodPost, "/protecao/bloqueios", "CD-45: bloquear um endereço ou uma rede (com motivo; nunca o seu)", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body BloqueioEntrada }) (*protecaoOut, error) {
			v, err := s.Bloquear(ctx, in.Body)
			return &protecaoOut{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-protecao-desbloquear", http.MethodPost, "/protecao/bloqueios/{id}/remover", "CD-45: remover um bloqueio (com motivo)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body RemoverBloqueioEntrada
		}) (*protecaoOut, error) {
			v, err := s.Desbloquear(ctx, uuid.MustParse(in.ID), in.Body)
			return &protecaoOut{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-protecao-somente-leitura", http.MethodPut, "/protecao/somente-leitura", "CD-45: ativar ou desativar a somente leitura de emergência (com motivo)"),
		func(ctx context.Context, in *struct{ Body SomenteLeituraEntrada }) (*protecaoOut, error) {
			v, err := s.SomenteLeituraGeral(ctx, in.Body)
			return &protecaoOut{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-protecao-sessoes", http.MethodPost, "/protecao/sessoes/encerrar", "CD-45: encerrar as sessões de um usuário ou de uma empresa (nunca a sua; com motivo)"),
		func(ctx context.Context, in *struct{ Body EncerrarSessoesEntrada }) (*struct{ Body SessoesEncerradas }, error) {
			v, err := s.EncerrarSessoes(ctx, in.Body)
			return &struct{ Body SessoesEncerradas }{v}, httpapi.Err(ctx, err)
		})

	huma.Register(api, opDono("plataforma-prazos", http.MethodGet, "/prazos", "CD-45 e CD-46: chaves com validade e obrigações com data"),
		func(ctx context.Context, in *struct {
			Tipo string `query:"tipo" enum:"chave,obrigacao," required:"false"`
		}) (*prazosOut, error) {
			v, err := s.Prazos(ctx, in.Tipo)
			return &prazosOut{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-prazo-criar", http.MethodPost, "/prazos", "Registrar uma chave ou uma obrigação (com motivo)", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body PrazoEntrada }) (*prazosOut, error) {
			v, err := s.SalvarPrazo(ctx, uuid.Nil, in.Body)
			return &prazosOut{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-prazo-alterar", http.MethodPut, "/prazos/{id}", "Alterar uma chave ou uma obrigação (com motivo)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body PrazoEntrada
		}) (*prazosOut, error) {
			v, err := s.SalvarPrazo(ctx, uuid.MustParse(in.ID), in.Body)
			return &prazosOut{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-prazo-concluir", http.MethodPost, "/prazos/{id}/concluir", "Concluir: o que se repete passa para a próxima data (com motivo)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body PrazoAcaoEntrada
		}) (*prazosOut, error) {
			v, err := s.ConcluirPrazo(ctx, uuid.MustParse(in.ID), in.Body)
			return &prazosOut{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-prazo-excluir", http.MethodPost, "/prazos/{id}/excluir", "Excluir uma chave ou uma obrigação (com motivo)", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body PrazoAcaoEntrada
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirPrazo(ctx, uuid.MustParse(in.ID), in.Body))
		})
}

// Middleware recusa (403) o endereço bloqueado. Vem depois do httpapi.ClientIP, que já trocou o RemoteAddr.
func (b *BloqueioIP) Middleware(next http.Handler) http.Handler {
	if b.desligado {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.ToLower(r.Host)
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if (b.console != "" && host == b.console) || !b.bloqueado(r.Context(), r.RemoteAddr) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		// quem abre no navegador vê uma página; a API continua com o problema em JSON
		if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html") {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, paginaBloqueada)
			return
		}
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{"type": "/problemas/endereco-bloqueado", "title": http.StatusText(http.StatusForbidden),
			"status": http.StatusForbidden, "detail": msgEnderecoRecusad})
	})
}

const paginaBloqueada = `<!doctype html><html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">` +
	`<meta name="color-scheme" content="light dark"><title>Acesso bloqueado</title>` +
	`<style>body{font-family:system-ui,sans-serif;margin:0;min-height:100vh;display:grid;place-items:center;padding:24px}main{max-width:420px;text-align:center}h1{font-size:20px}</style>` +
	`</head><body><main><h1>Acesso bloqueado</h1><p>` + msgEnderecoRecusad + `</p></main></body></html>`
