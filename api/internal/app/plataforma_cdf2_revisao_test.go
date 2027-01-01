package app_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Correções da revisão da fase 2 do console: idempotência do chamado, limite diário atômico, Mercado Pago nas integrações e notas internas.

func TestSuporteOrigemDeColegaConflitaELimiteEAtomico(t *testing.T) {
	h := setupNegocio(t)
	a, emailAdm := h.empresa("Suporte Atomico")
	gid := grupoID(t, a, "Vendedor")
	loja := meDe(t, a)["loja_atual"].(map[string]any)["id"].(string)
	expect(t, convite(t, a, "Colega", "colega.suporte@nitrous.test", gid, loja), 201)
	expect(t, redefinir(h, tokenDoEmail(t, h, "colega.suporte@nitrous.test", 1), "senha-colega-123"), 204)
	colega := login(t, h, "colega.suporte@nitrous.test", "senha-colega-123")

	expect(t, a.do("POST", "/v1/suporte/chamados", map[string]any{"mensagem": "relato do administrador", "origem_id": "mesma-origem"}), 201)
	// o mesmo código vindo de outra pessoa da empresa: 409 (e não 500 pelo índice único); o chamado do administrador não vaza
	r := colega.do("POST", "/v1/suporte/chamados", map[string]any{"mensagem": "relato do colega", "origem_id": "mesma-origem"})
	expect(t, r, 409)
	if strings.Contains(string(r.Body), "administrador") {
		t.Fatalf("vazou o relato alheio: %s", r.Body)
	}
	// o administrador reenviando o mesmo código continua idempotente
	expect(t, a.do("POST", "/v1/suporte/chamados", map[string]any{"mensagem": "relato do administrador", "origem_id": "mesma-origem"}), 201)
	if n := contar(t, h, `SELECT count(*) FROM suporte_chamados`); n != 1 {
		t.Fatalf("chamados: %d", n)
	}

	// 30 relatos em paralelo da mesma pessoa: o limite de 20 por dia vale mesmo assim (1 já existe: entram mais 19)
	var wg sync.WaitGroup
	var mu sync.Mutex
	status := map[int]int{}
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r := a.do("POST", "/v1/suporte/chamados", map[string]any{"mensagem": fmt.Sprintf("relato paralelo %d", i)})
			mu.Lock()
			status[r.Status]++
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	if status[201] != 19 || status[409] != 11 || len(status) != 2 {
		t.Fatalf("status dos relatos em paralelo: %v", status)
	}
	if n := contar(t, h, `SELECT count(*) FROM suporte_chamados WHERE tenant_id = $1`, tenantDe(t, h, emailAdm)); n != 20 {
		t.Fatalf("chamados gravados: %d", n)
	}
}

