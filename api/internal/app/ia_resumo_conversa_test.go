package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"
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
