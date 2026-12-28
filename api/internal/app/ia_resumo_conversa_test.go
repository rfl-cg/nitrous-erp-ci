package app_test

import (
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

	"nitrous/api/internal/ai"
)

// IA-V2-03: conversa longa com o recurso ligado guarda um resumo do começo (sem dados pessoais); desligado, nada é resumido.
func TestIAResumoConversa(t *testing.T) {
	h := setup(t)
	appIAFake(t, h)
	c, _ := h.empresa("IA Resumo")
	ctx := context.Background()

	rodar := func(n int) string {
		var id string
		for i := 0; i < n; i++ {
			// Faça o tempo do histórico avançar sem esperar e sem desativar o limite por minuto.
			if i > 0 && i%10 == 0 {
				if _, err := h.db.Sys.Exec(ctx, `UPDATE ia_mensagens SET created_at=created_at-interval '2 minutes' WHERE conversa_id=$1`, id); err != nil {
					t.Fatal(err)
				}
			}
			msg := "pergunta qualquer sobre o caixa"
			if i == 0 {
				msg = "Lembre que a padaria Estrela prefere boleto e o contato é ana@nitrous.test"
			}
			r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": msg, "conversa_id": id})
			expect(t, r, 200)
			id, _ = r.M()["conversa_id"].(string)
		}
		return id
	}

	// desligado: nenhuma conversa é resumida
	semResumo := rodar(10)
	var resumo string
	if err := h.db.Sys.QueryRow(ctx, `SELECT coalesce(resumo, '') FROM ia_conversas WHERE id = $1`, semResumo).Scan(&resumo); err != nil || resumo != "" {
		t.Fatalf("sem o recurso não há resumo: %q %v", resumo, err)
	}

	expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"resumo"}}), 200)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE ia_mensagens SET created_at=created_at-interval '2 minutes' WHERE conversa_id=$1`, semResumo); err != nil {
		t.Fatal(err)
	}
	id := rodar(40)
	var cobertas int
	if err := h.db.Sys.QueryRow(ctx, `SELECT coalesce(resumo, ''), resumo_msgs FROM ia_conversas WHERE id = $1`, id).Scan(&resumo, &cobertas); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(resumo), "padaria estrela") || cobertas < 65 || len([]rune(resumo)) > 2000 {
		t.Fatalf("o resumo deveria guardar o fato do começo: %q (%d)", resumo, cobertas)
	}
	if strings.Contains(resumo, "@") || strings.Contains(resumo, "ana") {
		t.Fatalf("o resumo não pode guardar dados pessoais: %q", resumo)
	}
}

// Dois turnos ao mesmo tempo na mesma conversa longa: os dois respondem, o resumo guardado só avança (nunca volta) e o turno que perdeu a corrida
// segue com a janela fixa em vez de usar um resumo que não ficou gravado.
func TestIAResumoConversaConcorrente(t *testing.T) {
	h := setup(t)
	appIAFake(t, h)
	c, _ := h.empresa("IA Resumo Corrida")
	ctx := context.Background()
	expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"resumo"}}), 200)
	var id string
	for i := 0; i < 12; i++ {
		r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "pergunta qualquer sobre o caixa", "conversa_id": id})
		expect(t, r, 200)
		id, _ = r.M()["conversa_id"].(string)
	}
	var antes int
	if err := h.db.Sys.QueryRow(ctx, `SELECT resumo_msgs FROM ia_conversas WHERE id = $1`, id).Scan(&antes); err != nil || antes == 0 {
		t.Fatalf("a conversa longa deveria ter resumo: %d %v", antes, err)
	}
	var wg sync.WaitGroup
	status := make([]int, 2)
	for i := range status {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status[i] = c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "outra pergunta ao mesmo tempo", "conversa_id": id}).Status
		}()
	}
	wg.Wait()
	for i, s := range status {
		if s != 200 {
			t.Fatalf("o turno %d concorrente falhou: %d", i, s)
		}
	}
	var depois int
	var resumo string
	if err := h.db.Sys.QueryRow(ctx, `SELECT resumo_msgs, coalesce(resumo, '') FROM ia_conversas WHERE id = $1`, id).Scan(&depois, &resumo); err != nil {
		t.Fatal(err)
	}
	if depois < antes || resumo == "" {
		t.Fatalf("o resumo não pode voltar atrás: %d -> %d (%q)", antes, depois, resumo)
	}
}

// PERM-36: com perfil de IA publicado, a conversa (a mesma entrada do stream) só leva as ferramentas do perfil e o resumo da conversa não é usado.
func TestIAPerfilValeNaConversaEResumo(t *testing.T) {
	h := setup(t)
	l := &llmFalso{roteiro: func(int, map[string]any) string { return respTexto("Certo.") }}
	novoAppIA(t, h, l)
	c, _ := h.empresa("IA Perfil Resumo")
	ctx := context.Background()
	expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"resumo"}}), 200)
	conversar(t, c, "oi")
	if !strings.Contains(l.ferramentas(0), "listar_contas_a_receber") {
		t.Fatalf("sem perfil a ferramenta do financeiro deveria ir ao modelo: %s", l.ferramentas(0))
	}
	rascunho := map[string]any{"versao": 0, "herda": false, "modulos": []string{"vendas"}, "propostas": []string{}, "dias": 0, "campos": map[string]string{}}
	expect(t, c.do("PUT", "/v1/acesso/ia?sujeito_tipo=empresa", rascunho), 200)
	expect(t, c.do("POST", "/v1/acesso/ia/publicar?sujeito_tipo=empresa", map[string]any{"versao": 1}), 200)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE acesso_config SET modo = '{"ia":"ativo"}'::jsonb WHERE tenant_id = (SELECT id FROM tenants WHERE nome = 'IA Perfil Resumo')`); err != nil {
		t.Fatal(err)
	}
	l.mu.Lock()
	l.reqs = nil
	l.mu.Unlock()
	var id string
	for i := 0; i < 12; i++ {
		r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "pergunta qualquer sobre o caixa", "conversa_id": id})
		expect(t, r, 200)
		id, _ = r.M()["conversa_id"].(string)
	}
	n := len(l.reqs)
	if n == 0 || strings.Contains(l.ferramentas(n-1), "listar_contas_a_receber") || !strings.Contains(l.corpo(n-1), "Neste perfil") {
		t.Fatalf("o perfil deveria tirar a ferramenta do financeiro e entrar no prompt: %s", l.ferramentas(n-1))
	}
	var resumo string
	if err := h.db.Sys.QueryRow(ctx, `SELECT coalesce(resumo, '') FROM ia_conversas WHERE id = $1`, id).Scan(&resumo); err != nil || resumo != "" {
		t.Fatalf("com perfil de IA a conversa não usa o resumo: %q %v", resumo, err)
	}
	if n > 13 {
		t.Fatalf("sem resumo não há chamada extra ao provedor: %d chamadas", n)
	}
}

