// Comando único da API do Nitrous ERP.
//
//	nitrous            sobe o servidor (aplica migrations antes)
//	nitrous migrate    só aplica migrations
//	nitrous healthcheck consulta o /healthz do servidor local (HEALTHCHECK da imagem)
//	nitrous email-teste --para <e-mail> envia um teste pelo SMTP da plataforma
//	nitrous recifrar [--simular]  passa os segredos cifrados para a chave atual do cofre (SEG-16)
//	nitrous storage-copia [--simular] [--verificar] copia os arquivos do disco para o bucket S3/R2 (idempotente, confere SHA-256)
//	nitrous openapi    imprime o OpenAPI 3.1 (para gerar o cliente TypeScript)
//	nitrous openapi-check <base.json>  falha se o OpenAPI do código quebra a spec base (API-01)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"nitrous/api/internal/app"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acessolog"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/openapidiff"
	"nitrous/api/internal/platform/registro"
	"nitrous/api/internal/platform/sincronia"
	"nitrous/api/internal/platform/webpush"
	"nitrous/api/migrations"
)

func main() {
	slog.SetDefault(slog.New(registro.Novo(slog.NewJSONHandler(os.Stdout, nil))))
	if err := run(); err != nil {
		slog.Error("falha", "err", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) > 1 && os.Args[1] == "reportar-backup" {
		return reportarBackup(os.Args[2:])
	}
	if len(os.Args) > 1 && os.Args[1] == "conferir-config" {
		return conferirConfig(os.Args[2:], os.Stdout)
	}
	if len(os.Args) > 1 && os.Args[1] == "vapid" { // LX-12: gera o par de chaves do Web Push para o deploy/.env
		pub, priv, err := webpush.GerarChaves()
		if err != nil {
			return err
		}
		fmt.Printf("NITROUS_VAPID_PUBLIC=%s\nNITROUS_VAPID_PRIVATE=%s\n", pub, priv)
		return nil
	}
	if len(os.Args) > 1 && os.Args[1] == "storage-copia" {
		// Só as variáveis do bucket: roda num contêiner descartável, sem o resto da configuração de produção.
		cfg := config.Load()
		if err := cfg.ValidarS3(); err != nil {
			return fmt.Errorf("configuração inválida:\n%w", err)
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return storageCopia(ctx, cfg, os.Args[2:])
	}
	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("configuração inválida:\n%w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	if cmd == "email-teste" {
		return emailTeste(ctx, cfg, os.Args[2:])
	}
	if cmd == "recifrar" || cmd == "segredo" {
		return recifrar(ctx, cfg, os.Args[2:])
	}
	if cmd == "healthcheck" {
		return healthcheck(ctx, cfg.HTTPAddr)
	}
	if cmd == "openapi-check" {
		return openapiCheck(os.Args[2:], cfg)
	}
	if cmd == "openapi" {
		a := app.New(cfg, &db.DB{})
		b, err := a.OpenAPI()
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}

	if err := db.Aguardar(ctx, cfg.DatabaseAdminURL, 90*time.Second); err != nil {
		return err
	}
	if err := db.Migrate(ctx, cfg.DatabaseAdminURL, migrations.FS); err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	if cmd == "migrate" {
		slog.InfoContext(ctx, "migrations aplicadas")
		return nil
	}

	if err := db.PrepararPapelSys(ctx, cfg.DatabaseAdminURL, cfg.DatabaseSysURL); err != nil {
		return fmt.Errorf("papel %s: %w", db.PapelSys, err)
	}
	d, err := db.Open(ctx, cfg.DatabaseURL, cfg.DatabaseSysURL, db.LimitesEmSegundos(cfg.DBStatementTimeoutS, cfg.DBIdleTxTimeoutS, cfg.DBLockTimeoutS))
	if err != nil {
		return err
	}
	defer d.Close()

	obs, err := observ.Abrir(ctx, cfg.Env)
	if err != nil {
		return err
	}
	defer func() {
		if err := obs.Fechar(); err != nil {
			slog.WarnContext(ctx, "observabilidade: falha no encerramento", "err", err)
		}
	}()
	ctx = obs.Contexto(ctx)
	a := app.NewComObservabilidade(cfg, d, obs)
	// IBS/CBS: carrega a referência com o pool vazio; sob demanda, a primeira nota disputaria uma conexão extra com a própria transação.
	if err := a.Fiscal.AquecerReferenciaRTC(ctx); err != nil {
		slog.WarnContext(ctx, "fiscal: referência do IBS/CBS não carregou na subida; carrega na primeira nota", "err", err)
	}
	// ROB-26: toda rotina de fundo entra no grupo que o desligamento espera (o nome é o slug do monitor do Sentry quando houver);
	// a guarda TestArquiteturaDesligamentoEsperaAsRotinas reprova um Iniciar… fora de grupo.Adicionar.
	var grupo jobs.Grupo
	ctx = jobs.ComAcompanhamento(ctx, a.Plataforma) // ALE-71A: o console cobra a rotina que não roda
	grupo.Adicionar("avisos-email", a.Avisos.Iniciar(ctx))
	grupo.Adicionar("notificacoes-email", a.Notificacoes.Iniciar(ctx)) // NOT-04
	grupo.Adicionar("resumo-diario", a.IAResumo.Iniciar(ctx))
	grupo.Adicionar("relatorios-agendados", a.RelAgendados.Iniciar(ctx))
	grupo.Adicionar("google-agenda", a.Google.Iniciar(ctx)) // CON-08
	grupo.Adicionar("marketing-fila", a.Marketing.Iniciar(ctx))
	grupo.Adicionar("marketing-jornadas", a.Marketing.IniciarJornadas(ctx)) // CRM-G13
	grupo.Adicionar("pacote-contador", a.Pacote.Iniciar(ctx))
	grupo.Adicionar("crm-cadencias", a.Rotas.IniciarCadencias(ctx))  // CRM-G04
	grupo.Adicionar("exportacao-empresa", a.Exportacao.Iniciar(ctx)) // EXP-01
	grupo.Adicionar("agenda-lembretes", a.Agenda.Iniciar(ctx))
	grupo.Adicionar("estoque-lista-espera", a.Estoque.IniciarEspera(ctx)) // EST-08
	grupo.Adicionar("bancos-api", a.Financeiro.IniciarBancosAPI(ctx))
	// ENT-10: retoma os avisos de saída perdidos
	a.Fiscal.PararLotesCom(ctx) // ROB-13: o lote de notas em segundo plano acorda e fica «interrompido» no desligamento
	grupo.Adicionar("entregas-retomadas", a.Entregas.IniciarRetomadas(ctx))
	grupo.Adicionar("mercado-pago", a.Financeiro.IniciarMercadoPago(ctx))
	grupo.Adicionar("cartoes", a.Financeiro.IniciarCartoes(ctx))
	grupo.Adicionar("aprovacoes-prazos", a.Aprovacao.Iniciar(ctx))     // PERM-13
	grupo.Adicionar("delegacoes-avisos", a.IAM.IniciarDelegacoes(ctx)) // PERM-25
	grupo.Adicionar("limites-reconciliar", a.Vendas.IniciarReconciliacaoLimites(ctx))
	grupo.Adicionar("sefaz-consulta-agendada", a.Fiscal.IniciarConsultaAgendada(ctx, time.Duration(cfg.DFeIntervaloMin)*time.Minute))
	grupo.Adicionar("eventos-despachante", a.Eventos.Iniciar(ctx))
	grupo.Adicionar("mensageria-envio", a.Mensageria.Iniciar(ctx))
	grupo.Adicionar("telegram", a.Telegram.Iniciar(ctx))                  // CON-11
	grupo.Adicionar("correio-agendadas", a.Correio.IniciarAgendadas(ctx)) // CD-35
	grupo.Adicionar("canais", a.Canais.Iniciar(ctx))
	grupo.Adicionar("liberacao-observacoes", a.Liberacao.Iniciar(ctx)) // SAAS-02
	grupo.Adicionar("atendente-conversa", a.Atendente.Iniciar(ctx))    // CO-04: limpa o estado em memória da conversa pelo WhatsApp
	registroRetencao, err := a.Retencao(cfg, d)                        // DB-01: o agendador único das rotinas de retenção
	if err != nil {
		return err
	}
	grupo.Adicionar("retencao", registroRetencao.Iniciar(ctx))
	grupo.Adicionar("acesso-sombra", acesso.IniciarSombra(ctx, d))                // PERM-02: grava as divergências do modo sombra (amostra)
	grupo.Adicionar("acesso-log", acessolog.Iniciar(ctx, d))                      // PERM-27: grava a fila da trilha de acesso (ver, listar, negado)
	grupo.Adicionar("acesso-log-manutencao", acessolog.IniciarManutencao(ctx, d)) // PERM-27: partições e âncoras
	grupo.Adicionar("seguranca-emergencias", a.Seguranca.IniciarEmergencias(ctx)) // PERM-26: vence a emergência e cobra a revisão
	grupo.Adicionar("seguranca-anomalias", a.Seguranca.IniciarAnomalias(ctx))     // PERM-28: avalia as anomalias e calcula as bases
	grupo.Adicionar("horario-encerramento", a.IAM.IniciarEncerramento(ctx))
	grupo.Adicionar("console-coleta", a.Plataforma.Iniciar(ctx))
	grupo.Adicionar("console-status", a.Plataforma.IniciarStatus(ctx))   // CD-19
	grupo.Adicionar("console-suporte", a.Plataforma.IniciarSuporte(ctx)) // CD-17
	grupo.Adicionar("antecipacao-vencida", a.Estoque.IniciarAntecipacaoVencida(ctx))
	sincronia.Verificar(ctx, d) // o cursor do delta do campo precisa enxergar as transações abertas; se não enxergar, loga o erro e usa folga grande
	srv := &http.Server{Addr: cfg.HTTPAddr, Handler: a.Router, ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 2 * time.Minute, IdleTimeout: 120 * time.Second} // ROB-23: sem WriteTimeout global (exportações grandes)
	encerrado := make(chan struct{})
	jobs.Go(ctx, "api: desligamento", func() {
		defer close(encerrado)
		<-ctx.Done()
		// ctx já foi cancelado aqui; WithoutCancel mantém o observ e dá um prazo novo
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
		if nomes := grupo.Aguardar(shutdown); len(nomes) > 0 {
			slog.WarnContext(ctx, "desligamento: rotinas ainda rodando", "rotinas", nomes)
			// os nomes vão na operação: o Sentry troca o texto do erro pelo nome da operação (privacidade)
			observ.Falha(shutdown, "desligamento: "+strings.Join(nomes, ", "), fmt.Errorf("rotinas ainda rodando no fim do prazo: %s", strings.Join(nomes, ", ")))
		}
		a.Aprovacao.AguardarEnvios(shutdown) // depois das requisições e rotinas: ninguém mais começa um envio
	})
	slog.InfoContext(ctx, "api no ar", "addr", cfg.HTTPAddr, "env", cfg.Env)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-encerrado
	return nil
}

// openapiCheck (API-01) compara o OpenAPI gerado pelo código com a spec base
// (o packages/api-client/openapi.json da main). Quebra reprova; adição passa.
// OPENAPI_ACEITAR_QUEBRA=1 aceita a quebra (só avisa).
func openapiCheck(args []string, cfg config.Config) error {
	if len(args) != 1 {
		return errors.New("uso: nitrous openapi-check <spec-base.json>")
	}
	base, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}
	atual, err := app.New(cfg, &db.DB{}).OpenAPI()
	if err != nil {
		return err
	}
	quebras, err := openapidiff.Comparar(base, atual)
	if err != nil {
		return err
	}
	if len(quebras) == 0 {
		fmt.Println("OpenAPI: nenhuma quebra de compatibilidade")
		return nil
	}
	for _, q := range quebras {
		fmt.Println("QUEBRA:", q)
	}
	if os.Getenv("OPENAPI_ACEITAR_QUEBRA") == "1" {
		fmt.Printf("OpenAPI: %d quebra(s) ACEITA(S) por OPENAPI_ACEITAR_QUEBRA=1\n", len(quebras))
		return nil
	}
	fmt.Println("Para aceitar uma quebra proposital: rode com OPENAPI_ACEITAR_QUEBRA=1, atualize o snapshot (pnpm gen:api) e")
	fmt.Println("registre no commit a linha 'Quebra de API aceita: <motivo>'.")
	return fmt.Errorf("%d quebra(s) de compatibilidade no OpenAPI", len(quebras))
}
