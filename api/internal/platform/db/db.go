// Package db abre as conexões e garante que toda operação de negócio rode dentro do tenant certo (RLS).
package db

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	neturl "net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/observ"
)

type DB struct {
	App *pgxpool.Pool // papel nitrous_app: RLS sempre ativo
	Sys *pgxpool.Pool // papel nitrous_sys (sem superusuário, sujeito ao RLS): só os fluxos sem tenant (login, OAuth, chaves de API, links públicos)
}

// PapelSys é o papel do banco que o pool Sys usa. As migrations dão a ele só o que esses fluxos precisam.
const PapelSys = "nitrous_sys"

// MaxConnsSys é o tamanho PADRÃO do pool Sys: a URL com pool_max_conns vence; sem ela, vale este número.
// Ele limita o pool Sys. Ele atende a leitura de acesso de cada requisição autenticada (uma consulta curta,
// sem transação) e o login/OAuth/links públicos; 20 conexões sobram para a carga de uma empresa média e, somadas às do
// pool da aplicação, cabem folgadas nas 100 conexões padrão do Postgres. Veja docs/PRODUCAO.md.
const MaxConnsSys = 20

// Open abre os dois pools. Sem lim valem os LimitesPadrao (ROB-23); o main passa os da configuração.
func Open(ctx context.Context, appURL, sysURL string, lim ...Limites) (*DB, error) {
	l := LimitesPadrao()
	if len(lim) > 0 {
		l = lim[0]
	}
	app, err := abrir(ctx, appURL, 0, l)
	if err != nil {
		return nil, fmt.Errorf("conectar (app): %w", err)
	}
	sys, err := abrir(ctx, sysURL, MaxConnsSys, l)
	if err != nil {
		return nil, fmt.Errorf("conectar (sys): %w", err)
	}
	return &DB{App: app, Sys: sys}, nil
}

// Aguardar tenta conectar em url até o banco responder ou o limite acabar. Na subida conjunta (primeiro deploy,
// reinício da VPS) o Postgres pode ainda estar inicializando; sem isso a API morreria na primeira tentativa.
func Aguardar(ctx context.Context, url string, limite time.Duration) error {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return err
	}
	fim := time.Now().Add(limite)
	for {
		tent, cancel := context.WithTimeout(ctx, 3*time.Second)
		conn, err := pgx.ConnectConfig(tent, cfg)
		if err == nil {
			err = conn.Ping(tent)
			conn.Close(context.Background())
		}
		cancel()
		if err == nil {
			return nil
		}
		if time.Now().Add(2 * time.Second).After(fim) {
			return fmt.Errorf("banco não respondeu em %s: %w", limite, err)
		}
		if err := espera.Dormir(ctx, 2*time.Second); err != nil {
			return err
		}
	}
}

// abrir cria o pool com as sessões no horário de Brasília: current_date e timestamptz::date seguem o dia da loja,
// não o de UTC (depois das 21h, em UTC já é amanhã).
// maxConns > 0 é o tamanho máximo padrão do pool (0 mantém o padrão do pgx); pool_max_conns na URL sempre vence.
// Os limites de ROB-23 (statement_timeout etc.) entram em RuntimeParams, valendo em toda conexão do pool.
func abrir(ctx context.Context, url string, maxConns int32, lim Limites) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	if maxConns > 0 && !temPoolMaxConns(url) {
		cfg.MaxConns = maxConns
	}
	cfg.ConnConfig.RuntimeParams["timezone"] = "America/Sao_Paulo"
	lim.aplicar(cfg.ConnConfig.RuntimeParams)
	return pgxpool.NewWithConfig(ctx, cfg)
}

// temPoolMaxConns diz se a URL (postgres:// ou texto chave=valor) traz pool_max_conns como opção, e não dentro de uma
// senha ou de outro valor.
func temPoolMaxConns(u string) bool {
	if strings.HasPrefix(u, "postgres://") || strings.HasPrefix(u, "postgresql://") {
		pu, err := neturl.Parse(u)
		return err == nil && pu.Query().Has("pool_max_conns")
	}
	for _, t := range strings.Fields(u) {
		if strings.HasPrefix(t, "pool_max_conns=") {
			return true
		}
	}
	return false
}

