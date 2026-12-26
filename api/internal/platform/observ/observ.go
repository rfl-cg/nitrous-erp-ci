// Package observ captura falhas e rastros da API quando há uma DSN configurada.
package observ

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/getsentry/sentry-go"
	sentryotel "github.com/getsentry/sentry-go/otel"
	sentryotlp "github.com/getsentry/sentry-go/otel/otlp"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/reqid"
)

// releaseBuild recebe o SHA da imagem pelo linker.
var releaseBuild string

// Release é a versão informada ao Sentry (API, web e console do dono):
// NITROUS_SENTRY_RELEASE e, se vazia, o SHA da imagem.
func Release() string {
	if valor := strings.TrimSpace(os.Getenv("NITROUS_SENTRY_RELEASE")); valor != "" {
		return valor
	}
	return releaseBuild
}

// Ambiente é o ambiente informado ao Sentry: NITROUS_SENTRY_ENV e, se vazio,
// o padrão recebido (o ambiente da configuração).
func Ambiente(padrao string) string {
	if valor := strings.TrimSpace(os.Getenv("NITROUS_SENTRY_ENV")); valor != "" {
		return valor
	}
	return padrao
}

type config struct {
	dsn, ambiente, release string
	amostragem             float64
	// monitores limita os Cron Monitors enviados (vazio = todos). O plano
	// grátis do Sentry aceita um só; os outros jobs seguem reportando erros.
	monitores map[string]bool
}

type Observ struct {
	client    *sentry.Client
	traces    *sdktrace.TracerProvider
	monitores map[string]bool
}

func Abrir(ctx context.Context, ambiente string) (*Observ, error) {
	cfg := config{
		dsn:        strings.TrimSpace(os.Getenv("NITROUS_SENTRY_DSN")),
		ambiente:   Ambiente(ambiente),
		release:    Release(),
		amostragem: 0.1,
	}
	if cfg.dsn == "" {
		return nil, nil
	}
	for _, slug := range strings.Split(os.Getenv("NITROUS_SENTRY_MONITORES"), ",") {
		if slug = strings.TrimSpace(slug); slug != "" {
			if cfg.monitores == nil {
				cfg.monitores = map[string]bool{}
			}
			cfg.monitores[slug] = true
		}
	}
	if valor := strings.TrimSpace(os.Getenv("NITROUS_SENTRY_TRACES_SAMPLE_RATE")); valor != "" {
		taxa, err := strconv.ParseFloat(valor, 64)
		if err != nil || math.IsNaN(taxa) || taxa < 0 || taxa > 1 {
			return nil, errors.New("NITROUS_SENTRY_TRACES_SAMPLE_RATE deve ser um número entre 0 e 1")
		}
		cfg.amostragem = taxa
	}
	return abrir(ctx, cfg, nil)
}

// AbrirComTransporte abre o observ com um transporte próprio no lugar do HTTP: só para testes (veja observtest), nunca envia nada pela rede.
func AbrirComTransporte(ctx context.Context, dsn string, transport sentry.Transport) (*Observ, error) {
	return abrir(ctx, config{dsn: dsn}, transport)
}

func abrir(ctx context.Context, cfg config, transport sentry.Transport) (*Observ, error) {
	if cfg.dsn == "" {
		return nil, nil
	}
	client, err := sentry.NewClient(sentry.ClientOptions{
		Dsn: cfg.dsn, Environment: cfg.ambiente, Release: cfg.release,
		Transport: transport, BeforeSend: limpar,
		Integrations: func([]sentry.Integration) []sentry.Integration {
			return []sentry.Integration{sentryotel.NewOtelIntegration()}
		},
	})
	if err != nil {
		return nil, errors.New("NITROUS_SENTRY_DSN inválida")
	}
	opts := []sdktrace.TracerProviderOption{
		sdktrace.WithSampler(sdktrace.TraceIDRatioBased(cfg.amostragem)),
		sdktrace.WithResource(resource.NewSchemaless(
			attribute.String("service.name", "nitrous-api"),
			attribute.String("service.version", client.Options().Release),
			attribute.String("deployment.environment.name", cfg.ambiente),
		)),
	}
	if cfg.amostragem > 0 {
		exporter, err := sentryotlp.NewTraceExporter(ctx, cfg.dsn)
		if err != nil {
			client.Close()
			return nil, errors.New("não foi possível iniciar o exportador OpenTelemetry do Sentry")
		}
		opts = append(opts, sdktrace.WithBatcher(exporter))
	}
	return &Observ{client: client, traces: sdktrace.NewTracerProvider(opts...), monitores: cfg.monitores}, nil
}

