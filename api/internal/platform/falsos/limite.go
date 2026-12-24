package falsos

import (
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Cabecalhos escreve, na resposta limitada (429), os cabeçalhos que o canal usa para dizer quanto esperar. espera vem de
// LimitarProximas; cru, quando não é nil, é o valor bruto pedido pelo teste (LimitarProximasCom ou LimitarProximasComReset) e
// vai no cabeçalho como veio. reset diz que o valor bruto vai no cabeçalho de reset do canal (só LimiteComReset o liga).
type Cabecalhos func(h http.Header, espera time.Duration, cru *string, reset bool)

// Limite simula o limite de chamadas de um canal: as n próximas chamadas recebem 429. O falso embute um Limite (o valor zero
// não limita nada), chama Responder no ponto em que o canal de verdade recusaria e, se ele devolver true, escreve o 429 com o
// corpo do canal. Tem a própria trava: pode ser chamado de qualquer goroutine, com ou sem a trava do falso.
type Limite struct {
	mu     sync.Mutex
	n      int
	espera time.Duration
	cru    *string
	reset  bool
}

// LimitarProximas faz as n próximas chamadas receberem o limite, pedindo a espera dada.
func (l *Limite) LimitarProximas(n int, espera time.Duration) {
	l.mu.Lock()
	l.n, l.espera, l.cru, l.reset = n, espera, nil, false
	l.mu.Unlock()
}

// LimitarProximasCom faz as n próximas chamadas receberem o limite com este valor bruto no Retry-After.
func (l *Limite) LimitarProximasCom(n int, retryAfter string) {
	l.mu.Lock()
	l.n, l.cru, l.reset = n, &retryAfter, false
	l.mu.Unlock()
}

// Responder gasta uma das chamadas limitadas: escreve os cabeçalhos com escrever e devolve true (o falso responde o 429 com o
// corpo do canal). Sem limite pendente, não escreve nada e devolve false.
func (l *Limite) Responder(w http.ResponseWriter, escrever Cabecalhos) bool {
	l.mu.Lock()
	if l.n <= 0 {
		l.mu.Unlock()
		return false
	}
	l.n--
	espera, cru, reset := l.espera, l.cru, l.reset
	l.mu.Unlock()
	escrever(w.Header(), espera, cru, reset)
	return true
}

// LimiteComReset é o Limite de um canal que diz a espera num cabeçalho de reset próprio (a Nuvemshop, com o X-Rate-Limit-Reset em
// milissegundos). Só ele tem LimitarProximasComReset, que a suíte de contrato procura por interface à parte.
type LimiteComReset struct{ Limite }

// LimitarProximasComReset faz as n próximas chamadas receberem o limite com este valor bruto no cabeçalho de reset do canal.
func (l *LimiteComReset) LimitarProximasComReset(n int, reset string) {
	l.mu.Lock()
	l.n, l.cru, l.reset = n, &reset, true
	l.mu.Unlock()
}

// RetryAfter é o Cabecalhos dos canais que só usam o Retry-After: o valor bruto como veio ou, sem ele, a espera em formatar.
func RetryAfter(formatar func(time.Duration) string) Cabecalhos {
	return func(h http.Header, espera time.Duration, cru *string, _ bool) {
		if cru != nil {
			h.Set("Retry-After", *cru)
			return
		}
		h.Set("Retry-After", formatar(espera))
	}
}

// Segundos formata a espera em segundos inteiros (cortando a fração), o formato do Retry-After na maioria dos canais.
func Segundos(d time.Duration) string { return strconv.Itoa(int(d.Seconds())) }
