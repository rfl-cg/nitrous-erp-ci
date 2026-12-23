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
	"sync"
	"sync/atomic"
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

// IA-V2-03 + IA-V2-05: o resumo síncrono roda depois do evento «inicio», sem segurar o primeiro evento do stream nem mudar a resposta ou o razão.
func TestIAStreamResumoPrimeiroEvento(t *testing.T) {
	const tetoPrimeiroEvento = 2 * time.Second

	t.Run("provedor fake mede a latencia do primeiro evento com resumo ativo", func(t *testing.T) {
		h, c := subirComIA(t, ai.Config{Fake: true}, "Stream Resumo Fake")
		expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"stream", "resumo"}}), 200)

		var id string
		for i := 0; i < 7; i++ {
			msg := "pergunta qualquer sobre o caixa"
			if i == 0 {
				msg = "Lembre que a padaria Estrela prefere boleto e contato ana@nitrous.test"
			}
			r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": msg, "conversa_id": id})
			expect(t, r, 200)
			id, _ = r.M()["conversa_id"].(string)
		}

		// A 8ª pergunta dispara o resumo síncrono (14 mensagens gravadas: 14 - 8 >= 6).
		t0 := time.Now()
		st, prox, fechar := abrirStream(t, c, map[string]any{"mensagem": "pergunta sobre vendas", "conversa_id": id})
		defer fechar()
		if st != 200 {
			t.Fatalf("status %d", st)
		}
		primeiro, ok := prox()
		latencia := time.Since(t0)
		t.Logf("latencia primeiro evento (fake + resumo): %v (teto %v)", latencia, tetoPrimeiroEvento)
		if !ok || primeiro.Nome != "inicio" {
			t.Fatalf("primeiro evento esperado inicio, veio ok=%v %+v", ok, primeiro)
		}
		if latencia > tetoPrimeiroEvento {
			t.Fatalf("primeiro evento lento demais: %v > %v", latencia, tetoPrimeiroEvento)
		}

		var juntou strings.Builder
		var fim ConversarSaida
		for {
			e, ok := prox()
			if !ok {
				break
			}
			switch e.Nome {
			case "texto":
				var d struct{ Delta string }
				_ = json.Unmarshal(e.Dados, &d)
				juntou.WriteString(d.Delta)
			case "fim":
				_ = json.Unmarshal(e.Dados, &fim)
			}
		}

		// A resposta final bate com o caminho sem stream.
		var semStream ConversarSaida
		r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "pergunta sobre vendas"})
		expect(t, r, 200)
		r.JSON(&semStream)
		if strings.TrimSpace(juntou.String()) != fim.Resposta || fim.Resposta != semStream.Resposta {
			t.Fatalf("resposta divergiu: fluxo=%q fim=%q semStream=%q", juntou.String(), fim.Resposta, semStream.Resposta)
		}

		var resumo string
		var cobertas int
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT resumo, resumo_msgs FROM ia_conversas WHERE id = $1`, id).Scan(&resumo, &cobertas); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.ToLower(resumo), "padaria estrela") || strings.Contains(resumo, "@") || cobertas != 6 {
			t.Fatalf("resumo gravado: %q (%d)", resumo, cobertas)
		}

		var reservado, liquidado int
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE estado='reservado'), count(*) FILTER (WHERE estado='liquidado')
			FROM ia_gastos g JOIN tenants t ON t.id = g.tenant_id WHERE t.nome = 'Stream Resumo Fake'`).Scan(&reservado, &liquidado); err != nil {
			t.Fatal(err)
		}
		// 7 turnos iniciais + 1 resumo + 1 turno em stream + 1 chamada de comparação = 10 liquidados.
		if reservado != 0 || liquidado != 10 {
			t.Fatalf("razão: reservado=%d liquidado=%d", reservado, liquidado)
		}
	})

	t.Run("resumo lento nao bloqueia o primeiro evento do stream", func(t *testing.T) {
		resumoComecou := make(chan struct{})
		liberarResumo := make(chan struct{})
		var umaVez sync.Once
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			var corpo map[string]any
			_ = json.Unmarshal(b, &corpo)
			if strings.Contains(string(b), "Você resume a conversa") {
				umaVez.Do(func() { close(resumoComecou) })
				select {
				case <-liberarResumo:
				case <-r.Context().Done():
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"model":"deepseek-chat","choices":[{"message":{"content":"Resumo lento: Padaria Estrela prefere boleto."}}],"usage":{"prompt_tokens":90,"completion_tokens":20}}`))
				return
			}
			if stream, _ := corpo["stream"].(bool); stream {
				w.Header().Set("Content-Type", "text/event-stream")
				fl := w.(http.Flusher)
				for _, linha := range []string{
					`data: {"model":"deepseek-chat","choices":[{"delta":{"content":"Resposta "}}]}`,
					`data: {"model":"deepseek-chat","choices":[{"delta":{"content":"final."}}]}`,
					`data: {"model":"deepseek-chat","choices":[],"usage":{"prompt_tokens":60,"completion_tokens":10}}`,
					`data: [DONE]`,
				} {
					_, _ = fmt.Fprint(w, linha+"\n\n")
					fl.Flush()
				}
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"model":"deepseek-chat","choices":[{"message":{"content":"Resposta final."}}],"usage":{"prompt_tokens":60,"completion_tokens":10}}`))
		}))
		defer srv.Close()

		h, c := subirComIA(t, ai.Config{Default: "deepseek", DeepSeekKey: "k", DeepSeekBaseURL: srv.URL + "/v1"}, "Stream Resumo Lento")
		expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"stream", "resumo"}}), 200)

		var id string
		for i := 0; i < 7; i++ {
			msg := "pergunta qualquer sobre o caixa"
			if i == 0 {
				msg = "Lembre que a padaria Estrela prefere boleto"
			}
			r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": msg, "conversa_id": id})
			expect(t, r, 200)
			id, _ = r.M()["conversa_id"].(string)
		}

		var liberarUmaVez sync.Once
		liberar := func() { liberarUmaVez.Do(func() { close(liberarResumo) }) }
		defer liberar()

		// O primeiro evento («inicio») tem de chegar ANTES de liberar o resumo travado.
		var bloqueou atomic.Bool
		alerta := time.AfterFunc(5*time.Second, func() {
			bloqueou.Store(true)
			liberar()
		})
		st, prox, fechar := abrirStream(t, c, map[string]any{"mensagem": "pergunta em stream", "conversa_id": id})
		defer fechar()
		if st != 200 {
			alerta.Stop()
			t.Fatalf("status %d", st)
		}
		primeiro, ok := prox()
		alerta.Stop()
		if bloqueou.Load() {
			t.Fatal("o resumo síncrono bloqueou o primeiro evento do stream")
		}
		if !ok || primeiro.Nome != "inicio" {
			t.Fatalf("primeiro evento inválido: ok=%v %+v", ok, primeiro)
		}

		// Confirma que o resumo está realmente rodando agora e libera.
		select {
		case <-resumoComecou:
		case <-time.After(5 * time.Second):
			t.Fatal("o resumo não iniciou após o evento inicio")
		}
		liberar()

		var juntou strings.Builder
		var fim ConversarSaida
		for {
			e, ok := prox()
			if !ok {
				break
			}
			switch e.Nome {
			case "texto":
				var d struct{ Delta string }
				_ = json.Unmarshal(e.Dados, &d)
				juntou.WriteString(d.Delta)
			case "fim":
				_ = json.Unmarshal(e.Dados, &fim)
			}
		}
		if juntou.String() != "Resposta final." || fim.Resposta != "Resposta final." {
			t.Fatalf("resposta do stream: fluxo=%q fim=%q", juntou.String(), fim.Resposta)
		}

		var resumo string
		var cobertas int
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT resumo, resumo_msgs FROM ia_conversas WHERE id = $1`, id).Scan(&resumo, &cobertas); err != nil {
			t.Fatal(err)
		}
		if resumo != "Resumo lento: Padaria Estrela prefere boleto." || cobertas != 6 {
			t.Fatalf("resumo: %q (%d)", resumo, cobertas)
		}

		var reservado, liquidado int
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE estado='reservado'), count(*) FILTER (WHERE estado='liquidado')
			FROM ia_gastos g JOIN tenants t ON t.id = g.tenant_id WHERE t.nome = 'Stream Resumo Lento'`).Scan(&reservado, &liquidado); err != nil {
			t.Fatal(err)
		}
		// 7 turnos iniciais + 1 resumo + 1 turno em stream = 9 liquidados.
		if reservado != 0 || liquidado != 9 {
			t.Fatalf("razão: reservado=%d liquidado=%d", reservado, liquidado)
		}
	})

	t.Run("parar durante o resumo libera a reserva sem chamar a resposta principal", func(t *testing.T) {
		resumoComecou := make(chan struct{})
		var umaVez sync.Once
		var contando atomic.Bool
		var respostasDepois atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if strings.Contains(string(b), "Você resume a conversa") {
				umaVez.Do(func() { close(resumoComecou) })
				<-r.Context().Done()
				return
			}
			if contando.Load() {
				respostasDepois.Add(1)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"model":"deepseek-chat","choices":[{"message":{"content":"Ok."}}],"usage":{"prompt_tokens":60,"completion_tokens":10}}`))
		}))
		defer srv.Close()

		h, c := subirComIA(t, ai.Config{Default: "deepseek", DeepSeekKey: "k", DeepSeekBaseURL: srv.URL + "/v1"}, "Stream Resumo Cancela")
		expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"stream", "resumo"}}), 200)

		var id string
		for i := 0; i < 7; i++ {
			r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "pergunta qualquer sobre o caixa", "conversa_id": id})
			expect(t, r, 200)
			id, _ = r.M()["conversa_id"].(string)
		}

		contando.Store(true)
		st, prox, fechar := abrirStream(t, c, map[string]any{"mensagem": "cancelada durante resumo", "conversa_id": id})
		if st != 200 {
			fechar()
			t.Fatalf("status %d", st)
		}
		primeiro, ok := prox()
		if !ok || primeiro.Nome != "inicio" {
			fechar()
			t.Fatalf("esperava inicio, veio ok=%v %+v", ok, primeiro)
		}
		select {
		case <-resumoComecou:
		case <-time.After(5 * time.Second):
			fechar()
			t.Fatal("o resumo não começou")
		}
		// Enquanto o resumo está bloqueado, a reserva existe no razão; ao parar, Cancelar a remove.
		var antesRes int
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE estado='reservado')
			FROM ia_gastos g JOIN tenants t ON t.id = g.tenant_id WHERE t.nome = 'Stream Resumo Cancela'`).Scan(&antesRes); err != nil || antesRes != 1 {
			fechar()
			t.Fatalf("esperava 1 reserva aberta durante o resumo: %d %v", antesRes, err)
		}
		fechar()

		var reservado, liquidado, total int
		dbtest.Esperar(t, func() bool {
			_ = h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE estado='reservado'), count(*) FILTER (WHERE estado='liquidado'), count(*)
				FROM ia_gastos g JOIN tenants t ON t.id = g.tenant_id WHERE t.nome = 'Stream Resumo Cancela'`).Scan(&reservado, &liquidado, &total)
			return reservado == 0 && liquidado == 7 && total == 7
		}, 10*time.Second, func() string {
			return fmt.Sprintf("após cancelar durante resumo: reservado=%d liquidado=%d total=%d", reservado, liquidado, total)
		})
		if n := respostasDepois.Load(); n != 0 {
			t.Fatalf("não deveria chamar a resposta principal após cancelar no resumo: %d", n)
		}
	})
}
