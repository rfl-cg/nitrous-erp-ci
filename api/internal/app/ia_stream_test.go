package app_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/app"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db/dbtest"
)

type eventoSSE struct {
	Nome  string
	Dados json.RawMessage
}

// abrirStream faz o POST do fluxo e devolve um leitor de eventos; fechar() encerra a conexão (a pessoa clicou em «Parar»).
func abrirStream(t *testing.T, c *client, corpo any) (status int, proximo func() (eventoSSE, bool), fechar func()) {
	t.Helper()
	b, _ := json.Marshal(corpo)
	ctx, cancela := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.h.srv.URL+"/v1/ia/conversar/stream", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		cancela()
		t.Fatal(err)
	}
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	fechar = func() { cancela(); res.Body.Close() }
	if res.StatusCode != 200 {
		defer fechar()
		var buf bytes.Buffer
		buf.ReadFrom(res.Body)
		t.Logf("corpo: %s", buf.String())
		return res.StatusCode, nil, func() {}
	}
	proximo = func() (eventoSSE, bool) {
		var e eventoSSE
		for sc.Scan() {
			l := sc.Text()
			switch {
			case strings.HasPrefix(l, "event: "):
				e.Nome = strings.TrimPrefix(l, "event: ")
			case strings.HasPrefix(l, "data: "):
				e.Dados = json.RawMessage(strings.TrimPrefix(l, "data: "))
			case l == "":
				if e.Nome != "" {
					return e, true
				}
			}
		}
		return e, false
	}
	return 200, proximo, fechar
}

// IA-V2-05: a resposta em tempo real chega em ordem, termina com a mesma resposta da chamada inteira, avisa as ferramentas e,
// se a pessoa parar no meio, o razão acerta o que o provedor gerou e a conversa guarda o texto parcial.
func TestIAStreamEventos(t *testing.T) {
	h := setup(t)
	cfg := config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true, AI: ai.Config{Fake: true}}
	srv := httptest.NewServer(app.New(cfg, h.db).Router)
	defer srv.Close()
	h.srv = srv
	c, _ := h.empresa("Stream IA")

	// desligado por padrão: o endpoint recusa e o resto segue como antes
	if st, _, _ := abrirStream(t, c, map[string]any{"mensagem": "texto longo"}); st != 409 {
		t.Fatalf("sem o recurso esperava 409, veio %d", st)
	}
	expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"stream"}}), 200)

	// a mesma pergunta pelos dois caminhos
	var inteira ConversarSaida
	c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "me dê um texto longo"}).JSON(&inteira)
	st, prox, fechar := abrirStream(t, c, map[string]any{"mensagem": "me dê um texto longo"})
	if st != 200 {
		t.Fatalf("status %d", st)
	}
	var juntou strings.Builder
	var nomes []string
	var fim ConversarSaida
	for {
		e, ok := prox()
		if !ok {
			break
		}
		nomes = append(nomes, e.Nome)
		switch e.Nome {
		case "texto":
			var d struct{ Delta string }
			_ = json.Unmarshal(e.Dados, &d)
			juntou.WriteString(d.Delta)
		case "fim":
			_ = json.Unmarshal(e.Dados, &fim)
		}
	}
	fechar()
	if len(nomes) < 10 || nomes[len(nomes)-1] != "fim" || nomes[0] != "inicio" || nomes[1] != "texto" {
		t.Fatalf("ordem dos eventos: %v", nomes)
	}
	if strings.TrimSpace(juntou.String()) != fim.Resposta || fim.Resposta != inteira.Resposta || fim.Resposta != ai.TextoLongoFake {
		t.Fatalf("o fluxo e a chamada inteira divergem:\nfluxo=%q\nfim=%q\ninteira=%q", juntou.String(), fim.Resposta, inteira.Resposta)
	}

	// ferramenta: o status aparece antes do cartão da proposta
	_, prox, fechar = abrirStream(t, c, map[string]any{"mensagem": "cadastre o cliente chamado Beto Stream"})
	nomes = nil
	var fim2 ConversarSaida
	for {
		e, ok := prox()
		if !ok {
			break
		}
		nomes = append(nomes, e.Nome)
		if e.Nome == "ferramenta" && !strings.Contains(string(e.Dados), "propor_criar_cliente") {
			t.Errorf("ferramenta: %s", e.Dados)
		}
		if e.Nome == "fim" {
			_ = json.Unmarshal(e.Dados, &fim2)
		}
	}
	fechar()
	if len(nomes) < 2 || nomes[0] != "inicio" || nomes[1] != "ferramenta" || nomes[len(nomes)-1] != "fim" || len(fim2.Acoes) != 1 {
		t.Fatalf("eventos da proposta: %v acoes=%d", nomes, len(fim2.Acoes))
	}

	// parar no meio: depois de alguns pedaços a conexão fecha
	_, prox, fechar = abrirStream(t, c, map[string]any{"mensagem": "outro texto longo"})
	for i := 0; i < 4; i++ {
		if _, ok := prox(); !ok {
			t.Fatal("o fluxo acabou cedo demais")
		}
	}
	fechar()
	var gastos, reservados, saida int
	var parcial string
	dbtest.Esperar(t, func() bool {
		_ = h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE estado = 'liquidado'), count(*) FILTER (WHERE estado = 'reservado'), COALESCE(max(tokens_saida), 0)
			FROM ia_gastos g JOIN tenants t ON t.id = g.tenant_id WHERE t.nome = 'Stream IA' AND g.created_at > now() - interval '1 minute'`).Scan(&gastos, &reservados, &saida)
		_ = h.db.Sys.QueryRow(context.Background(), `SELECT COALESCE((SELECT m.conteudo FROM ia_mensagens m JOIN tenants t ON t.id = m.tenant_id WHERE t.nome = 'Stream IA' AND m.papel = 'assistente' AND m.conteudo LIKE 'palavraaa %' ORDER BY m.created_at DESC LIMIT 1), '')`).Scan(&parcial)
		return reservados == 0 && gastos >= 4 && parcial != "" && len(parcial) < len(ai.TextoLongoFake) && strings.HasPrefix(ai.TextoLongoFake, strings.TrimSpace(parcial))
	}, 10*time.Second, func() string {
		return fmt.Sprintf("depois de parar: liquidados=%d reservados=%d tokens_saida=%d parcial=%q", gastos, reservados, saida, parcial)
	})
}

// ConversarSaida lê só o que o teste confere do corpo de /ia/conversar e do evento «fim».
type ConversarSaida struct {
	Resposta string           `json:"resposta"`
	Acoes    []map[string]any `json:"acoes"`
}
