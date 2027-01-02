package app

import (
	"context"
	"log/slog"
	"net/http"

	"nitrous/api/internal/integracoes/asaas"
	"nitrous/api/internal/mensalidades"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/token"
)

// montarMensalidades monta o motor de cobrança (SAAS-06). Sem NITROUS_COBRANCA, chave e token o serviço nasce desligado e nenhum cliente
// do Asaas existe. Fora de produção, NITROUS_ASAAS_FALSO=1 liga um Asaas de mentira, que atende no próprio processo.
func montarMensalidades(d *db.DB, cfg config.Config, m mail.Sender) (*mensalidades.Service, *asaas.Falso) {
	chave, err := cfg.ChaveAsaas()
	if err != nil {
		ctx := context.Background() // na montagem não há empresa nem usuário a registrar
		slog.ErrorContext(ctx, "cobrança: chave do Asaas ilegível", "err", err)
	}
	tokenWebhook := cfg.AsaasTokenWebhook
	var falso *asaas.Falso
	var transporte *http.Client
	if cfg.AsaasFalso && cfg.Env != "prod" && cfg.CobrancaModo == mensalidades.ModoSandbox {
		if chave == "" {
			chave = "chave-do-asaas-falso"
		}
		if tokenWebhook == "" {
			tokenWebhook = token.Hex(24)
		}
		falso = asaas.NovoFalso(chave, tokenWebhook)
		transporte = &http.Client{Transport: falso, CheckRedirect: rede.SemRedirecionar}
	}
	c := mensalidades.Config{Modo: cfg.CobrancaModo, TokenWebhook: tokenWebhook, AdminEmails: cfg.AdminProdutoEmails, Simulada: falso != nil,
		AppURL: cfg.AppURL, Faltam: cfg.FaltaNaCobranca()}
	var cli *asaas.Cliente
	if cfg.CobrancaModo != "" && chave != "" && tokenWebhook != "" {
		cli = asaas.Novo(asaas.Config{Chave: chave, Producao: cfg.CobrancaModo == mensalidades.ModoProducao, APIURL: cfg.AsaasAPIURL, HTTP: transporte})
	}
	return mensalidades.New(d, c, cli, m), falso
}