func (o *Observ) Fechar() error {
	if o == nil {
		return nil
	}
	defer o.client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := o.traces.Shutdown(ctx)
	if !o.client.Flush(2 * time.Second) {
		return errors.Join(err, errors.New("tempo esgotado ao enviar eventos ao Sentry"))
	}
	return err
}

type observKey struct{}
type consumidorKey struct{}

// ComConsumidor identifica o consumidor registrado no código.
func ComConsumidor(ctx context.Context, nome string) context.Context {
	if o, _ := ctx.Value(observKey{}).(*Observ); o == nil {
		return ctx
	}
	return context.WithValue(ctx, consumidorKey{}, nome)
}

func (o *Observ) Contexto(ctx context.Context) context.Context {
	if o == nil {
		return ctx
	}
	return context.WithValue(ctx, observKey{}, o)
}

func Falha(ctx context.Context, operacao string, err error) {
	o, _ := ctx.Value(observKey{}).(*Observ)
	if o != nil && err != nil && !errors.Is(err, context.Canceled) {
		o.capturar(ctx, operacao, err, sentry.LevelError)
	}
}

// Aviso reporta ao Sentry, em nível warning, uma condição operacional que alguém precisa resolver (certificado vencido, CNPJ de outro
// cadastro...). A agregação é por empresa, loja e tipo: quem chama limita a frequência (uma vez por dia por loja).
func Aviso(ctx context.Context, operacao, tipo string, err error) {
	o, _ := ctx.Value(observKey{}).(*Observ)
	if o == nil || err == nil || errors.Is(err, context.Canceled) {
		return
	}
	ids := authctx.Atual(ctx)
	o.capturar(ctx, operacao, err, sentry.LevelWarning, tipo, ids.TenantID.String(), ids.LojaID.String())
}

func Panico(ctx context.Context, operacao string, valor any) {
	if o, _ := ctx.Value(observKey{}).(*Observ); o != nil {
		o.capturar(ctx, operacao, valor, sentry.LevelFatal)
	}
}

func (o *Observ) capturar(ctx context.Context, operacao string, causa any, nivel sentry.Level, agrupar ...string) {
	event := sentry.NewEvent()
	event.Level = nivel
	event.Transaction = operacao
	event.Fingerprint = append([]string{"{{ default }}", operacao}, agrupar...)
	event.Tags = map[string]string{"release": o.client.Options().Release}
	if consumidor, _ := ctx.Value(consumidorKey{}).(string); consumidor != "" {
		event.Tags["consumidor"] = consumidor
	}
	if id := reqid.De(ctx); id != "" {
		event.Tags["request_id"] = id
	}
	ids := authctx.Atual(ctx)
	if req, _ := ctx.Value(httpKey{}).(*idsHTTP); req != nil && ids.TenantID == uuid.Nil {
		ids = authctx.Principal{TenantID: req.tenant, LojaID: req.loja, UserID: req.usuario}
	}
	for chave, id := range map[string]uuid.UUID{"tenant_id": ids.TenantID, "loja_id": ids.LojaID, "usuario_id": ids.UserID} {
		if id != uuid.Nil {
			event.Tags[chave] = id.String()
		}
	}
	// Erros, valores de pânico e logs podem carregar nomes ou segredos arbitrários.
	// Envia o tipo e a pilha, com uma descrição da operação definida no código.
	if err, ok := causa.(error); ok && nivel == sentry.LevelError {
		event.SetException(err, 10)
		for i := range event.Exception {
			event.Exception[i].Value = operacao
			event.Exception[i].Stacktrace = nil
		}
		event.Exception[len(event.Exception)-1].Stacktrace = sentry.NewStacktrace()
	} else {
		event.Exception = []sentry.Exception{{
			Type: fmt.Sprintf("%T", causa), Value: operacao, Stacktrace: sentry.NewStacktrace(),
		}}
	}
	o.client.CaptureEvent(event, &sentry.EventHint{Context: ctx}, sentry.NewScope())
}
