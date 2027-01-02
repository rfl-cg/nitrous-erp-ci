package app_test

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
)

// SEG-77, revisão: o que acontece ao redor das proteções.

func emergencia(t *testing.T, dono *client, ligada bool) {
	t.Helper()
	expect(t, dono.do("PUT", "/v1/plataforma/protecao/somente-leitura", map[string]any{"ligada": ligada, "motivo": "incidente em análise"}), 200)
}

func idDaEmpresaNome(t *testing.T, h *harness, nome string) (id uuid.UUID) {
	t.Helper()
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = $1`, nome).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return
}

// B2: a conferência do pedido do campo não grava nada; recusá-la mandava o pedido guardado no aparelho para «Para conferir».
func TestPlataformaEmergenciaNaoBarraAConferenciaDoCampo(t *testing.T) {
	h, dono := setupProtecao(t, nil)
	loja, _ := h.empresa("Loja Conferencia")
	emergencia(t, dono, true)
	r := loja.do("POST", "/v1/campo/conferir", map[string]any{})
	if strings.Contains(string(r.Body), "somente-leitura-emergencia") {
		t.Fatalf("a conferência não grava: %d %s", r.Status, r.Body)
	}
	expect(t, loja.do("POST", "/v1/clientes", map[string]any{}), 409)
}

// B4: o atendente do WhatsApp não responde durante a emergência (a mensagem não entra em fila para depois) e volta depois.
func TestPlataformaEmergenciaParaOAtendente(t *testing.T) {
	h, dono := setupProtecao(t, nil)
	h.empresa("Loja Atendente")
	id := idDaEmpresaNome(t, h, "Loja Atendente")
	// o atendente chama a regra já com a empresa no contexto (atendimentoia.tratar)
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: id, Tipo: "sistema", Canal: "sistema"})
	liberada := func() bool { return h.app.AtendimentoIA.EmpresaLiberada(ctx, id) }
	if !liberada() {
		t.Fatal("sem emergência, o atendente responde")
	}
	emergencia(t, dono, true)
	if liberada() {
		t.Fatal("durante a emergência, o atendente não responde")
	}
	emergencia(t, dono, false)
	if !liberada() {
		t.Fatal("depois de desativar, o atendente volta a responder")
	}
}

// N3: revogar acesso é a ação de um incidente e continua durante a emergência.
func TestPlataformaEmergenciaPermiteRevogarAcessos(t *testing.T) {
	h, dono := setupProtecao(t, nil)
	adm, _ := h.empresa("Loja Revogacao")
	outro, _ := usuarioComPerms(t, h, adm, "Pessoa Revogada", "revogada@nitrous.test", []string{"cadastros.clientes.ver"})
	var eu map[string]any
	outro.do("GET", "/v1/auth/me", nil).JSON(&eu)
	var funcionario string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM funcionarios WHERE user_id = $1`, eu["user_id"]).Scan(&funcionario); err != nil {
		t.Fatal(err)
	}
	emergencia(t, dono, true)
	expect(t, adm.do("POST", "/v1/usuarios/"+eu["user_id"].(string)+"/sessoes/encerrar-todas", map[string]any{"motivo": "acesso indevido"}), 200)
	expect(t, adm.do("DELETE", "/v1/funcionarios/"+funcionario, nil), 204)
}

// N4: o dono não bloqueia o endereço de uma sessão recente dele, e a prévia diz quem está na faixa antes de confirmar.
func TestPlataformaBloqueioConfereSessoesRecentes(t *testing.T) {
	h, dono := setupProtecao(t, nil)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO plataforma_sessoes (familia_id, user_id, email, ip) VALUES (gen_random_uuid(), gen_random_uuid(), $1, '198.51.100.20')`, emailDono); err != nil {
		t.Fatal(err)
	}
	r := dono.do("POST", "/v1/plataforma/protecao/bloqueios", map[string]any{"endereco": "198.51.100.0/24", "motivo": "ataque repetido de senha"})
	expect(t, r, 422)

	h.empresa("Loja Na Faixa")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE refresh_tokens SET ip_rede = '203.0.*.*' WHERE tenant_id = $1`, idDaEmpresaNome(t, h, "Loja Na Faixa")); err != nil {
		t.Fatal(err)
	}
	r = dono.do("GET", "/v1/plataforma/protecao/bloqueios/previa?endereco=203.0.113.0/24", nil)
	expect(t, r, 200)
	if r.M()["sessoes"].(float64) != 1 || !strings.Contains(string(r.Body), "Loja Na Faixa") {
		t.Fatalf("prévia: %s", r.Body)
	}
	expect(t, dono.do("GET", "/v1/plataforma/protecao/bloqueios/previa?endereco=10.0.0.1", nil), 422)
}

// N6: sem conseguir ler o estado, as gravações não voltam ao banco (nem ao log) a cada chamada.
func TestPlataformaEmergenciaFalhaDeLeituraNaoRepete(t *testing.T) {
	h, _ := setupProtecao(t, nil)
	loja, _ := h.empresa("Loja Falha Leitura")
	ctx := context.Background()
	devolver := func() {
		if _, err := h.db.Sys.Exec(ctx, `GRANT SELECT ON plataforma_config TO nitrous_sys`); err != nil {
			t.Error(err)
		}
	}
	if _, err := h.db.Sys.Exec(ctx, `REVOKE SELECT ON plataforma_config FROM nitrous_sys`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(devolver)
	log, anterior := &registroSeguro{}, slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(log, nil)))
	t.Cleanup(func() { slog.SetDefault(anterior) })

	depois := time.Now().Add(time.Minute) // o estado em memória venceu
	h.app.Plataforma.Now = func() time.Time { return depois }
	for range 5 {
		loja.do("POST", "/v1/clientes", map[string]any{})
	}
	if n := strings.Count(log.texto(), "somente leitura de emergência"); n != 1 {
		t.Fatalf("a falha foi registrada %d vez(es), e não uma: %s", n, log.texto())
	}
}

// N7: token vencido, ainda que nunca revogado, não é sessão aberta.
func TestPlataformaEncerrarSessoesNaoContaVencida(t *testing.T) {
	h, dono := setupProtecao(t, nil)
	_, email := h.empresa("Loja Vencida")
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO refresh_tokens (id, tenant_id, user_id, token_hash, loja_id, expires_at, family_id)
		SELECT gen_random_uuid(), tenant_id, user_id, 'vencido-seg77', loja_id, now() - interval '1 day', gen_random_uuid() FROM refresh_tokens WHERE tenant_id = $1 LIMIT 1`,
		idDaEmpresaNome(t, h, "Loja Vencida")); err != nil {
		t.Fatal(err)
	}
	var abertas float64
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(DISTINCT family_id) FROM refresh_tokens WHERE tenant_id = $1 AND revoked_at IS NULL AND expires_at > now()`,
		idDaEmpresaNome(t, h, "Loja Vencida")).Scan(&abertas); err != nil {
		t.Fatal(err)
	}
	r := dono.do("POST", "/v1/plataforma/protecao/sessoes/encerrar", map[string]any{"email": email, "motivo": "aparelho perdido na loja"})
	expect(t, r, 200)
	if r.M()["sessoes"].(float64) != abertas {
		t.Fatalf("contagem: %s (abertas: %v)", r.Body, abertas)
	}
}
