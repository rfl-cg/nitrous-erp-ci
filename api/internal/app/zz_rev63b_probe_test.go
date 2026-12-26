package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nitrous/api/internal/app"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
)

func TestRev63bSemBanco(t *testing.T) {
	if _, err := app.New(config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente"}, &db.DB{}).OpenAPI(); err != nil {
		t.Fatal(err)
	}
}

// app com o pool da aplicação de n conexões sobre o mesmo banco
func rev63bApp(t *testing.T, h *harness, c *client, n int32) *client {
	pc := h.api.App.Config()
	pc.MaxConns, pc.MinConns = n, 0
	p, err := pgxpool.NewWithConfig(context.Background(), pc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	a := app.New(config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true, LimiteIPPorMin: 100000}, &db.DB{App: p, Sys: h.api.Sys})
	srv := httptest.NewServer(a.Router)
	t.Cleanup(srv.Close)
	h2 := *h
	h2.srv = srv
	return &client{h: &h2, token: c.token}
}

func rev63bGet(c *client, path string, prazo time.Duration) (int, []byte, time.Duration) {
	ctx, fim := context.WithTimeout(context.Background(), prazo)
	defer fim()
	req, _ := http.NewRequestWithContext(ctx, "GET", c.h.srv.URL+path, nil)
	req.Header.Set("Authorization", "Bearer "+c.token)
	ini := time.Now()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, time.Since(ini)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b, time.Since(ini)
}

func TestRev63bPoolPequeno(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rev Pool")
	montarBuscaGeral(t, c)
	for _, n := range []int32{1, 4, 20} {
		c2 := rev63bApp(t, h, c, n)
		// nenhum grupo pede uma segunda conexão segurando a primeira: com pool 1, tudo responde
		r := buscaGeral(t, c2, "serra")
		t.Logf("pool=%d grupos=%d incompletos=%v", n, len(r.Grupos), r.Incompletos)
		if len(r.Incompletos) != 0 {
			t.Errorf("pool=%d: incompletos %v", n, r.Incompletos)
		}
		// pedidos cancelados no meio (na espera e rodando) devolvem a vaga
		for _, ms := range []int{1, 3, 8, 15, 30, 60} {
			var w sync.WaitGroup
			for i := 0; i < 6; i++ {
				w.Add(1)
				go func() {
					defer w.Done()
					rev63bGet(c2, "/v1/busca-global?q=serra", time.Duration(ms)*time.Millisecond)
				}()
			}
			w.Wait()
		}
		if r = buscaGeral(t, c2, "serra"); len(r.Incompletos) != 0 {
			t.Errorf("pool=%d depois dos cancelamentos: %v", n, r.Incompletos)
		}
		// 10 buscas ao mesmo tempo e outra tela junto
		var w sync.WaitGroup
		var mu sync.Mutex
		completos, parciais := 0, 0
		for i := 0; i < 10; i++ {
			w.Add(1)
			go func() {
				defer w.Done()
				_, b, _ := rev63bGet(c2, "/v1/busca-global?q=serra", 20*time.Second)
				var x struct{ Incompletos []string }
				_ = json.Unmarshal(b, &x)
				mu.Lock()
				defer mu.Unlock()
				if len(x.Incompletos) == 0 {
					completos++
				} else {
					parciais++
				}
			}()
		}
		st, _, dur := rev63bGet(c2, "/v1/lojas", 20*time.Second)
		w.Wait()
		t.Logf("pool=%d 10 buscas: completas=%d parciais=%d; lojas %d em %v", n, completos, parciais, st, dur)
	}
}

// «quanto deve <nome só parecido>» no meio de um pedido de outro cliente: o que o toque faz?
func TestRev63bDevendoTrocaCliente(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rev Devendo")
	b := carregarBase(t, c)
	expect(t, c.do("POST", "/v1/produtos", produto(b, "Cera Líquida Incolor", nil)), 201)
	expect(t, c.do("POST", "/v1/clientes", clientePF("11144477735", "Maria Souza", "Feira de Santana")), 201)
	expect(t, c.do("POST", "/v1/clientes", clientePF("52998224725", "Felipe Andrade", "Feira de Santana")), 201)
	falarVivo(t, c, "cliente maria souza")
	o := falarVivo(t, c, "2 cera")
	t.Logf("antes: cliente=%v itens=%d", pedidoVivoDe(o)["cliente_nome"], len(linhasVivo(o)))
	for _, fala := range []string{"o phelipe esta devendo", "repete o pedido do phelipe"} {
		falarVivo(t, c, "cliente maria souza")
		o = falarVivo(t, c, fala)
		pergunta, op := opcaoUnica(t, o)
		o = comandoVivo(t, c, map[string]any{"toque": map[string]any{"tipo": "escolher", "opcao_id": op["id"]}})
		var falas []any
		if v, ok := o["falas"]; ok {
			falas, _ = v.([]any)
		}
		t.Logf("%q -> %q; depois do toque: cliente do pedido=%v falas=%v resposta=%v", fala, pergunta, pedidoVivoDe(o)["cliente_nome"], falas, o["resposta"])
	}
}
