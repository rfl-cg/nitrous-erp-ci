package dbtest

import (
	"testing"
	"time"
)

// intervaloPadrao é o passo da espera quando o teste não pede outro.
const intervaloPadrao = 25 * time.Millisecond

// Esperar repete cond (a cada `intervalo`, padrão 25 ms) até ela dar true ou o limite acabar; no fim do limite,
// falha o teste com o texto que msg devolve. msg só roda na falha, então enxerga o último estado que cond viu
// (cond guarda o que observou numa variável do teste). É o único jeito de esperar trabalho em segundo plano nos
// testes: não presume quanto ele demora (um time.Sleep fixo é lento na máquina boa e frágil na carregada).
// Sleep de tempo simulado (relógio falso) ou de TTL real de propósito não é espera por condição e fica como
// está, com comentário.
func Esperar(t testing.TB, cond func() bool, limite time.Duration, msg func() string, intervalo ...time.Duration) {
	t.Helper()
	passo := intervaloPadrao
	if len(intervalo) > 0 {
		passo = intervalo[0]
	}
	fim := time.Now().Add(limite)
	for !cond() {
		if time.Now().After(fim) {
			t.Fatal(msg())
		}
		time.Sleep(passo)
	}
}