func (d *DB) Close() { d.App.Close(); d.Sys.Close() }

func (d *DB) Ping(ctx context.Context) error { return d.App.Ping(ctx) }

// Migrate aplica as migrations embutidas usando a conexão de administrador.
func Migrate(ctx context.Context, adminURL string, fs embed.FS) error {
	cfg, err := pgx.ParseConfig(adminURL)
	if err != nil {
		return err
	}
	sqlDB := stdlib.OpenDB(*cfg)
	defer sqlDB.Close()
	goose.SetBaseFS(fs)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	return goose.UpContext(ctx, sqlDB, ".")
}

// PrepararPapelSys liga o login do papel nitrous_sys (criado sem senha pela migration) com a senha de sysURL.
// Roda na subida da API, com a conexão de administrador, depois das migrations: instalação nova ou antiga fica
// pronta só com NITROUS_DATABASE_SYS_URL definida, e trocar a senha no segredo basta para rotacioná-la.
func PrepararPapelSys(ctx context.Context, adminURL, sysURL string) error {
	u, err := pgx.ParseConfig(sysURL)
	if err != nil {
		return fmt.Errorf("NITROUS_DATABASE_SYS_URL: %w", err)
	}
	if u.User != PapelSys {
		return fmt.Errorf("NITROUS_DATABASE_SYS_URL: o usuário precisa ser %q (atual: %q)", PapelSys, u.User)
	}
	if u.Password == "" {
		return errors.New("NITROUS_DATABASE_SYS_URL: informe a senha do papel " + PapelSys)
	}
	cfg, err := pgx.ParseConfig(adminURL)
	if err != nil {
		return err
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	var cmd string
	if err := conn.QueryRow(ctx, `SELECT format('ALTER ROLE %I WITH LOGIN PASSWORD %L', $1::text, $2::text)`, PapelSys, u.Password).Scan(&cmd); err != nil {
		return err
	}
	// O papel é do cluster inteiro: duas APIs (ou suítes de teste) subindo juntas disputam a mesma linha de pg_authid
	// e o Postgres responde "tuple concurrently updated". O comando é idempotente, então basta tentar de novo.
	for tentativa := 1; ; tentativa++ {
		_, err = conn.Exec(ctx, cmd)
		if err == nil || tentativa == 8 || !strings.Contains(err.Error(), "tuple concurrently updated") { //texto:ok XX000 do Postgres, sem código próprio
			return err
		}
		if err := espera.Dormir(ctx, time.Duration(tentativa*50)*time.Millisecond); err != nil {
			return err
		}
	}
}

// AppTx executa fn numa transação do papel da aplicação SEM principal: quem chama é responsável por definir
// app.tenant_id (só o cadastro de empresa nova faz isso). O RLS continua valendo.
func (d *DB) AppTx(ctx context.Context, fn func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, d.App, semPrincipal(ctx), func(tx pgx.Tx) error { return translate(fn(tx)) })
}

// Tx executa fn numa transação do papel da aplicação com o tenant do principal da requisição.
// Sem principal não há tenant, e o RLS devolve zero linhas — falha segura.
func (d *DB) Tx(ctx context.Context, fn func(pgx.Tx) error) error {
	return d.tenantTx(ctx, pgx.TxOptions{}, fn)
}

// TxRegistrando é a Tx para quem não pode devolver o erro ao usuário (soltar a reserva de uma nota, gravar a auditoria depois de
// uma chamada externa): igual a Tx, mas quando a transação falha registra a falha (observ.Falha e slog.Error, uma vez) com o nome da
// operação e devolve o erro. O chamador ainda decide o que fazer com ele (avisar o usuário, tentar de novo); jogá-lo fora com
// `_ = db.Tx(` esconde a gravação perdida (ROB-63).
func (d *DB) TxRegistrando(ctx context.Context, operacao string, fn func(pgx.Tx) error) error {
	err := d.Tx(ctx, fn)
	registrarFalha(ctx, operacao, err)
	return err
}

