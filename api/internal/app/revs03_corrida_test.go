package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
)

// Reprodução do revisor: um invasor com refresh token roubado renova em laço; a vítima troca a senha.
// Se a renovação em voo emitir um token novo depois do snapshot do UPDATE da troca, a sessão do invasor sobrevive.
func TestRevS03CorridaRefreshSobreviveTroca(t *testing.T) {
	h := setup(t)
	renovar := func(rt string) (string, int) {
		b, _ := json.Marshal(map[string]any{"refresh_token": rt})
		res, err := http.Post(h.srv.URL+"/v1/auth/refresh?modo=token", "application/json", bytes.NewReader(b))
		if err != nil {
			return "", 0
		}
		defer res.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(res.Body).Decode(&m)
		if res.StatusCode != 200 {
			return "", res.StatusCode
		}
		return m["refresh_token"].(string), 200
	}
	sobreviveram, falhas := 0, 0
	const rodadas = 5
	for i := 0; i < rodadas; i++ {
		_, email := h.empresa(fmt.Sprintf("Corrida %d", i))
		vitima := entrar(t, h, email, "senha-forte-123")
		const invasores = 3
		atuais := make([]string, invasores)
		var parar atomic.Bool
		var wg sync.WaitGroup
		for k := 0; k < invasores; k++ {
			atuais[k] = entrar(t, h, email, "senha-forte-123").refresh
			wg.Add(1)
			go func(k int) {
				defer wg.Done()
				for !parar.Load() {
					novo, st := renovar(atuais[k])
					if st != 200 {
						return
					}
					atuais[k] = novo
				}
			}(k)
		}
		r := vitima.trocar("senha-forte-123", fmt.Sprintf("nova-senha-%d-xyz", i))
		parar.Store(true)
		wg.Wait()
		if r.Status == 500 {
			falhas++
			t.Logf("rodada %d: a troca de senha falhou com 500", i)
			continue
		}
		expect(t, r, 204)
		for k := 0; k < invasores; k++ {
			if _, st := renovar(atuais[k]); st == 200 {
				sobreviveram++
				t.Logf("rodada %d: a sessão do invasor %d sobreviveu à troca de senha", i, k)
			}
		}
	}
	t.Logf("trocas com 500: %d de %d; sessões de invasor sobreviventes: %d", falhas, rodadas, sobreviveram)
	if falhas > 0 {
		t.Errorf("%d de %d trocas de senha falharam com 500 (deadlock) por causa de renovações concorrentes", falhas, rodadas)
	}
	if sobreviveram > 0 {
		t.Errorf("%d de %d sessões de invasor sobreviveram à troca da própria senha", sobreviveram, rodadas*3)
	}
}
