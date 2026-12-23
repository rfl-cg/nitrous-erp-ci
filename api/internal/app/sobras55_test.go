package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// sobras-55, item 1: o campo personalizado de número. Texto digitado é lido em pt-BR (o mesmo leitor do filtro: «1.000» é mil);
// número JSON de quem chama a API guarda o sentido; abrir e gravar sem mexer não muda o valor; impressão e planilhas com vírgula.
func TestSobras55CampoExtraNumero(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Campo Numero")
	x := montarVendas(t, c)
	criar := func(entidade, nome string) string {
		r := c.do("POST", "/v1/campos-extras", map[string]any{"entidade": entidade, "nome": nome, "tipo": "numero", "impressao": "sempre"})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	campo := criar("cliente", "Área")
	var versao any
	novo := func(v any) (string, resp) {
		r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Número", "campos_extras": map[string]any{campo: v}})
		if r.Status != 201 {
			return "", r
		}
		versao = r.M()["atualizado_em"]
		return r.M()["id"].(string), r
	}
	guardado := func(id string) string {
		t.Helper()
		var v string
		if err := h.db.Sys.QueryRow(t.Context(), `SELECT campos_extras->>$2 FROM pessoas WHERE id = $1`, id, campo).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, caso := range []struct {
		enviado any
		quer    string
	}{
		{"1.000", "1000"}, {"1.234", "1234"}, {"1,234", "1.234"}, {"1.000,5", "1000.5"}, {"1.5", "1.5"}, {" 12 ", "12"},
		{1.234, "1.234"}, {1000, "1000"}, {json.Number("0.5"), "0.5"},
	} {
		id, r := novo(caso.enviado)
		if id == "" {
			t.Fatalf("%v: %d %s", caso.enviado, r.Status, r.Body)
		}
		if g := guardado(id); g != caso.quer {
			t.Errorf("%#v gravou %q, quero %q", caso.enviado, g, caso.quer)
		}
	}
	for _, ruim := range []any{"mil", "1,234.56", "1.2.3"} {
		if id, r := novo(ruim); id != "" || r.Status != 422 {
			t.Errorf("%q deveria ser recusado: %d %s", ruim, r.Status, r.Body)
		}
	}

	// ida e volta: ler e gravar o que veio não muda 1.234 em 1234
	id, _ := novo(1.234)
	r := c.do("GET", "/v1/clientes/"+id, nil)
	expect(t, r, 200)
	lido := r.M()["campos_extras"]
	expect(t, c.do("PUT", "/v1/clientes/"+id, map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Número", "campos_extras": lido, "versao": versao}), 200)
	if g := guardado(id); g != "1.234" {
		t.Errorf("ida e volta gravou %q", g)
	}

	// planilha da lista: vírgula decimal e ponto de milhar
	_, _ = novo("1.234.567,5")
	r = c.do("GET", "/v1/clientes/exportar?formato=csv", nil)
	expect(t, r, 200)
	for _, quer := range []string{"1,234", "1.234.567,5", "1.000,5"} {
		if !strings.Contains(string(r.Body), quer) {
			t.Errorf("planilha sem %q: %s", quer, r.Body)
		}
	}
	// relatório (arquivo)
	col := "extra_" + strings.ReplaceAll(campo, "-", "")
	r = c.do("GET", "/v1/relatorios/clientes/exportar?formato=csv&colunas=nome,"+col, nil)
	expect(t, r, 200)
	for _, quer := range []string{"1,234", "1.234.567,5"} {
		if !strings.Contains(string(r.Body), quer) {
			t.Errorf("relatório sem %q: %s", quer, r.Body)
		}
	}

	// impressão da venda
	cv := criar("venda", "Medida")
	cg := criar("venda", "Volume")
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "condicao": "sem", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}},
		"campos_extras": map[string]any{cv: "2,5", cg: 1000000}})
	expect(t, r, 201)
	r = c.do("GET", "/v1/vendas/"+r.M()["id"].(string)+"/impressao", nil)
	expect(t, r, 200)
	impresso := map[string]any{}
	for _, v := range r.M()["campos_extras"].([]any) {
		m := v.(map[string]any)
		impresso[m["nome"].(string)] = m["valor"]
	}
	if impresso["Medida"] != "2,5" || impresso["Volume"] != "1.000.000" {
		t.Errorf("impressão: %v", impresso)
	}
}