type chamadaAnthropic struct {
	beta  string
	corpo map[string]any
	bruto string
}

func servidorAnthropicCompactacao(t *testing.T, recusarStatus *atomic.Int32, blocoAssinado, resumoFallback string) (*httptest.Server, *[]chamadaAnthropic, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	var chamadas []chamadaAnthropic
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != chaveAnthropicTeste || r.Header.Get("anthropic-version") != "2023-06-01" {
			t.Errorf("pedido Anthropic fora do contrato: path=%s version=%s", r.URL.Path, r.Header.Get("anthropic-version"))
		}
		b, _ := io.ReadAll(r.Body)
		var corpo map[string]any
		_ = json.Unmarshal(b, &corpo)
		mu.Lock()
		chamadas = append(chamadas, chamadaAnthropic{beta: r.Header.Get("anthropic-beta"), corpo: corpo, bruto: string(b)})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if _, temCompactacao := corpo["compaction"]; temCompactacao {
			if st := int(recusarStatus.Load()); st > 0 {
				w.WriteHeader(st)
				_, _ = fmt.Fprintf(w, `{"type":"error","error":{"type":"invalid_request_error","message":"recusa simulada %d"}}`, st)
				return
			}
			_, _ = fmt.Fprintf(w, `{"model":"claude-sonnet-5-5","stop_reason":"compaction","content":[%s],"usage":{"iterations":[{"type":"compaction","input_tokens":120,"output_tokens":30}]}}`, blocoAssinado)
			return
		}
		sys, _ := corpo["system"].(string)
		if strings.Contains(sys, "Você resume a conversa") {
			txt, _ := json.Marshal(resumoFallback)
			_, _ = fmt.Fprintf(w, `{"model":"claude-sonnet-5-5","content":[{"type":"text","text":%s}],"usage":{"input_tokens":90,"output_tokens":20}}`, txt)
			return
		}
		_, _ = w.Write([]byte(`{"model":"claude-sonnet-5-5","content":[{"type":"text","text":"Entendido."}],"usage":{"input_tokens":50,"output_tokens":10}}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &chamadas, &mu
}

// IA-V2-03: contrato de ponta a ponta da compactação da Anthropic (cabeçalho beta, corpo, reenvio do bloco e fallback para o resumo próprio em 4xx/5xx).
func TestIAV203CompactacaoAnthropicFallback(t *testing.T) {
	const blocoAssinado = `{"type":"compaction","content":"Padaria Estrela prefere boleto.","signature":"sig-compacta-1"}`

	t.Run("compactacao aceita guarda o bloco assinado e o reenvia com cabecalho beta", func(t *testing.T) {
		var recusar atomic.Int32
		srv, chamadas, mu := servidorAnthropicCompactacao(t, &recusar, blocoAssinado, "Resumo fallback nao esperado.")
		h, c := subirComIA(t, ai.Config{Provedor: "anthropic", AnthropicKey: chaveAnthropicTeste, AnthropicBaseURL: srv.URL}, "IA Compacta OK")
		expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"resumo"}}), 200)

		var id string
		for i := 0; i < 8; i++ {
			msg := "pergunta qualquer sobre o caixa"
			if i == 0 {
				msg = "Lembre que a padaria Estrela prefere boleto"
			}
			r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": msg, "conversa_id": id})
			expect(t, r, 200)
			id, _ = r.M()["conversa_id"].(string)
		}

		var resumo, bloco string
		var cobertas int
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT resumo, resumo_bloco, resumo_msgs FROM ia_conversas WHERE id = $1`, id).Scan(&resumo, &bloco, &cobertas); err != nil {
			t.Fatal(err)
		}
		if resumo != "Padaria Estrela prefere boleto." || bloco != blocoAssinado || cobertas != 6 {
			t.Fatalf("banco: resumo=%q bloco=%q cobertas=%d", resumo, bloco, cobertas)
		}

		mu.Lock()
		defer mu.Unlock()
		var viuCompacta, viuReenvio bool
		for _, ch := range *chamadas {
			if comp, ok := ch.corpo["compaction"].(map[string]any); ok {
				viuCompacta = true
				if ch.beta != "compact-2026-09-04" || comp["type"] != "summarize" {
					t.Fatalf("pedido de compactação fora do contrato: beta=%q corpo=%s", ch.beta, ch.bruto)
				}
			} else if strings.Contains(ch.bruto, blocoAssinado) {
				viuReenvio = true
				if ch.beta != "compact-2026-09-04" {
					t.Fatalf("reenvio do bloco sem cabeçalho beta: %s", ch.bruto)
				}
			}
		}
		if !viuCompacta || !viuReenvio {
			t.Fatalf("faltou chamada esperada: compacta=%v reenvio=%v", viuCompacta, viuReenvio)
		}
	})

	for _, tc := range []struct {
		nome   string
		status int32
	}{
		{nome: "recusa 4xx cai para o resumo proprio", status: http.StatusBadRequest},
		{nome: "recusa 5xx cai para o resumo proprio", status: http.StatusServiceUnavailable},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			var recusar atomic.Int32
			recusar.Store(tc.status)
			const resumoProprio = "Resumo proprio: Padaria Estrela prefere boleto."
			srv, chamadas, mu := servidorAnthropicCompactacao(t, &recusar, blocoAssinado, resumoProprio)
			nomeEmp := fmt.Sprintf("IA Compacta %d", tc.status)
			h, c := subirComIA(t, ai.Config{Provedor: "anthropic", AnthropicKey: chaveAnthropicTeste, AnthropicBaseURL: srv.URL}, nomeEmp)
			expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"resumo"}}), 200)

			var id string
			for i := 0; i < 9; i++ {
				msg := "pergunta qualquer sobre o caixa"
				if i == 0 {
					msg = "Lembre que a padaria Estrela prefere boleto e contato ana@nitrous.test"
				}
				r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": msg, "conversa_id": id})
				expect(t, r, 200)
				id, _ = r.M()["conversa_id"].(string)
			}

			var resumo, bloco string
			var cobertas int
			if err := h.db.Sys.QueryRow(context.Background(), `SELECT resumo, resumo_bloco, resumo_msgs FROM ia_conversas WHERE id = $1`, id).Scan(&resumo, &bloco, &cobertas); err != nil {
				t.Fatal(err)
			}
			if resumo != resumoProprio || bloco != "" || cobertas != 6 {
				t.Fatalf("banco após fallback: resumo=%q bloco=%q cobertas=%d", resumo, bloco, cobertas)
			}

			var reservado, liquidado, total int
			if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE estado='reservado'), count(*) FILTER (WHERE estado='liquidado'), count(*)
				FROM ia_gastos g JOIN tenants t ON t.id = g.tenant_id WHERE t.nome = $1`, nomeEmp).Scan(&reservado, &liquidado, &total); err != nil {
				t.Fatal(err)
			}
			// 9 turnos + 1 resumo próprio = 10 liquidados; a reserva da compactação recusada foi removida por Cancelar.
			if reservado != 0 || liquidado != 10 || total != 10 {
				t.Fatalf("razão após fallback: reservado=%d liquidado=%d total=%d", reservado, liquidado, total)
			}

			mu.Lock()
			defer mu.Unlock()
			var viuTentativa, viuFallback, viuTurnoComTexto bool
			for _, ch := range *chamadas {
				if _, ok := ch.corpo["compaction"]; ok {
					viuTentativa = true
					if ch.beta != "compact-2026-09-04" {
						t.Fatalf("tentativa de compactação sem beta: %q", ch.beta)
					}
					continue
				}
				sys, _ := ch.corpo["system"].(string)
				if strings.Contains(sys, "Você resume a conversa") {
					viuFallback = true
					if ch.beta != "" {
						t.Fatalf("fallback do resumo não deve enviar cabeçalho beta: %q", ch.beta)
					}
					if !strings.Contains(ch.bruto, "padaria Estrela") || strings.Contains(ch.bruto, "ana@nitrous.test") {
						t.Fatalf("conteúdo do fallback inválido: %s", ch.bruto)
					}
					continue
				}
				if strings.Contains(ch.bruto, resumoProprio) {
					viuTurnoComTexto = true
					if ch.beta != "" {
						t.Fatalf("turno com resumo em texto não deve enviar cabeçalho beta: %q", ch.beta)
					}
				}
			}
			if !viuTentativa || !viuFallback || !viuTurnoComTexto {
				t.Fatalf("sequência esperada incompleta: tentativa=%v fallback=%v turno=%v", viuTentativa, viuFallback, viuTurnoComTexto)
			}
		})
	}

	t.Run("recusa depois de compactacao gravada preserva o resumo anterior no fallback e limpa o bloco", func(t *testing.T) {
		var recusar atomic.Int32
		const resumoAtualizado = "Resumo proprio atualizado: Padaria Estrela prefere boleto e entrega terca."
		srv, chamadas, mu := servidorAnthropicCompactacao(t, &recusar, blocoAssinado, resumoAtualizado)
		h, c := subirComIA(t, ai.Config{Provedor: "anthropic", AnthropicKey: chaveAnthropicTeste, AnthropicBaseURL: srv.URL}, "IA Compacta Troca")
		expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"resumo"}}), 200)

		var id string
		for i := 0; i < 8; i++ {
			msg := "pergunta qualquer sobre o caixa"
			if i == 0 {
				msg = "Lembre que a padaria Estrela prefere boleto"
			}
			r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": msg, "conversa_id": id})
			expect(t, r, 200)
			id, _ = r.M()["conversa_id"].(string)
		}
		// Agora a API passa a recusar a compactação; os próximos 3 turnos completam o segundo lote de 6 mensagens.
		recusar.Store(http.StatusBadRequest)
		for i := 0; i < 3; i++ {
			r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "mais uma pergunta sobre entregas", "conversa_id": id})
			expect(t, r, 200)
		}

		var resumo, bloco string
		var cobertas int
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT resumo, resumo_bloco, resumo_msgs FROM ia_conversas WHERE id = $1`, id).Scan(&resumo, &bloco, &cobertas); err != nil {
			t.Fatal(err)
		}
		if resumo != resumoAtualizado || bloco != "" || cobertas != 12 {
			t.Fatalf("banco após troca para fallback: resumo=%q bloco=%q cobertas=%d", resumo, bloco, cobertas)
		}

		mu.Lock()
		defer mu.Unlock()
		var viuFallbackComAnterior bool
		for _, ch := range *chamadas {
			if _, ok := ch.corpo["compaction"]; ok {
				continue
			}
			sys, _ := ch.corpo["system"].(string)
			if strings.Contains(sys, "Você resume a conversa") {
				if ch.beta != "" || strings.Contains(ch.bruto, blocoAssinado) {
					t.Fatalf("fallback não deve levar beta nem bloco assinado: beta=%q corpo=%s", ch.beta, ch.bruto)
				}
				if strings.Contains(ch.bruto, "RESUMO ATUAL:\\nPadaria Estrela prefere boleto.") {
					viuFallbackComAnterior = true
				}
			}
		}
		if !viuFallbackComAnterior {
			t.Fatal("fallback não preservou o resumo anterior em RESUMO ATUAL")
		}
	})
}
