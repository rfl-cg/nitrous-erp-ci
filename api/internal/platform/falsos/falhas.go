package falsos

import "sync"

// Falhas é a recusa programada dos falsos de canal: o teste manda as n próximas chamadas falharem (FalharProximas) ou a próxima
// atualização ser recusada por regra de negócio (RecusarProxima), e o falso gasta uma e outra no ponto em que o canal de verdade
// recusaria (Falhar e Recusada). O falso embute uma Falhas (o valor zero não falha nada) e tem a própria trava: pode ser chamado
// de qualquer goroutine, com ou sem a trava do falso.
type Falhas struct {
	mu     sync.Mutex
	n      int
	status int
	regra  string
}

// FalharProximas faz as n próximas chamadas falharem com o status (que Falhar devolve). n <= 0 desliga.
func (f *Falhas) FalharProximas(n, status int) {
	f.mu.Lock()
	f.n, f.status = n, status
	f.mu.Unlock()
}

// RecusarProxima faz a próxima atualização ser recusada por regra de negócio, com o motivo (vazio desliga).
func (f *Falhas) RecusarProxima(motivo string) {
	f.mu.Lock()
	f.regra = motivo
	f.mu.Unlock()
}

// Falhar gasta uma das chamadas que devem falhar: devolve o status programado e true. Sem falha pendente, devolve (0, false).
func (f *Falhas) Falhar() (status int, falhou bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.n <= 0 {
		return 0, false
	}
	f.n--
	return f.status, true
}

// Recusada gasta a recusa programada: devolve o motivo (uma vez só; depois, vazio). Vazio quer dizer que nada foi recusado.
func (f *Falhas) Recusada() (motivo string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	motivo, f.regra = f.regra, ""
	return motivo
}

// FalhasSimples é a Falhas dos falsos cujo contrato (contrato.Mundo) só diz quantas chamadas devem falhar: FalharProximas(n)
// não escolhe o status, e o falso responde com o erro do próprio canal.
type FalhasSimples struct{ Falhas }

// FalharProximas faz as n próximas chamadas falharem com o erro de servidor do canal.
func (f *FalhasSimples) FalharProximas(n int) { f.Falhas.FalharProximas(n, 0) }