func TestPlataformaIntegracoesMercadoPagoSoEstado(t *testing.T) {
	h := setupNegocio(t)
	dono := donoComDuasEtapas(t, h)
	_, emailA := h.empresa("Integra MP A")
	tA := tenantDe(t, h, emailA)
	var con string
	if err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO integracoes_conexoes (tenant_id, provedor, apelido, ext_conta_id, estado, erro_codigo, erro_msg, ultima_sync_em)
		VALUES ($1, 'mp', 'Conta Secreta MP', 'mp-12345', 'erro', 'E-SEGREDO', 'Token APP_USR-9999 recusado', now() - interval '3 minutes') RETURNING id`, tA).Scan(&con); err != nil {
		t.Fatal(err)
	}
	execSys(t, h, `INSERT INTO integracoes_credenciais (tenant_id, conexao_id, campo, cifrado, expira_em) VALUES ($1, $2, 'access_token', '\xbeef', now() + interval '5 days')`, tA, con)
	execSys(t, h, `INSERT INTO integracoes_eventos (tenant_id, conexao_id, provedor, tipo, resultado, resumo) VALUES ($1, $2, 'mp', 'consulta', 'falhou', 'detalhe-secreto')`, tA, con)
	execSys(t, h, `INSERT INTO integracoes_eventos (tenant_id, conexao_id, provedor, tipo, resultado, resumo) VALUES ($1, $2, 'mp', 'consulta', 'ok', 'tudo certo')`, tA, con)

	var in struct {
		Itens []struct {
			Tipo, Nome, Estado, Situacao string
			Falhas                       int
			Dias                         *int `json:"dias_para_expirar"`
		}
	}
	r := dono.do("GET", "/v1/plataforma/integracoes", nil)
	expect(t, r, 200)
	r.JSON(&in)
	if len(in.Itens) != 1 || in.Itens[0].Tipo != "pagamento" || in.Itens[0].Nome != "mercadopago" || in.Itens[0].Estado != "falhando" || in.Itens[0].Situacao != "critico" || in.Itens[0].Falhas != 1 || in.Itens[0].Dias == nil {
		t.Fatalf("mercado pago: %s", r.Body)
	}
	for _, proibido := range []string{"Conta Secreta", "mp-12345", "E-SEGREDO", "APP_USR", "detalhe-secreto", "beef"} {
		if strings.Contains(string(r.Body), proibido) {
			t.Fatalf("a tela de integrações vazou %q: %s", proibido, r.Body)
		}
	}
}

func TestPlataformaNotasInternasSoODono(t *testing.T) {
	h := setupNegocio(t)
	dono := donoComDuasEtapas(t, h)
	a, emailA := h.empresa("Notas Empresa A")
	tA := tenantDe(t, h, emailA).String()
	rota := "/v1/plataforma/empresas/" + tA + "/notas"

	expect(t, dono.do("POST", rota, map[string]any{"texto": "Combinou desconto de 10% até março", "motivo": "x"}), 422)
	r := dono.do("POST", rota, map[string]any{"texto": "Combinou desconto de 10% até março", "motivo": "registro da conversa de hoje"})
	expect(t, r, 201)
	var nota struct{ ID string }
	r.JSON(&nota)
	var lista []struct{ ID, Texto string }
	dono.do("GET", rota, nil).JSON(&lista)
	if len(lista) != 1 || lista[0].ID != nota.ID {
		t.Fatalf("notas: %+v", lista)
	}
	expect(t, dono.do("GET", "/v1/plataforma/empresas/00000000-0000-0000-0000-000000000009/notas", nil), 404)
	// a empresa não lê, não escreve e o papel da aplicação não toca na tabela
	expect(t, a.do("GET", rota, nil), 404)
	expect(t, a.do("POST", rota, map[string]any{"texto": "tentando anotar", "motivo": "tentativa de escrever"}), 404)
	if _, err := h.api.Sys.Exec(context.Background(), `DELETE FROM plataforma_notas`); err == nil {
		t.Fatal("o nitrous_sys apagou nota (só pode inserir e atualizar)")
	}
	if err := h.api.AppTx(context.Background(), func(tx pgx.Tx) error {
		_, e := tx.Exec(context.Background(), `SELECT * FROM plataforma_notas`)
		return e
	}); err == nil {
		t.Fatal("o papel da aplicação leu plataforma_notas")
	}
	// apagar exige motivo e vai para a auditoria
	expect(t, dono.do("POST", rota+"/"+nota.ID+"/apagar", map[string]any{"motivo": "x"}), 422)
	expect(t, dono.do("POST", rota+"/"+nota.ID+"/apagar", map[string]any{"motivo": "nota registrada na empresa errada"}), 204)
	expect(t, dono.do("POST", rota+"/"+nota.ID+"/apagar", map[string]any{"motivo": "nota registrada na empresa errada"}), 404)
	dono.do("GET", rota, nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("notas depois de apagar: %+v", lista)
	}
	for _, acao := range []string{"nota.criar", "nota.apagar"} {
		if n := contar(t, h, `SELECT count(*) FROM plataforma_auditoria WHERE acao = $1 AND empresa_id = $2`, acao, tA); n != 1 {
			t.Fatalf("auditoria %s: %d", acao, n)
		}
	}
}