// sobras-55, item 3: o rateio de conta fixa que deixou de valer (conta reclassificada por uma versão sem rateio) não prende a conta do
// plano nem o centro de custo; o que saiu fica na auditoria.
func TestSobras55RateioVelhoNaoPrende(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rateio Velho")
	b := montarFin(t, c)
	conta := func(nome string) string {
		t.Helper()
		var mae string
		for _, p := range lista(t, c, "/v1/financeiro/plano-contas?movimentacao=pagamento") {
			if p["nivel"].(float64) == 2 {
				mae = p["id"].(string)
				break
			}
		}
		r := c.do("POST", "/v1/financeiro/plano-contas", map[string]any{"conta_mae_id": mae, "nome": nome})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	centro := func(nome string) string {
		t.Helper()
		r := c.do("POST", "/v1/centros-custo", map[string]any{"nome": nome})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	p1, p2, p3, cc := conta("Só no rateio 1"), conta("Só no rateio 2"), conta("Nova"), centro("Centro do rateio velho")
	r := c.do("POST", "/v1/financeiro/contas-fixas", map[string]any{"descricao": "Condomínio", "valor": "100", "forma_pagamento_id": b.boleto, "conta_bancaria_id": b.conta,
		"proximo_vencimento": "2099-12-05", "gerar_agora": false,
		"rateio": []map[string]any{{"plano_conta_id": p1, "centro_custo_id": cc, "percentual": "60"}, {"plano_conta_id": p2, "percentual": "40"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	emUso := func(pid string) float64 {
		t.Helper()
		for _, p := range lista(t, c, "/v1/financeiro/plano-contas") {
			if p["id"] == pid {
				return p["em_uso"].(float64)
			}
		}
		t.Fatalf("conta %s sumiu", pid)
		return 0
	}
	// rateio que vale continua prendendo
	if emUso(p2) != 1 {
		t.Fatalf("em uso: %v", emUso(p2))
	}
	expect(t, c.do("DELETE", "/v1/financeiro/plano-contas/"+p2, nil), 409)
	expect(t, c.do("DELETE", "/v1/centros-custo/"+cc, nil), 409)

	// a versão anterior reclassifica a conta sem mexer nas linhas
	if _, err := h.db.Sys.Exec(t.Context(), `UPDATE contas_fixas SET plano_conta_id = $2, centro_custo_id = NULL WHERE id = $1`, id, p3); err != nil {
		t.Fatal(err)
	}
	if emUso(p1) != 0 || emUso(p2) != 0 {
		t.Fatalf("rateio velho ainda conta: %v %v", emUso(p1), emUso(p2))
	}
	expect(t, c.do("DELETE", "/v1/centros-custo/"+cc, nil), 204)
	expect(t, c.do("DELETE", "/v1/financeiro/plano-contas/"+p2, nil), 204)
	expect(t, c.do("DELETE", "/v1/financeiro/plano-contas/"+p1, nil), 204)
	if n := contar(t, h, `SELECT count(*) FROM conta_fixa_rateios WHERE conta_fixa_id = $1`, id); n != 0 {
		t.Fatalf("linhas velhas: %d", n)
	}
	// o que saiu fica registrado, com as duas linhas
	var dados string
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT dados::text FROM audit_log WHERE acao = 'rateio_antigo_removido' AND entidade_id = $1`, id).Scan(&dados); err != nil {
		t.Fatal(err)
	}
	for _, quer := range []string{"Só no rateio 1", "Só no rateio 2", "Centro do rateio velho"} {
		if !strings.Contains(dados, quer) {
			t.Errorf("auditoria sem %q: %s", quer, dados)
		}
	}
}

// sobras-55, item 6: a redefinição das duas etapas pelo administrador espera a entrada em andamento da mesma pessoa e encerra também
// a sessão que ela abrir. A entrada por passkey fica parada dentro da própria transação (depois de travar a pessoa) enquanto a
// redefinição roda: sem a trava na redefinição, a sessão nova sobrevivia.
func TestSobras55Redefinir2faNaoDeixaSessaoEmAndamento(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Corrida 2FA")
	u := usuarioComLojas(t, h, admin, "Corrida", []string{"cadastros.clientes.ver"}, []string{lojaDe(t, admin)})
	ligarDuasEtapas(t, h, u)
	var me map[string]any
	u.do("GET", "/v1/auth/me", nil).JSON(&me)
	uid := uuid.MustParse(me["user_id"].(string))
	if _, err := h.db.Sys.Exec(t.Context(), `UPDATE users SET email_confirmado = true WHERE id = $1`, uid); err != nil {
		t.Fatal(err)
	}

	dentro, solta := make(chan struct{}), make(chan struct{})
	entrada := make(chan error, 1)
	go func() {
		_, err := h.app.IAM.EntrarComPasskey(context.Background(), uid, func(context.Context, pgx.Tx) error {
			close(dentro)
			<-solta
			return nil
		})
		entrada <- err
	}()
	select {
	case <-dentro:
	case err := <-entrada:
		t.Fatalf("a entrada não chegou à transação: %v", err)
	}
	redefinida := make(chan resp, 1)
	go func() { redefinida <- admin.do("POST", "/v1/usuarios/"+uid.String()+"/2fa/redefinir", nil) }()
	var r resp
	terminou := false
	select {
	case r = <-redefinida:
		terminou = true
	case <-time.After(2 * time.Second):
	}
	close(solta)
	if err := <-entrada; err != nil {
		t.Fatalf("entrada: %v", err)
	}
	if !terminou {
		r = <-redefinida
	}
	expect(t, r, 204)
	if n := contar(t, h, `SELECT count(*) FROM refresh_tokens WHERE user_id = $1 AND (revoked_at IS NULL OR revoked_at > now())`, uid); n != 0 {
		t.Fatalf("sessões abertas depois de redefinir: %d", n)
	}
}
