package canais

import (
	"context"
	"sync"
	"time"

	"nitrous/api/internal/canais/conector"
)

// Limitador é o limitador GLOBAL de chamadas por canal: o aplicativo do Nitrous é um só por canal e atende todas as empresas,
// então a cota (e o 429) é compartilhada. Balde de fichas por canal, alimentado pelo Limite() do conector; um 429 com
// Retry-After faz o canal inteiro recuar (Recuar). A divisão justa entre contas/empresas é feita na hora de escolher os jobs
// (rodízio por conta, ver jobs.go). O estado fica na memória DESTE processo: vale com uma instância da API só (docs/PRODUCAO.md);
// com N instâncias, o aplicativo pode passar da cota do canal até N vezes (o 429 do canal continua fazendo todas recuarem).
type Limitador struct {
	mu     sync.Mutex
	baldes map[string]*balde
	agora  func() time.Time
}

type balde struct {
	max, fichas float64
	porSeg      float64
	ultimo      time.Time
	ate         time.Time // bloqueado até (Retry-After)
}

func NovoLimitador() *Limitador { return &Limitador{baldes: map[string]*balde{}, agora: time.Now} }

// Configurar (re)define a cota do canal. Chamadas por janela viram taxa contínua, com rajada de até uma janela.
func (l *Limitador) Configurar(canal string, lim conector.Limite) {
	if lim.Chamadas <= 0 || lim.Janela <= 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.baldes[canal]
	if b == nil {
		b = &balde{fichas: float64(lim.Chamadas), ultimo: l.agora()}
		l.baldes[canal] = b
	}
	b.max = float64(lim.Chamadas)
	b.porSeg = float64(lim.Chamadas) / lim.Janela.Seconds()
	if b.fichas > b.max {
		b.fichas = b.max
	}
}

// Reservar gasta uma ficha agora e devolve 0, ou devolve quanto esperar (sem gastar). Canal sem cota configurada passa.
func (l *Limitador) Reservar(canal string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.baldes[canal]
	if b == nil {
		return 0
	}
	agora := l.agora()
	if agora.Before(b.ate) {
		return b.ate.Sub(agora)
	}
	b.fichas = min(b.max, b.fichas+agora.Sub(b.ultimo).Seconds()*b.porSeg)
	b.ultimo = agora
	if b.fichas >= 1 {
		b.fichas--
		return 0
	}
	return time.Duration((1 - b.fichas) / b.porSeg * float64(time.Second))
}

// Esperar bloqueia até haver uma ficha (ou o contexto terminar).
func (l *Limitador) Esperar(ctx context.Context, canal string) error {
	for {
		espera := l.Reservar(canal)
		if espera <= 0 {
			return nil
		}
		t := time.NewTimer(min(espera, 30*time.Second))
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

// Recuar bloqueia o canal por d (resposta 429 com Retry-After): vale para todas as contas, porque a cota é do aplicativo.
func (l *Limitador) Recuar(canal string, d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.baldes[canal]
	if b == nil {
		b = &balde{max: 1, porSeg: 1, ultimo: l.agora()}
		l.baldes[canal] = b
	}
	if ate := l.agora().Add(d); ate.After(b.ate) {
		b.ate = ate
	}
	b.fichas = 0
}
