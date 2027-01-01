// Package limite limita tentativas (por chave, em janela deslizante) e execuções simultâneas.
// Tudo fica em memória: a produção roda uma instância só (veja docs/PRODUCAO.md). Com mais de uma
// instância, cada uma conta por conta própria e o limite efetivo passa a ser N vezes maior.
package limite

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"nitrous/api/internal/platform/reqid"
)

// Limitador conta eventos por chave numa janela deslizante: no máximo max eventos dentro de cada janela.
type Limitador struct {
	Agora func() time.Time // relógio; nos testes pode ser trocado

	// Teto limita quantas chaves ficam na memória (0 = sem teto). Ao encher, as chaves de uso mais antigo saem primeiro:
	// quem inventa chaves sem parar (IPs, e-mails) não faz a memória crescer sem fim.
	Teto int

	max     int
	janela  time.Duration
	mu      sync.Mutex
	eventos map[string][]time.Time
	limpou  time.Time
}

func NovoLimitador(max int, janela time.Duration) *Limitador {
	return &Limitador{Agora: time.Now, max: max, janela: janela, eventos: map[string][]time.Time{}}
}

// Permitir registra uma tentativa da chave. Se a chave já usou todas as tentativas da janela, não registra
// e devolve ok=false com o tempo que falta para liberar uma tentativa.
// Consome antes de a operação rodar: tentativas paralelas não furam o limite.
func (l *Limitador) Permitir(chave string) (retry time.Duration, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	agora := l.Agora()
	l.varrer(agora)
	ev := l.recentes(chave, agora)
	if len(ev) >= l.max {
		return ev[0].Add(l.janela).Sub(agora), false
	}
	if _, existe := l.eventos[chave]; !existe && l.Teto > 0 && len(l.eventos) >= l.Teto {
		l.despejar()
	}
	l.eventos[chave] = append(ev, agora)
	return 0, true
}

// Devolver desfaz a última tentativa registrada da chave: para quem limita só as tentativas erradas (o Permitir reserva antes, para
// tentativas paralelas não furarem o limite, e o acerto devolve a reserva).
func (l *Limitador) Devolver(chave string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if ev := l.eventos[chave]; len(ev) > 0 {
		l.eventos[chave] = ev[:len(ev)-1]
	}
}

// Restam diz quantas tentativas a chave ainda tem na janela (sem registrar nenhuma).
func (l *Limitador) Restam(chave string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return max(0, l.max-len(l.recentes(chave, l.Agora())))
}

// Zerar esquece as tentativas da chave (ex.: login com a senha certa).
func (l *Limitador) Zerar(chave string) {
	l.mu.Lock()
	delete(l.eventos, chave)
	l.mu.Unlock()
}

// ZerarPrefixo esquece as tentativas de todas as chaves que começam com o prefixo (ex.: "e-mail|" de todos os IPs).
func (l *Limitador) ZerarPrefixo(prefixo string) {
	l.mu.Lock()
	for k := range l.eventos {
		if strings.HasPrefix(k, prefixo) {
			delete(l.eventos, k)
		}
	}
	l.mu.Unlock()
}

func (l *Limitador) recentes(chave string, agora time.Time) []time.Time {
	ev := l.eventos[chave]
	corte := agora.Add(-l.janela)
	i := 0
	for i < len(ev) && !ev[i].After(corte) {
		i++
	}
	if i > 0 {
		ev = append([]time.Time(nil), ev[i:]...)
		if len(ev) == 0 {
			delete(l.eventos, chave)
		} else {
			l.eventos[chave] = ev
		}
	}
	return ev
}

// despejar tira o décimo mais antigo das chaves (pelo último evento), para não varrer o mapa a cada chave nova.
func (l *Limitador) despejar() {
	type kv struct {
		k string
		t time.Time
	}
	todas := make([]kv, 0, len(l.eventos))
	for k, ev := range l.eventos {
		var t time.Time
		if len(ev) > 0 {
			t = ev[len(ev)-1]
		}
		todas = append(todas, kv{k, t})
	}
	sort.Slice(todas, func(i, j int) bool { return todas[i].t.Before(todas[j].t) })
	for _, x := range todas[:max(1, len(todas)/10)] {
		delete(l.eventos, x.k)
	}
}

