package app_test

// CD-41: a parada, o teto do sistema e o teto mensal do console alcançam TODA chamada paga, inclusive a leitura de encartes e a sugestão de
// permissões; e a empresa recebe um texto verdadeiro para a causa. O provedor é falso: nenhuma chamada paga.

import (
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/authctx"
)

// chamadasPagas faz as quatro leituras que não são conversa e devolve o código da recusa de cada uma (vazio = a IA respondeu).
func chamadasPagas(t *testing.T, c *client, emp string, doSistema bool) map[string]string {
	t.Helper()
	out := map[string]string{}
	recusa := func(nome string, r resp) {
		t.Helper()
		if r.Status == 200 {
			out[nome] = ""
			return
		}
		expect(t, r, 409)
		tipo, _ := r.M()["type"].(string)
		out[nome] = strings.TrimPrefix(tipo, "/problemas/")
	}
	recusa("permissoes", c.do("POST", "/v1/grupos/sugerir-permissoes", map[string]any{"descricao": "Caixa da loja"}))
	r := c.do("POST", "/v1/precos-concorrentes/envios", map[string]any{"empresa_id": emp, "tipo": "texto", "texto": "Detergente 1,99"})
	expect(t, r, 201)
	recusa("monitor", c.do("POST", "/v1/precos-concorrentes/envios/"+r.M()["id"].(string)+"/ler", nil))
	for nome, r := range map[string]resp{"pedido": lerArquivo(c, "image/jpeg", jpegDeTeste(t), ""), "fachada": lerFachada(c, jpegComExif(t))} {
		expect(t, r, 200)
		m := r.M()
		motivo, _ := m["motivo"].(string)
		if motivo == "nada_legivel" {
			motivo = ""
		}
		if motivo != "" && (m["aviso"] == nil || strings.Contains(m["aviso"].(string), "configurações da empresa") == doSistema) {
			t.Fatalf("%s: o texto da recusa não diz a causa certa: %s", nome, r.Body)
		}
		out[nome] = motivo
	}
	return out
}

func TestIAConsoleAlcancaTodaChamadaPaga(t *testing.T) {
	ia := novaIAMonitor(t, `{"linhas":[],"produtos":[{"nome":"Detergente","preco":1.99,"unidade":"un","qtd":1}],"permissoes":[],"explicacao":"x"}`)
	h := setupConcorrentes(t, ia, nil)
	c, e := h.empresa("Loja sob controle do console")
	emp := empresaConc(t, c, "Atacado Exemplo")
	id := tenantDe(t, h, e)
	limite := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM plataforma_ia_limites`); err != nil {
			t.Fatal(err)
		}
		if sql != "" {
			if _, err := h.db.Sys.Exec(context.Background(), sql, args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, caso := range []struct{ nome, codigo, sql string }{
		{"parar toda a IA", iagasto.CodigoDesligada, `INSERT INTO plataforma_ia_limites (parada_total) VALUES (true)`},
		{"funções desativadas", iagasto.CodigoDesligada, `INSERT INTO plataforma_ia_limites (funcoes_paradas) VALUES ('{permissoes,monitor,ler_pedido,fachada}')`},
		{"teto mensal", iagasto.CodigoTetoPlataforma, `INSERT INTO plataforma_ia_limites (teto_mensal_microusd) VALUES (0)`},
		{"teto diário do sistema", iagasto.CodigoTeto, `INSERT INTO plataforma_ia_limites (empresa_id, teto_diario_microusd) SELECT id, 0 FROM tenants`},
	} {
		limite(caso.sql)
		for nome, codigo := range chamadasPagas(t, c, emp, true) {
			if codigo != caso.codigo {
				t.Errorf("%s, %s: código %q, esperado %q", caso.nome, nome, codigo, caso.codigo)
			}
		}
		if n := ia.chamadas.Load(); n != 0 {
			t.Fatalf("%s: o provedor foi chamado %d vezes", caso.nome, n)
		}
	}

	// o que a empresa configurou para o Assistente não alcança o monitor (chave e teto próprios) nem a sugestão de permissões, como antes
	limite("")
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO ia_config (tenant_id, ia_ligada, teto_diario_microusd) VALUES ($1, false, 0)
		ON CONFLICT (tenant_id) DO UPDATE SET ia_ligada = false, teto_diario_microusd = 0`, id); err != nil {
		t.Fatal(err)
	}
	quer := map[string]string{"permissoes": "", "monitor": "", "pedido": iagasto.CodigoDesligada, "fachada": iagasto.CodigoDesligada}
	for nome, codigo := range chamadasPagas(t, c, emp, false) {
		if codigo != quer[nome] {
			t.Errorf("IA da empresa desativada, %s: código %q, esperado %q", nome, codigo, quer[nome])
		}
	}
	if n := ia.chamadas.Load(); n != 2 {
		t.Fatalf("só o monitor e a sugestão chamam o provedor: %d", n)
	}
	// e o gasto dos dois entra no razão sem consumir o teto da empresa
	if n := contar(t, h, `SELECT count(*) FROM ia_gastos WHERE tenant_id = $1 AND origem IN ('monitor', 'permissoes') AND estado = 'liquidado'`, id); n != 2 {
		t.Fatalf("linhas no razão: %d", n)
	}
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: id, Tipo: "sistema", TodasLojas: true})
	if u, err := iagasto.New(h.api).Uso(ctx); err != nil || u.GastoMicroUSD != 0 || u.AvisoSistema != "" {
		t.Fatalf("uso da empresa: %+v %v", u, err)
	}
	// com um controle do console, o painel sabe que a causa não é da empresa
	limite(`INSERT INTO plataforma_ia_limites (empresa_id, teto_diario_microusd) VALUES ($1, 0)`, id)
	if u, err := iagasto.New(h.api).Uso(ctx); err != nil || !strings.Contains(u.AvisoSistema, "definido pelo sistema") {
		t.Fatalf("aviso do sistema: %+v %v", u, err)
	}
	// e o painel do Assistente recebe o mesmo aviso pela rota dele
	if r := c.do("GET", "/v1/ia/uso", nil); r.Status != 200 || !strings.Contains(string(r.Body), `"aviso_sistema"`) {
		t.Fatalf("uso pela rota: %d %s", r.Status, r.Body)
	}
}