// registrarFalha manda a falha ao Sentry (observ.Falha, que ignora cancelamento) e ao log estruturado. Sem erro, não faz nada.
func registrarFalha(ctx context.Context, operacao string, err error) {
	if err == nil {
		return
	}
	observ.Falha(ctx, operacao, err)
	slog.ErrorContext(ctx, "gravação perdida", "acao", operacao, "err", err)
}

// TxSemJIT é a Tx com o JIT desligado no mesmo comando que abre a sessão da empresa: o efeito de SemJIT sem a ida a mais ao banco,
// para as listas que são abertas o tempo todo (BUSCA-75B).
func (d *DB) TxSemJIT(ctx context.Context, fn func(pgx.Tx) error) error {
	return d.tenantTx(ctx, pgx.TxOptions{}, fn, "set_config('jit', 'off', true)")
}

// LeituraConsistente lê dados e versões no mesmo snapshot, sem bloquear gravações.
func (d *DB) LeituraConsistente(ctx context.Context, fn func(pgx.Tx) error) error {
	return d.tenantTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, fn)
}

// TxSnapshot é a Tx que lê tudo no mesmo snapshot (REPEATABLE READ) e grava: quem calcula e depois escreve com base no que leu (o
// fechamento de comissões) não mistura versões de uma venda alterada no meio. Outra transação que grave a mesma linha depois do
// snapshot derruba esta com serialização (EhFalhaDeSerializacao): quem usa tenta de novo, com um snapshot novo.
func (d *DB) TxSnapshot(ctx context.Context, fn func(pgx.Tx) error) error {
	return d.tenantTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, fn)
}

// EhFalhaDeSerializacao diz se err pede para refazer a transação inteira (serialização ou deadlock).
func EhFalhaDeSerializacao(err error) bool { return Violou(err, PGFalhaSerializacao, PGDeadlock) }

// TxSnapshotRepetindo é a TxSnapshot que se refaz, com um snapshot novo e uma espera crescente, quando a transação cai por
// serialização ou deadlock (EhFalhaDeSerializacao); fn roda do zero a cada tentativa e não pode ter efeito fora da transação.
// Esgotadas as tentativas, devolve um Conflict («tente de novo») em vez de deixar o erro do Postgres virar 500. Qualquer outro
// erro sai na hora, sem nova tentativa. Quem serializa escritores concorrentes deve gravar numa linha de trava (veja NextCodigo)
// como PRIMEIRA instrução de fn: o snapshot é anterior ao lock, então só uma gravação sobre a mesma linha derruba quem esperou.
func (d *DB) TxSnapshotRepetindo(ctx context.Context, tentativas int, fn func(pgx.Tx) error) error {
	var err error
	for i := 0; i < max(tentativas, 1); i++ {
		if i > 0 { // espera crescente com um pouco de acaso, para os concorrentes não voltarem juntos
			base := time.Duration(i) * 40 * time.Millisecond
			if e := espera.Dormir(ctx, base+rand.N(base)); e != nil {
				return e
			}
		}
		if err = d.TxSnapshot(ctx, fn); !EhFalhaDeSerializacao(err) {
			return err
		}
	}
	return apperr.Conflict("Outra operação alterou os mesmos dados simultaneamente. Tente novamente em instantes.")
}

// tenantTx abre a transação da empresa; ajustes são chamadas a set_config, constantes do código, que vão no mesmo comando.
func (d *DB) tenantTx(ctx context.Context, opts pgx.TxOptions, fn func(pgx.Tx) error, ajustes ...string) error {
	p, ok := authctx.From(ctx)
	if !ok {
		return apperr.Unauthorized("Sessão não encontrada.")
	}
	if p.Suporte != nil {
		opts.AccessMode = pgx.ReadOnly // CD-17: segunda barreira do acesso de suporte
	}
	return pgx.BeginTxFunc(ctx, d.App, opts, func(tx pgx.Tx) error {
		sessao := "SELECT set_config('app.tenant_id', $1, true), set_config('app.user_id', $2, true), set_config('pg_trgm.word_similarity_threshold', $3, true)"
		for _, a := range ajustes {
			sessao += ", " + a
		}
		// x:ok sql: só constantes do pacote; os valores vão em $n
		if _, err := tx.Exec(ctx, sessao, p.TenantID.String(), p.AtorID().String(), busca.LimiarBase); err != nil {
			return err
		}
		return translate(fn(tx))
	})
}

