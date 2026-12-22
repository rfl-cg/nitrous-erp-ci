package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// PERM-13b: aviso de aprovação por WhatsApp (desligado por padrão), valor máximo de quem aprova e hash da venda com parcelas.
// Só o provedor de mensagem falso; nada sai de verdade.

const limiteAprovar = "alcada.aprovacao_valor_max"

func usuarioDe(t *testing.T, h *harness, tenant any, inicioEmail string) string {
	t.Helper()
	var id string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM users WHERE tenant_id=$1 AND email LIKE $2 || '%'`, tenant, inicioEmail).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestAcessoPERM13bAvisoWhatsApp(t *testing.T) {
	h := setup(t)
	x := montarMsg(t, h, "Aprova Zap", 0)
	c := x.c
	v := montarVendas(t, c)
	a, _ := usuarioNoGrupo(t, h, c, "Aprovazap", []string{"alcada.aprovar", "alcada.ver"})
	gravarCelular(t, h, x.tenant, true)
	definirAlcada(t, c, "venda", "70,00", true, nil)
	pedir := func() {
		solicitar(t, c, "venda", orcamentoAlcadaVenda(t, c, v, "5", "", "78,00"))
		rodadas(t, h, 2)
	}
	zaps := func() int { return contar(t, h, `SELECT count(*) FROM msg_outbox WHERE origem='aprovacao'`) }
	pedir()
	if n := zaps(); n != 0 {
		t.Fatalf("desligado por padrão: %d", n)
	}
	var prefs struct {
		Avisos []struct {
			Chave              string `json:"chave"`
			Whatsapp           bool   `json:"whatsapp"`
			WhatsappDisponivel bool   `json:"whatsapp_disponivel"`
		} `json:"avisos"`
	}
	a.do("GET", "/v1/notificacoes/preferencias", nil).JSON(&prefs)
	for _, p := range prefs.Avisos {
		if p.Whatsapp || p.WhatsappDisponivel != (p.Chave == "aprovacao_pedida") {
			t.Fatalf("preferência inesperada: %+v", p)
		}
	}
	expect(t, a.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "aprovacao_decidida", "sino": true, "whatsapp": true}}}), 422)
	expect(t, a.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "aprovacao_pedida", "sino": true, "whatsapp": true}}}), 200)
	// salvar sem o campo mantém ligado
	expect(t, a.do("PUT", "/v1/notificacoes/preferencias", map[string]any{"avisos": []map[string]any{{"aviso": "aprovacao_pedida", "sino": true}}}), 200)
	pedir()
	if n := zaps(); n != 1 {
		t.Fatalf("um aviso só para quem ligou: %d", n)
	}
	var texto string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT texto FROM msg_outbox WHERE origem='aprovacao'`).Scan(&texto); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(texto, "Aprovação pedida") || strings.Contains(texto, "R$") {
		t.Fatalf("texto sem valor: %q", texto)
	}
}

