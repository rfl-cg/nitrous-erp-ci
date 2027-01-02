package correio

import "testing"

// O mesmo vetor do worker.test.js (deploy/cloudflare-correio-worker): se um lado mudar o formato, os dois testes quebram.
func TestAssinarVetorDoWorker(t *testing.T) {
	got := Assinar([]byte("segredo-de-vetor"), "1700000000", TipoCompleta, "a%40b.test", "c%40d.test", []byte("ola"))
	if got != "3b52599264802beb07a7d1ccf942832fdc3f692c6840f71635fb3e5adc8907ba" {
		t.Fatalf("assinatura = %s", got)
	}
}
