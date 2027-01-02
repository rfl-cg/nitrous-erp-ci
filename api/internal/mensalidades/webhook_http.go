package mensalidades

// Aviso do Asaas (R21, R22). O corpo só diz qual cobrança conferir: o estado vem da consulta ao provedor. O segredo vai no cabeçalho
// «asaas-access-token» e é conferido antes de o corpo ser lido. Nada do corpo vai para registro.

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/integracoes/asaas"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/rede"
)

const (
	CaminhoWebhook   = "/publico/cobranca/asaas"
	cabecalhoToken   = "asaas-access-token"
	maxCorpoDoAviso  = 64 << 10
	eventoRecebido   = "recebido"
	eventoProcessado = "processado"
	eventoIgnorado   = "ignorado"
	eventoErro       = "erro"
)

type avisoAsaas struct {
	ID        string `json:"id"`
	Evento    string `json:"event"`
	CriadoEm  string `json:"dateCreated"`
	Pagamento *struct {
		ID string `json:"id"`
	} `json:"payment"`
}

type avisoAsaasIn struct {
	Body json.RawMessage
}

// RegistrarWebhook publica o aviso do provedor. Com a cobrança desligada, a rota responde 404.
func (s *Service) RegistrarWebhook(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "cobranca-asaas-webhook", Method: http.MethodPost, Path: CaminhoWebhook,
		Summary: "Receber avisos de cobrança do Asaas", Tags: []string{"Cobrança do Nitrous"},
		Description:  "Chamada pelo Asaas, com o segredo compartilhado no cabeçalho asaas-access-token.",
		MaxBodyBytes: maxCorpoDoAviso, SkipValidateBody: true, Errors: []int{401, 404, 413, 422, 500},
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{
			"application/json": {Schema: &huma.Schema{Type: "object", AdditionalProperties: true}},
		}},
		Middlewares: huma.Middlewares{func(ctx huma.Context, next func(huma.Context)) {
			if !s.Ligada() {
				_ = huma.WriteErr(api, ctx, http.StatusNotFound, "Endereço não encontrado.")
				return
			}
			if s.cfg.TokenWebhook == "" || subtle.ConstantTimeCompare([]byte(ctx.Header(cabecalhoToken)), []byte(s.cfg.TokenWebhook)) != 1 {
				_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Credencial do aviso inválida.")
				return
			}
			next(ctx)
		}},
	}, func(ctx context.Context, in *avisoAsaasIn) (*struct{}, error) {
		return nil, httpapi.Err(ctx, s.receber(ctx, in.Body))
	})
}

// receber guarda o evento (id único: repetido não tem efeito) e confere a cobrança citada.
func (s *Service) receber(ctx context.Context, corpo []byte) error {
	var a avisoAsaas
	if json.Unmarshal(corpo, &a) != nil || a.ID == "" || len(a.ID) > 120 || a.Evento == "" || len(a.Evento) > 80 {
		return nil // nada a conferir: responder 200 evita que o provedor pare a fila
	}
	cobranca := ""
	if a.Pagamento != nil && len(a.Pagamento.ID) <= 120 {
		cobranca = a.Pagamento.ID
	}
	var criado *time.Time
	if t, err := time.Parse("2006-01-02 15:04:05", a.CriadoEm); err == nil {
		criado = &t
	}
	var estado string
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_cobranca_eventos (id, tipo, cobranca, criado_externo, origem) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (id) DO NOTHING`, a.ID, a.Evento, cobranca, criado, rede.MascararIP(authctx.IP(ctx))); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT estado, cobranca FROM plataforma_cobranca_eventos WHERE id = $1`, a.ID).Scan(&estado, &cobranca)
	}); err != nil {
		return err
	}
	if estado == eventoProcessado || estado == eventoIgnorado {
		return nil
	}
	return s.processarEvento(ctx, a.ID, cobranca)
}

// processarEvento consulta a cobrança e aplica. Falha fica no evento, e a conciliação tenta de novo.
func (s *Service) processarEvento(ctx context.Context, id, cobranca string) error {
	estado, codigo := s.conferirAviso(ctx, cobranca)
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE plataforma_cobranca_eventos SET estado = $2, erro = $3, tentativas = tentativas + 1 WHERE id = $1`, id, estado, codigo)
		return err
	})
}

// conferirAviso devolve o estado do evento e o código do erro. Cobrança desconhecida ou sem a nossa referência é ignorada.
func (s *Service) conferirAviso(ctx context.Context, cobranca string) (string, string) {
	if cobranca == "" {
		return eventoIgnorado, ""
	}
	c, err := s.asaas.ObterCobranca(ctx, cobranca)
	var recusa *asaas.ErroAPI
	if errors.As(err, &recusa) && recusa.Status == http.StatusNotFound {
		return eventoIgnorado, ""
	}
	if err != nil {
		slog.ErrorContext(ctx, "cobrança: consulta do aviso falhou", "err", err)
		return eventoErro, "sem_resposta"
	}
	ref, err := uuid.Parse(c.ReferenciaExterna)
	if err != nil {
		return eventoIgnorado, ""
	}
	var f *fatura
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) (e error) { f, e = umaFatura(ctx, tx, ref); return }); err != nil {
		return eventoErro, "nao_aplicado"
	}
	if f == nil || (f.Externo != "" && f.Externo != c.ID) {
		return eventoIgnorado, ""
	}
	if _, err := s.aplicar(ctx, ref, c); err != nil {
		return eventoErro, "nao_aplicado"
	}
	return eventoProcessado, ""
}