func TestAcessoPERM13bValorMaximo(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Teto Aprova")
	tenant := tenantDe(t, h, email)
	v := montarVendas(t, c)
	a, _ := usuarioNoGrupo(t, h, c, "Comteto", []string{"alcada.aprovar", "alcada.ver"})
	b, _ := usuarioNoGrupo(t, h, c, "Semteto", []string{"alcada.aprovar", "alcada.ver"})
	aID := usuarioDe(t, h, tenant, "comteto")
	definirAlcada(t, c, "venda", "70,00", true, nil)
	pedir := func() string { return solicitar(t, c, "venda", orcamentoAlcadaVenda(t, c, v, "5", "", "78,00")) }
	decide := func(u *client, ap, acao string, status int) {
		expect(t, u.do("POST", "/v1/aprovacoes/"+ap+"/"+acao, map[string]any{"motivo": "x"}), status)
	}
	podeDecidir := func(u *client, ap string) bool {
		var pag struct {
			Items []struct {
				ID          string `json:"id"`
				PodeDecidir bool   `json:"pode_decidir"`
				Rota        string `json:"rota"`
			} `json:"items"`
		}
		u.do("GET", "/v1/aprovacoes?estado=pendente", nil).JSON(&pag)
		for _, i := range pag.Items {
			if i.ID == ap {
				if !strings.HasPrefix(i.Rota, "/orcamentos/") {
					t.Fatalf("link do documento: %q", i.Rota)
				}
				return i.PodeDecidir
			}
		}
		t.Fatal("pedido fora da lista")
		return false
	}
	ap := pedir()
	if !podeDecidir(a, ap) {
		t.Fatal("sem valor máximo nada muda")
	}
	expect(t, limites8(c, "usuario", aID, linha8(limiteAprovar, "valor", "50", "")), 200)
	if podeDecidir(a, ap) || !podeDecidir(b, ap) {
		t.Fatal("o máximo vale só para quem o tem")
	}
	decide(a, ap, "aprovar", 403)
	decide(a, ap, "rejeitar", 403)
	decide(b, ap, "aprovar", 200)
	// substituir quem tem máximo não dá mais do que ele pode, e o contrário também não
	bID := usuarioDe(t, h, tenant, "semteto")
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO aprovacao_substitutos(tenant_id,titular_id,usuario_id,tipo,inicio,fim) VALUES ($1,$2,$3,'venda',now()-interval '1 minute',now()+interval '1 hour')`, tenant, aID, bID); err != nil {
		t.Fatal(err)
	}
	ap = pedir()
	decide(b, ap, "aprovar", 403)
	// teto maior que o pedido volta a permitir
	expect(t, limites8(c, "usuario", aID, linha8(limiteAprovar, "valor", "78", "")), 200)
	decide(a, ap, "aprovar", 200)
}

func TestAcessoPERM13bValorMaximoDelegado(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Teto Delega")
	tenant := tenantDe(t, h, email)
	v := montarVendas(t, c)
	usuarioNoGrupo(t, h, c, "Delegateto", []string{"alcada.aprovar", "alcada.ver"})
	d, _ := usuarioNoGrupo(t, h, c, "Recebeteto", []string{"alcada.ver"})
	de, para := usuarioDe(t, h, tenant, "delegateto"), usuarioDe(t, h, tenant, "recebeteto")
	definirAlcada(t, c, "venda", "70,00", true, nil)
	modosPERM19(t, h, tenant, `{"delegacao":"ativo","alcada":"ativo"}`)
	expect(t, limites8(c, "usuario", de, linha8(limiteAprovar, "valor", "50", "")), 200)
	expect(t, c.do("POST", "/v1/delegacoes", map[string]any{"de_usuario_id": de, "para_usuario_id": para, "acoes": []string{"alcada.aprovar"}, "motivo": "férias", "fim": time.Now().Add(48 * time.Hour).Format(time.RFC3339)}), 201)
	ap := solicitar(t, c, "venda", orcamentoAlcadaVenda(t, c, v, "5", "", "78,00"))
	expect(t, d.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 403)
	expect(t, limites8(c, "usuario", de, linha8(limiteAprovar, "valor", "100", "")), 200)
	expect(t, d.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200)
}

func TestAcessoPERM13bHashParcelas(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Hash Parcela")
	tenant := tenantDe(t, h, email)
	v := montarVendas(t, c)
	a, _ := usuarioNoGrupo(t, h, c, "Hashaprova", []string{"alcada.aprovar", "alcada.ver"})
	definirAlcada(t, c, "venda", "70,00", true, nil)
	modosPERM19(t, h, tenant, `{"vendas":"ativo"}`)
	novo := func() (string, string) {
		id := orcamentoAlcadaVenda(t, c, v, "5", "", "78,00")
		return id, solicitar(t, c, "venda", id)
	}
	aprovar := func(ap string) { expect(t, a.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200) }
	mudarParcela := func(id string) {
		if _, err := h.db.Sys.Exec(ctx, `UPDATE pedido_parcelas SET vencimento=vencimento+30 WHERE pedido_id=$1`, id); err != nil {
			t.Fatal(err)
		}
	}
	id, ap := novo()
	aprovar(ap)
	if contar(t, h, `SELECT octet_length(hash_alvo) FROM aprovacoes WHERE id=$1`, ap) != 33 {
		t.Fatal("venda nova usa o hash com parcelas")
	}
	mudarParcela(id)
	expect(t, gerarVendaAlcada(c, v, id), 409)
	// pedido aberto pela versão anterior (hash de 32 bytes) segue valendo pela regra antiga
	id, ap = novo()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE aprovacoes SET hash_alvo=app_hash_aprovacao('venda',alvo_id) WHERE id=$1`, ap); err != nil {
		t.Fatal(err)
	}
	aprovar(ap)
	mudarParcela(id)
	expect(t, gerarVendaAlcada(c, v, id), 200)
}

