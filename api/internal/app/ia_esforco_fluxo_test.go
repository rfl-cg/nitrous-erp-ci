package app_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/assistente"
	"nitrous/api/internal/platform/db/dbtest"
)

const falhaDoProvedor = "O Assistente não pôde responder agora. Tente novamente em instantes."

// provedorInstavel é uma DeepSeek falsa que falha de um jeito diferente conforme a marca na pergunta. Nada chama a rede real.
func provedorInstavel(liberaPulso <-chan struct{}) http.Handler {
	pensado := `{"model":"deepseek-flash","choices":[{"delta":{"reasoning_content":"` + strings.Repeat("r", 3000) + `"}}]}` // 1000 tokens pela estimativa
	parcial := `{"choices":[{"delta":{"content":"Oi"}}]}`
	fim := []string{`{"choices":[],"usage":{"prompt_tokens":60,"completion_tokens":10}}`, `[DONE]`}
	cliente, _ := json.Marshal(clientePJ("42407426000104", "Estilo e Cia"))
	argumentos, _ := json.Marshal(string(cliente))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var req map[string]any
		_ = json.Unmarshal(b, &req)
		pedido := string(b)
		manda := func(linhas ...string) {
			w.Header().Set("Content-Type", "text/event-stream")
			for _, l := range linhas {
				_, _ = fmt.Fprint(w, "data: "+l+"\n\n")
			}
			w.(http.Flusher).Flush()
		}
		switch {
		case strings.Contains(pedido, "zz-propor"):
			depois := strings.Contains(pedido, `"role":"tool"`)
			switch {
			case req["stream"] != true && !depois:
				_, _ = w.Write([]byte(respFerramenta("propor_criar_cliente", clientePJ("42407426000104", "Estilo e Cia"))))
			case req["stream"] != true:
				w.WriteHeader(http.StatusInternalServerError)
			case !depois:
				manda(append([]string{`{"model":"deepseek-flash","choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"propor_criar_cliente","arguments":` + string(argumentos) + `}}]}}]}`}, fim...)...)
			default:
				manda(parcial)
				<-r.Context().Done()
			}
		case strings.Contains(pedido, "zz-sem-espaco"):
			manda(pensado, `{"choices":[{"finish_reason":"length","delta":{}}]}`, `{"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":4096}}`, `[DONE]`)
		case strings.Contains(pedido, "zz-parar"):
			manda(pensado, parcial)
			<-r.Context().Done()
		case strings.Contains(pedido, "zz-queda"):
			manda(pensado)
			panic(http.ErrAbortHandler)
		case strings.Contains(pedido, "zz-pulso"):
			manda(pensado)
			select {
			case <-liberaPulso:
			case <-r.Context().Done():
				return
			}
			manda(append([]string{parcial}, fim...)...)
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"Authentication Fails, Your api key: ****zzzz is invalid"}}`))
		}
	})
}

// IA-ESFORCO-62: o que o razão cobra quando a resposta não termina, o que a pessoa lê quando o provedor falha e o que acontece com o cartão.
func TestIAEsforcoRespostaQueNaoTermina(t *testing.T) {
	liberaPulso := make(chan struct{})
	srv := httptest.NewServer(provedorInstavel(liberaPulso))
	t.Cleanup(srv.Close)
	h, c := subirComIA(t, ai.Config{Default: "deepseek", DeepSeekKey: "k", DeepSeekModel: "deepseek-flash", DeepSeekBaseURL: srv.URL + "/v1"}, "Esforco IA Interrompido")
	expect(t, c.do("PUT", "/v1/ia/config", corpoEsforco("alto")), 200)

	type gasto struct {
		linhas, entrada, saida int
		estado                 string
	}
	razao := func() (g gasto) {
		_ = h.db.Sys.QueryRow(context.Background(), `SELECT count(*) OVER (), estado, tokens_entrada, tokens_saida FROM ia_gastos
			WHERE tenant_id = (SELECT id FROM tenants WHERE nome = 'Esforco IA Interrompido') ORDER BY created_at DESC, id DESC LIMIT 1`).Scan(&g.linhas, &g.estado, &g.entrada, &g.saida)
		return g
	}
	acerto := func(antes, saida int) {
		t.Helper()
		var g gasto
		dbtest.Esperar(t, func() bool { g = razao(); return g.linhas == antes+1 && g.estado == "liquidado" }, 10*time.Second, func() string {
			return fmt.Sprintf("o razão não acertou: antes %d, agora %+v", antes, g)
		})
		if g.saida != saida || g.entrada == 0 {
			t.Fatalf("o razão guarda o que o provedor cobra: %+v, saída esperada %d", g, saida)
		}
	}
	// ate lê o fluxo até o evento pedido; fecha() é a pessoa clicando em «Parar».
	ate := func(mensagem, evento string) (dados string, fecha func()) {
		t.Helper()
		st, prox, fechar := abrirStream(t, c, map[string]any{"mensagem": mensagem})
		if st != 200 {
			t.Fatalf("%s: status %d", mensagem, st)
		}
		for {
			e, ok := prox()
			if !ok {
				t.Fatalf("%s: o fluxo acabou sem «%s»", mensagem, evento)
			}
			if e.Nome == evento {
				return string(e.Dados), fechar
			}
		}
	}

	antes := razao().linhas
	dados, fecha := ate("zz-sem-espaco", "erro")
	fecha()
	if !strings.Contains(dados, "atingiu o limite de processamento antes de responder") {
		t.Fatalf("limite gasto pensando: %s", dados)
	}
	acerto(antes, 4096)

	antes = razao().linhas
	dados, fecha = ate("zz-queda", "erro")
	fecha()
	if !strings.Contains(dados, falhaDoProvedor) {
		t.Fatalf("queda do fluxo: %s", dados)
	}
	acerto(antes, 1000)

	antes = razao().linhas
	_, fecha = ate("zz-parar", "texto")
	fecha()
	acerto(antes, 1000) // (2 de texto + 3000 de raciocínio) / 3

	// recusa: nada foi gerado, a reserva volta, e o corpo do provedor não chega a ninguém
	antes = razao().linhas
	dados, fecha = ate("zz-recusa", "erro")
	fecha()
	r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "zz-recusa"})
	for _, texto := range []string{dados, string(r.Body)} {
		if !strings.Contains(texto, falhaDoProvedor) || strings.Contains(texto, "Authentication") || strings.Contains(texto, "api key") || strings.Contains(texto, "401") {
			t.Fatalf("o erro do provedor não pode chegar cru: %s", texto)
		}
	}
	if r.Status != 409 || razao().linhas != antes {
		t.Fatalf("recusa: %d, razão %d (era %d)", r.Status, razao().linhas, antes)
	}

	propostas := func() (abertas, canceladas int) {
		_ = h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE estado = 'proposta'), count(*) FILTER (WHERE estado = 'cancelada') FROM ia_acoes
			WHERE tenant_id = (SELECT id FROM tenants WHERE nome = 'Esforco IA Interrompido')`).Scan(&abertas, &canceladas)
		return
	}
	semCartao := func(canceladas int) {
		t.Helper()
		var a, n int
		dbtest.Esperar(t, func() bool { a, n = propostas(); return a == 0 && n == canceladas }, 10*time.Second, func() string {
			return fmt.Sprintf("a proposta sem cartão tem de ser cancelada: abertas %d, canceladas %d (esperava %d)", a, n, canceladas)
		})
	}
	// «Parar» depois que a proposta foi montada
	_, fecha = ate("zz-propor", "texto")
	if a, _ := propostas(); a != 1 {
		t.Fatalf("a proposta deveria existir antes de parar: %d", a)
	}
	fecha()
	semCartao(1)
	// o provedor falha depois da proposta
	if r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "zz-propor"}); r.Status != 409 || !strings.Contains(string(r.Body), falhaDoProvedor) {
		t.Fatalf("falha depois da proposta: %d %s", r.Status, r.Body)
	}
	semCartao(2)

	// enquanto o modelo pensa, o servidor manda um pulso para o proxy não derrubar a conexão
	intervalo := assistente.IntervaloPulso
	assistente.IntervaloPulso = 20 * time.Millisecond
	t.Cleanup(func() { assistente.IntervaloPulso = intervalo })
	ctx, cancela := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancela()
	corpo, _ := json.Marshal(map[string]any{"mensagem": "zz-pulso"})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, h.srv.URL+"/v1/ia/conversar/stream", bytes.NewReader(corpo))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		if sc.Text() == ": pulso" {
			close(liberaPulso)
			return
		}
	}
	t.Fatalf("o fluxo não mandou pulso: %v", sc.Err())
}
