package app_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/app"
	"nitrous/api/internal/platform/config"
)

func appIAFake(t *testing.T, h *harness) {
	t.Helper()
	cfg := config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true, AI: ai.Config{Fake: true}}
	srv := httptest.NewServer(app.New(cfg, h.db).Router)
	t.Cleanup(srv.Close)
	h.srv = srv
}

// IA-V2-08: votar, trocar o voto, tirar o voto, ver o resumo da empresa e exportar sem o texto das conversas.
func TestIAFeedback(t *testing.T) {
	h := setup(t)
	appIAFake(t, h)
	c, _ := h.empresa("Joinha IA A")
	var r struct {
		MensagemID string `json:"mensagem_id"`
		Resposta   string `json:"resposta"`
		ConversaID string `json:"conversa_id"`
	}
	// desligado por padrão: a resposta não traz o id e o voto é recusado
	c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"}).JSON(&r)
	if r.MensagemID != "" {
		t.Fatalf("sem o recurso a resposta não deveria trazer mensagem_id: %+v", r)
	}
	// O UUID nulo é barrado pela guarda de IDs antes do serviço. Use a resposta recém-gravada.
	var respostaID string
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT id FROM ia_mensagens WHERE conversa_id = $1 AND papel = 'assistente'`, r.ConversaID).Scan(&respostaID); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("PUT", "/v1/ia/mensagens/"+respostaID+"/voto", map[string]any{"voto": "positivo"}), 409)

	expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"joinha"}}), 200)
	r.MensagemID = ""
	c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "cadastre o cliente chamado Joinha Teste"}).JSON(&r)
	if r.MensagemID == "" {
		t.Fatalf("com o recurso a resposta traz mensagem_id: %+v", r)
	}
	url := "/v1/ia/mensagens/" + r.MensagemID + "/voto"
	var v struct{ Voto, Motivo string }
	expect(t, c.do("PUT", url, map[string]any{"voto": "negativo", "motivo": "Errou o nome. Fale com maria@cliente.nitrous.test"}), 200)
	var conv struct {
		Mensagens []struct{ ID, Voto, Papel string } `json:"mensagens"`
	}
	c.do("GET", "/v1/ia/conversas/"+r.ConversaID, nil).JSON(&conv)
	achou := false
	for _, m := range conv.Mensagens {
		if m.ID == r.MensagemID && m.Voto == "negativo" {
			achou = true
		}
		if m.Papel == "usuario" && (m.ID != "" || m.Voto != "") {
			t.Errorf("a mensagem da pessoa não é votável: %+v", m)
		}
	}
	if !achou {
		t.Fatalf("o voto não aparece na conversa: %+v", conv)
	}
	// trocar o voto não duplica
	expect(t, c.do("PUT", url, map[string]any{"voto": "positivo", "motivo": "ignorado"}), 200)
	c.do("PUT", url, map[string]any{"voto": "positivo"}).JSON(&v)
	if v.Voto != "positivo" || v.Motivo != "" {
		t.Fatalf("voto: %+v", v)
	}
	var resumo struct {
		Positivos, Negativos int
		PorFerramenta        []struct {
			Ferramenta           string
			Positivos, Negativos int
		} `json:"por_ferramenta"`
	}
	c.do("GET", "/v1/ia/joinha/resumo", nil).JSON(&resumo)
	if resumo.Positivos != 1 || resumo.Negativos != 0 || len(resumo.PorFerramenta) != 1 || resumo.PorFerramenta[0].Ferramenta != "propor_criar_cliente" {
		t.Fatalf("resumo: %+v", resumo)
	}
	// o motivo guardado não leva e-mail; a exportação não leva o texto da conversa
	expect(t, c.do("PUT", url, map[string]any{"voto": "negativo", "motivo": "Errou o nome. Fale com maria@cliente.nitrous.test"}), 200)
	ex := c.do("GET", "/v1/ia/joinha/exportar", nil)
	expect(t, ex, 200)
	if strings.Contains(string(ex.Body), "maria@") || strings.Contains(string(ex.Body), "Joinha Teste") || !strings.Contains(string(ex.Body), `"negativo"`) {
		t.Fatalf("exportação: %s", ex.Body)
	}
	// tirar o voto
	expect(t, c.do("PUT", url, map[string]any{"voto": "nenhum"}), 200)
	c.do("GET", "/v1/ia/joinha/resumo", nil).JSON(&resumo)
	if resumo.Positivos+resumo.Negativos != 0 {
		t.Fatalf("o voto deveria sair: %+v", resumo)
	}
	// a mensagem da própria pessoa (papel «usuario») não recebe voto
	var idUsuario string
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT id FROM ia_mensagens WHERE conversa_id = $1 AND papel = 'usuario'`, r.ConversaID).Scan(&idUsuario); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("PUT", "/v1/ia/mensagens/"+idUsuario+"/voto", map[string]any{"voto": "positivo"}), 404)
}

func TestIsolamentoIAFeedback(t *testing.T) {
	h := setup(t)
	appIAFake(t, h)
	a, _ := h.empresa("Joinha Isola A")
	b, _ := h.empresa("Joinha Isola B")
	expect(t, a.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"joinha"}}), 200)
	expect(t, b.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"joinha"}}), 200)
	var r struct {
		MensagemID string `json:"mensagem_id"`
	}
	a.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": "oi"}).JSON(&r)
	expect(t, a.do("PUT", "/v1/ia/mensagens/"+r.MensagemID+"/voto", map[string]any{"voto": "positivo"}), 200)
	// a outra empresa não vota na resposta alheia nem enxerga o voto
	expect(t, b.do("PUT", "/v1/ia/mensagens/"+r.MensagemID+"/voto", map[string]any{"voto": "negativo"}), 404)
	var rb struct{ Positivos, Negativos int }
	b.do("GET", "/v1/ia/joinha/resumo", nil).JSON(&rb)
	if rb.Positivos+rb.Negativos != 0 {
		t.Fatalf("B viu votos da A: %+v", rb)
	}
	ctx := context.Background()
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM ia_feedback`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS falhou em ia_feedback: %d linhas sem tenant (%v)", n, err)
	}
	// FK composta: um voto da B não pode apontar para a mensagem da A
	var tenantB, userB string
	_ = h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Joinha Isola B'`).Scan(&tenantB)
	_ = h.db.Sys.QueryRow(ctx, `SELECT id::text FROM users WHERE tenant_id = $1 LIMIT 1`, tenantB).Scan(&userB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO ia_feedback (id, tenant_id, mensagem_id, usuario_id, voto) VALUES (gen_random_uuid(), $1, $2::uuid, $3, 1)`, tenantB, r.MensagemID, userB)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
}
