package iam

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/whatsapp"
)

// WhatsAppTesteOut é o último WhatsApp que o simulador recebeu para o número.
type WhatsAppTesteOut struct {
	Texto  string `json:"texto"`
	Codigo string `json:"codigo" doc:"Os 6 dígitos da mensagem"`
}

// RegisterTesteWhatsApp expõe o que o provedor simulado recebeu, para o E2E ler o código sem celular. Só existe com o provedor
// simulado, que a produção recusa na subida (config.Validate e app.New), e nunca em produção.
func (s *Service) RegisterTesteWhatsApp(api huma.API, sim *whatsapp.Simulado) {
	s.registrarTesteConexao(api, sim)
	huma.Register(api, huma.Operation{OperationID: "whatsapp-teste-ultimo", Method: http.MethodGet, Path: "/teste/whatsapp", Summary: "Último WhatsApp simulado para um número (só dev, test e ci)", Tags: []string{"Testes"}},
		func(ctx context.Context, in *struct {
			Numero string `query:"numero" minLength:"8" maxLength:"20" doc:"Número E.164, ex.: +5571999991234"`
		}) (*struct{ Body WhatsAppTesteOut }, error) {
			m, ok := sim.Ultima(in.Numero)
			if !ok {
				return nil, httpapi.Err(ctx, apperr.NotFound("WhatsApp"))
			}
			cod := ""
			for _, parte := range splitEspacos(strings.ReplaceAll(m.Texto, "*", " ")) {
				if _, ok := soSeisDigitos(parte); ok {
					cod = parte
				}
			}
			return &struct{ Body WhatsAppTesteOut }{WhatsAppTesteOut{Texto: m.Texto, Codigo: cod}}, nil
		})
}

// RegisterTesteWhatsAppConexao deixa o E2E e os testes derrubarem e religarem o número simulado (para provar a reserva por e-mail).
func (s *Service) registrarTesteConexao(api huma.API, sim *whatsapp.Simulado) {
	huma.Register(api, huma.Operation{OperationID: "whatsapp-teste-conexao", Method: http.MethodPost, Path: "/teste/whatsapp/conexao", Summary: "Conecta ou desconecta o número simulado (só dev, test e ci)", Tags: []string{"Testes"}, DefaultStatus: 204},
		func(ctx context.Context, in *struct {
			Body struct {
				Conectado bool `json:"conectado"`
			}
		}) (*struct{}, error) {
			sim.DefinirConectado(in.Body.Conectado)
			s.esquecerEstadoWhatsApp()
			return nil, nil
		})
}

func splitEspacos(t string) []string {
	var out []string
	cur := ""
	for _, r := range t {
		if r == ' ' || r == '.' || r == ',' {
			if cur != "" {
				out = append(out, cur)
			}
			cur = ""
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}