// PERM-25b: a delegação pode levar limite próprio menor que o do delegante, nunca maior, e a mudança posterior do delegante continua valendo.
func TestAcessoPERM25bLimiteProprio(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Limite Delega")
	tenant := tenantDe(t, h, email)
	v := montarVendas(t, c)
	usuarioNoGrupo(t, h, c, "Donolim", []string{"alcada.aprovar", "alcada.ver"})
	d, _ := usuarioNoGrupo(t, h, c, "Cobrelim", []string{"alcada.ver"})
	de, para := usuarioDe(t, h, tenant, "donolim"), usuarioDe(t, h, tenant, "cobrelim")
	definirAlcada(t, c, "venda", "70,00", true, nil)
	modosPERM19(t, h, tenant, `{"delegacao":"ativo","alcada":"ativo"}`)
	expect(t, limites8(c, "usuario", de, linha8(limiteAprovar, "valor", "100", "")), 200)
	delegar := func(limites map[string]string, status int) resp {
		r := c.do("POST", "/v1/delegacoes", map[string]any{"de_usuario_id": de, "para_usuario_id": para, "acoes": []string{"alcada.aprovar"}, "motivo": "férias",
			"fim": time.Now().Add(48 * time.Hour).Format(time.RFC3339), "limites": limites})
		expect(t, r, status)
		return r
	}
	delegar(map[string]string{limiteAprovar: "101"}, 422)
	delegar(map[string]string{"vendas.desconto_pedido_pct": "5"}, 422) // fora das ações delegadas
	delegar(map[string]string{"inventado.chave": "5"}, 422)
	r := delegar(map[string]string{limiteAprovar: "50"}, 201)
	if r.M()["limites"].(map[string]any)[limiteAprovar] != "50" {
		t.Fatalf("limite não voltou: %s", r.Body)
	}
	ap := solicitar(t, c, "venda", orcamentoAlcadaVenda(t, c, v, "5", "", "78,00"))
	expect(t, d.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 403)
	expect(t, c.do("POST", "/v1/delegacoes/"+r.M()["id"].(string)+"/revogar", nil), 204)
	delegar(map[string]string{limiteAprovar: "90"}, 201)
	// o delegante baixa o próprio limite depois: vale o menor
	expect(t, limites8(c, "usuario", de, linha8(limiteAprovar, "valor", "60", "")), 200)
	expect(t, d.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 403)
	expect(t, limites8(c, "usuario", de, linha8(limiteAprovar, "valor", "100", "")), 200)
	expect(t, d.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200)
}

// PERM-28b: a abertura do pedido por quem decide fica registrada uma vez, isolada por empresa.
func TestIsolamentoAcessoPERM28bAberturas(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Aberturas A")
	_, emailB := h.empresa("Aberturas B")
	ta, tb := tenantDe(t, h, email), tenantDe(t, h, emailB)
	v := montarVendas(t, c)
	a, _ := usuarioNoGrupo(t, h, c, "Abre", []string{"alcada.aprovar", "alcada.ver"})
	definirAlcada(t, c, "venda", "70,00", true, nil)
	id := orcamentoAlcadaVenda(t, c, v, "5", "", "78,00")
	ap := solicitar(t, c, "venda", id)
	expect(t, c.do("GET", "/v1/aprovacoes/situacao?tipo=venda&alvo_id="+id, nil), 200) // quem pediu não decide: nada gravado
	for range 2 {
		expect(t, a.do("GET", "/v1/aprovacoes/situacao?tipo=venda&alvo_id="+id, nil), 200)
	}
	if n := contar(t, h, `SELECT count(*) FROM aprovacao_aberturas WHERE aprovacao_id=$1`, ap); n != 1 {
		t.Fatalf("uma abertura: %d", n)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO aprovacao_aberturas(tenant_id,aprovacao_id,usuario_id) SELECT $1,$2,id FROM users WHERE email=$3`, tb, ap, emailB); err == nil {
		t.Fatal("FK cruzada aceita")
	}
	if ta == tb {
		t.Fatal("empresas iguais")
	}
	txEmpresa(t, h, tb, false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM aprovacao_aberturas").Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatal("outra empresa enxerga a abertura")
		}
		return nil
	})
}