// SysTx executa fn como nitrous_sys: sem superusuário e sem BYPASSRLS, só enxerga entre empresas o que as policies
// sys_* da migration liberam. Use só onde ainda não existe tenant; tabela nova exige grant e policy explícitos.
func (d *DB) SysTx(ctx context.Context, fn func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, d.Sys, semPrincipal(ctx), func(tx pgx.Tx) error { return translate(fn(tx)) })
}

// semPrincipal são as opções das transações que não definem tenant: só de leitura quando quem pede é o acesso de suporte (CD-17).
func semPrincipal(ctx context.Context) pgx.TxOptions {
	if authctx.Atual(ctx).Suporte != nil {
		return pgx.TxOptions{AccessMode: pgx.ReadOnly}
	}
	return pgx.TxOptions{}
}

// translate converte erros conhecidos do Postgres em erros de domínio.
func translate(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound("Registro")
	}
	if Violou(err, PGSomenteLeitura) {
		return apperr.ForbiddenCode("suporte-somente-leitura", "Acesso de suporte: somente leitura. Nada foi alterado.")
	}
	if ViolouUnica(err) {
		return apperr.Conflict("Já existe um registro com esses dados.")
	}
	if e := estouroDeLimite(err); e != nil {
		return e
	}
	if Violou(err, PGChaveEstrangeira) {
		return apperr.Conflict("Este registro está vinculado a outros e não pode ser alterado dessa forma.")
	}
	return err
}

type chaveSimulacao struct{}

// Simulacao faz NextCodigo não tocar nos contadores reais: devolve números de uma faixa que nenhum cadastro real alcança,
// contando na memória. Serve às prévias que gravam e desfazem (migração de dados) sem travar a numeração de quem usa o sistema.
type Simulacao struct {
	mu sync.Mutex
	n  map[string]int64
}

const faixaSimulada = 1_000_000_000 // 10 dígitos: cabe nos códigos de barras gerados (prefixo + %010d)

// ComSimulacao devolve o contexto em que NextCodigo é simulado.
func ComSimulacao(ctx context.Context) context.Context {
	return context.WithValue(ctx, chaveSimulacao{}, &Simulacao{n: map[string]int64{}})
}

// NextCodigo devolve o próximo código sequencial de uma entidade dentro do tenant.
func NextCodigo(ctx context.Context, tx pgx.Tx, entidade string) (int64, error) {
	if sim, ok := ctx.Value(chaveSimulacao{}).(*Simulacao); ok {
		sim.mu.Lock()
		defer sim.mu.Unlock()
		sim.n[entidade]++
		return faixaSimulada + sim.n[entidade], nil
	}
	var v int64
	err := tx.QueryRow(ctx, `INSERT INTO contadores (tenant_id, entidade, valor) VALUES (app_tenant(), $1, 1)
		ON CONFLICT (tenant_id, entidade) DO UPDATE SET valor = contadores.valor + 1 RETURNING valor`, entidade).Scan(&v)
	return v, err
}

// NextCodigos reserva n códigos seguidos de uma entidade numa ida só ao banco e devolve o primeiro (primeiro..primeiro+n-1).
// Usado pelas gravações em lote; a trava do contador dura até o fim da transação, então o lote tem de ser curto.
func NextCodigos(ctx context.Context, tx pgx.Tx, entidade string, n int) (int64, error) {
	if n <= 0 {
		return 0, nil
	}
	if sim, ok := ctx.Value(chaveSimulacao{}).(*Simulacao); ok {
		sim.mu.Lock()
		defer sim.mu.Unlock()
		primeiro := faixaSimulada + sim.n[entidade] + 1
		sim.n[entidade] += int64(n)
		return primeiro, nil
	}
	var ultimo int64
	err := tx.QueryRow(ctx, `INSERT INTO contadores (tenant_id, entidade, valor) VALUES (app_tenant(), $1, $2)
		ON CONFLICT (tenant_id, entidade) DO UPDATE SET valor = contadores.valor + $2 RETURNING valor`, entidade, n).Scan(&ultimo)
	return ultimo - int64(n) + 1, err
}