// Chaves diz quantas chaves estão na memória (testes).
func (l *Limitador) Chaves() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.eventos)
}

// varrer descarta as chaves vencidas, no máximo uma vez por janela, para a memória não crescer com chaves que nunca voltam.
func (l *Limitador) varrer(agora time.Time) {
	if agora.Sub(l.limpou) < l.janela {
		return
	}
	l.limpou = agora
	corte := agora.Add(-l.janela)
	for k, ev := range l.eventos {
		if len(ev) == 0 || !ev[len(ev)-1].After(corte) {
			delete(l.eventos, k)
		}
	}
}

// Semaforo limita quantas execuções pesadas (ex.: Argon2id, 19 MiB cada) rodam ao mesmo tempo.
type Semaforo chan struct{}

func NovoSemaforo(n int) Semaforo {
	if n < 1 {
		n = 1
	}
	return make(Semaforo, n)
}

// Adquirir espera uma vaga ou o fim do contexto. Quem adquire chama a função devolvida ao terminar.
func (s Semaforo) Adquirir(ctx context.Context) (func(), error) {
	select {
	case s <- struct{}{}:
		// libera é idempotente: chamar duas vezes (explícita e no defer) não pode tirar a vaga de outro nem travar no canal vazio.
		var uma sync.Once
		return func() { uma.Do(func() { <-s }) }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Segundos arredonda a espera para cima, no formato do cabeçalho Retry-After (no mínimo 1).
func Segundos(d time.Duration) int {
	s := int((d + time.Second - 1) / time.Second)
	if s < 1 {
		s = 1
	}
	return s
}

// ChaveIP devolve a chave de rede de um endereço (IPv6 agrupado pelo /64), para compor chaves de limite.
func ChaveIP(endereco string) string { return chaveIP(endereco) }

// chaveIP agrupa IPv6 pelo /64 (quem tem uma rede IPv6 troca de endereço à vontade dentro dela).
func chaveIP(remoteAddr string) string {
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	ip = ip.Unmap()
	if ip.Is6() {
		p, _ := ip.Prefix(64)
		return p.String()
	}
	return ip.String()
}

// IP limita por endereço do cliente as requisições que grupo(r) classifica (string vazia = sem limite).
// Cada grupo tem o seu contador. Deve vir depois do middleware que resolve o IP real (httpapi.ClientIP).
// Acima do limite responde 429 no formato RFC 9457, com Retry-After.
func IP(max int, janela time.Duration, grupo func(*http.Request) string) func(http.Handler) http.Handler {
	return IPComTetos(max, nil, janela, grupo)
}

// IPComTetos é o IP com teto próprio para alguns grupos: o grupo que está em tetos usa o número dele, os demais usam padrao.
// (Ex.: o /mcp, onde um agente legítimo faz muito mais chamadas por minuto do que se erra uma senha.)
func IPComTetos(padrao int, tetos map[string]int, janela time.Duration, grupo func(*http.Request) string) func(http.Handler) http.Handler {
	var mu sync.Mutex
	limitadores := map[string]*Limitador{}
	doGrupo := func(g string) *Limitador {
		mu.Lock()
		defer mu.Unlock()
		l := limitadores[g]
		if l == nil {
			m, ok := tetos[g]
			if !ok {
				m = padrao
			}
			l = NovoLimitador(m, janela)
			limitadores[g] = l
		}
		return l
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if g := grupo(r); g != "" {
				if retry, ok := doGrupo(g).Permitir(chaveIP(r.RemoteAddr)); !ok {
					Responder429(w, retry)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Responder429 escreve a resposta padrão de limite excedido.
func Responder429(w http.ResponseWriter, retry time.Duration) {
	s := Segundos(retry)
	w.Header().Set("Retry-After", strconv.Itoa(s))
	reqid.Problema(w, http.StatusTooManyRequests, "Muitas tentativas. Aguarde "+strconv.Itoa(s)+" segundos e tente novamente.")
}
