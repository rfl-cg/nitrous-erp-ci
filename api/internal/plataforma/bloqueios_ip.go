package plataforma

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
)

// ---------- Bloqueio de endereço (CD-45) ----------
// A lista vem de um cache curto: a requisição comum não consulta o banco. Duas travas impedem que o dono se tranque fora: a variável
// NITROUS_BLOQUEIO_IP_DESLIGADO desliga tudo, e as rotas atendidas pelo host do console nunca são recusadas. Falha ao ler a lista
// deixa a requisição passar (e vai para o log); nunca o contrário.

const (
	validadeBloqueios  = 20 * time.Second
	prazoLeituraBloqio = 2 * time.Second
	msgEnderecoRecusad = "O acesso deste endereço ao sistema está bloqueado. Fale com o suporte do Nitrous."
)

type redeBloqueada struct {
	rede   netip.Prefix
	expira *time.Time
}

// BloqueioIP é a guarda de endereço do servidor inteiro (API, MCP e app web). Nasce antes do service porque o roteador monta os
// middlewares primeiro.
type BloqueioIP struct {
	db        *db.DB
	desligado bool
	console   string // host do console; vazio em dev e testes
	// agora é o relógio (o do service, quando ligado).
	agora func() time.Time

	mu      sync.Mutex
	redes   []redeBloqueada
	lidoEm  time.Time
	geracao int
	// leituras conta as idas ao banco: os testes provam que a requisição comum não faz nenhuma.
	leituras atomic.Int64
}

// NovoBloqueioIP monta a guarda; sem nenhum bloqueio gravado ela não faz diferença nenhuma.
func NovoBloqueioIP(d *db.DB, cfg config.Console) *BloqueioIP {
	return &BloqueioIP{db: d, desligado: cfg.BloqueioIPDesligado, console: cfg.Host, agora: time.Now}
}

// Leituras é quantas vezes a lista foi lida do banco.
func (b *BloqueioIP) Leituras() int64 { return b.leituras.Load() }

func (b *BloqueioIP) invalidar() {
	b.mu.Lock()
	b.lidoEm = time.Time{}
	b.geracao++
	b.mu.Unlock()
}

func (b *BloqueioIP) lista(ctx context.Context) []redeBloqueada {
	agora := b.agora()
	b.mu.Lock()
	if !b.lidoEm.IsZero() && agora.Sub(b.lidoEm) >= 0 && agora.Sub(b.lidoEm) < validadeBloqueios {
		r := b.redes
		b.mu.Unlock()
		return r
	}
	// quem chega enquanto esta lê usa a lista anterior: uma ida ao banco por prazo, e não uma por requisição
	b.lidoEm = agora
	geracao := b.geracao
	b.mu.Unlock()

	redes, err := b.ler(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "bloqueio de endereço: a lista não pôde ser lida e as requisições seguem liberadas", "err", err)
		redes = nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.geracao == geracao {
		b.redes = redes
	}
	return redes
}

func (b *BloqueioIP) ler(ctx context.Context) ([]redeBloqueada, error) {
	b.leituras.Add(1)
	ctx, cancela := context.WithTimeout(context.WithoutCancel(ctx), prazoLeituraBloqio)
	defer cancela()
	var out []redeBloqueada
	rows, err := b.db.Sys.Query(ctx, `SELECT rede::text, expira_em FROM plataforma_bloqueios WHERE removido_em IS NULL`)
	if err != nil {
		return nil, err
	}
	var texto string
	var expira *time.Time
	_, err = pgx.ForEachRow(rows, []any{&texto, &expira}, func() error {
		p, err := netip.ParsePrefix(texto)
		if err != nil {
			return err
		}
		out = append(out, redeBloqueada{p, expira})
		return nil
	})
	return out, err
}

// enderecoDe lê o endereço que o httpapi.ClientIP resolveu (atrás do proxy confiável, o do cliente; senão, o da conexão).
func enderecoDe(remoto string) (netip.Addr, bool) {
	if h, _, err := net.SplitHostPort(remoto); err == nil {
		remoto = h
	}
	ip, err := netip.ParseAddr(remoto)
	if err != nil {
		return netip.Addr{}, false
	}
	return ip.Unmap().WithZone(""), true
}

func (b *BloqueioIP) bloqueado(ctx context.Context, remoto string) bool {
	ip, ok := enderecoDe(remoto)
	if !ok {
		return false
	}
	agora := b.agora()
	for _, r := range b.lista(ctx) {
		if r.rede.Contains(ip) && (r.expira == nil || agora.Before(*r.expira)) {
			return true
		}
	}
	return false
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
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{"type": "/problemas/endereco-bloqueado", "title": http.StatusText(http.StatusForbidden),
			"status": http.StatusForbidden, "detail": msgEnderecoRecusad})
	})
}

// ComBloqueios liga a guarda de endereço ao service: o mesmo relógio e a lista renovada na hora quando o dono muda.
func (s *Service) ComBloqueios(b *BloqueioIP) *Service {
	s.ips = b
	b.agora = func() time.Time { return s.Now() }
	return s
}

// LeiturasDosBloqueios é quantas vezes a lista de endereços foi lida do banco (os testes provam que a requisição comum não consulta).
func (s *Service) LeiturasDosBloqueios() int64 {
	if s.ips == nil {
		return 0
	}
	return s.ips.Leituras()
}
