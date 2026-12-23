package app_test

import (
	"context"
	"github.com/google/uuid"
	"net/http"
	"testing"
	"time"

	"nitrous/api/internal/platform/authctx"
)

func getEstado(t *testing.T, h *harness, id string) string {
	t.Helper()
	var e string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT estado FROM aprovacoes WHERE id=$1`, id).Scan(&e); err != nil {
		t.Fatal(err)
	}
	return e
}

// PERM-13: o fluxo se configura pela API (níveis, N de M, prazos, escalada), a lista não grava e a rotina fecha os prazos.
func TestAcessoPERM13Fluxo(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Fluxo N de M")
	x := montarVendas(t, c)
	a, _ := usuarioNoGrupo(t, h, c, "Aprovador A", []string{"alcada.aprovar", "alcada.ver"})
	b, _ := usuarioNoGrupo(t, h, c, "Aprovador B", []string{"alcada.aprovar", "alcada.ver"})
	tenant := tenantDe(t, h, email)
	modosPERM19(t, h, tenant, `{"vendas":"ativo"}`)
	var grupoA string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM grupos_acesso WHERE nome=$1 AND tenant_id=$2`, "Aprovador A", tenant).Scan(&grupoA); err != nil {
		t.Fatal(err)
	}
	// fluxo inválido: escalada sem grupo; nível de pessoa que não existe
	base := map[string]any{"tipo": "venda", "limite_desconto": "5,00", "ativo": true}
	invalido := func(f map[string]any) {
		corpo := map[string]any{}
		for k, v := range base {
			corpo[k] = v
		}
		corpo["fluxo"] = f
		expect(t, c.do("PUT", "/v1/config/alcada", corpo), 422)
	}
	invalido(map[string]any{"niveis": []map[string]any{{"quem": "permissao"}}, "escalar_apos_min": 30})
	invalido(map[string]any{"niveis": []map[string]any{{"quem": "pessoa", "id": "00000000-0000-4000-8000-000000000001"}}})
	invalido(map[string]any{"niveis": []map[string]any{}})
	corpo := map[string]any{"fluxo": map[string]any{"niveis": []map[string]any{{"quem": "permissao", "necessarios": 2}}, "escalar_apos_min": 30, "escalar_grupo": grupoA}}
	for k, v := range base {
		corpo[k] = v
	}
	r := c.do("PUT", "/v1/config/alcada", corpo)
	expect(t, r, 200)
	novo := func() string { return orcamentoAlcadaVenda(t, c, x, "5", "12", "68,64") }
	ap := solicitar(t, c, "venda", novo())
	aprovar := func(u *client, status int) {
		expect(t, u.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), status)
	}
	// N de M: duas pessoas diferentes no mesmo nível; quem pediu não vota; a mesma pessoa não vota duas vezes
	aprovar(c, 403)
	aprovar(a, 200)
	if e := getEstado(t, h, ap); e != "pendente" {
		t.Fatalf("com 1 de 2 votos o pedido deve seguir pendente, está %s", e)
	}
	aprovar(a, 403)
	var lista struct {
		Items []struct {
			ID          string `json:"id"`
			Votos       int    `json:"votos"`
			Necessarios int    `json:"necessarios"`
			PodeDecidir bool   `json:"pode_decidir"`
		} `json:"items"`
	}
	b.do("GET", "/v1/aprovacoes?estado=pendente", nil).JSON(&lista)
	if len(lista.Items) != 1 || lista.Items[0].Votos != 1 || lista.Items[0].Necessarios != 2 || !lista.Items[0].PodeDecidir {
		t.Fatalf("lista: %+v", lista.Items)
	}
	a.do("GET", "/v1/aprovacoes?estado=pendente", nil).JSON(&lista)
	if lista.Items[0].PodeDecidir {
		t.Fatal("quem já votou não pode decidir de novo")
	}
	aprovar(b, 200)
	if e := getEstado(t, h, ap); e != "aprovada" {
		t.Fatalf("estado %s", e)
	}
	// a leitura não grava: um pedido vencido continua como está até a rotina (ou uma decisão) fechar
	ap = solicitar(t, c, "venda", novo())
	if _, err := h.db.Sys.Exec(ctx, `UPDATE aprovacoes SET expira_em=now()-interval '1 minute',escalar_em=NULL WHERE id=$1`, ap); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("GET", "/v1/aprovacoes", nil), 200)
	expect(t, c.do("GET", "/v1/aprovacoes/situacao?tipo=venda&alvo_id="+uuidDoPedido(t, h, ap), nil), 200)
	if e := getEstado(t, h, ap); e != "pendente" {
		t.Fatalf("a leitura gravou: %s", e)
	}
	if _, err := h.app.Aprovacao.RodarPrazos(authctx.With(ctx, authctx.Principal{Tipo: "sistema"})); err != nil {
		t.Fatal(err)
	}
	if e := getEstado(t, h, ap); e != "expirada" {
		t.Fatalf("a rotina deveria expirar: %s", e)
	}
	// escalada: o pedido sem decisão vai ao grupo de escalada, com prazo próprio, e o antigo fecha como escalada
	ap = solicitar(t, c, "venda", novo())
	if _, err := h.db.Sys.Exec(ctx, `UPDATE aprovacoes SET escalar_em=now()-interval '1 minute' WHERE id=$1`, ap); err != nil {
		t.Fatal(err)
	}
	if _, err := h.app.Aprovacao.RodarPrazos(ctx); err != nil {
		t.Fatal(err)
	}
	if e := getEstado(t, h, ap); e != "escalada" {
		t.Fatalf("estado %s", e)
	}
	var filhas int
	var grupo string
	var prazoProprio bool
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*),max(fluxo->'niveis'->0->>'grupo'),bool_and(expira_em>now()+interval '1 hour' AND escalar_em IS NULL AND NOT fluxo?'escalar_grupo') FROM aprovacoes WHERE escalada_de=$1 AND estado='pendente'`, ap).Scan(&filhas, &grupo, &prazoProprio); err != nil {
		t.Fatal(err)
	}
	if filhas != 1 || grupo != grupoA || !prazoProprio {
		t.Fatalf("escalada: %d %s %v", filhas, grupo, prazoProprio)
	}
	// a rotina é idempotente: outra rodada não escala de novo
	if _, err := h.app.Aprovacao.RodarPrazos(ctx); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM aprovacoes WHERE escalada_de=$1`, ap).Scan(&filhas); err != nil || filhas != 1 {
		t.Fatal(filhas, err)
	}
}

func uuidDoPedido(t *testing.T, h *harness, aprovacao string) string {
	t.Helper()
	var id string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT alvo_id::text FROM aprovacoes WHERE id=$1`, aprovacao).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// PERM-13: substitutos têm API; o substituto decide pelo titular, mas nunca o que o titular pediu.
func TestAcessoPERM13Substitutos(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Substituto Aprova")
	x := montarVendas(t, c)
	titular, _ := usuarioNoGrupo(t, h, c, "Titular Aprova", []string{"alcada.aprovar", "alcada.ver"})
	sub, _ := usuarioNoGrupo(t, h, c, "Substituto Aprova", []string{"alcada.aprovar", "alcada.ver"})
	tenant := tenantDe(t, h, email)
	modosPERM19(t, h, tenant, `{"vendas":"ativo"}`)
	var idT, idS string
	if err := h.db.Sys.QueryRow(ctx, `SELECT (SELECT u.id::text FROM users u JOIN grupos_acesso g ON g.id=u.grupo_id WHERE g.nome=$1 AND u.tenant_id=$3),(SELECT u.id::text FROM users u JOIN grupos_acesso g ON g.id=u.grupo_id WHERE g.nome=$2 AND u.tenant_id=$3)`, "Titular Aprova", "Substituto Aprova", tenant).Scan(&idT, &idS); err != nil {
		t.Fatal(err)
	}
	definirAlcada(t, c, "venda", "70,00", true, nil)
	corpo := func(t, s string) map[string]any {
		return map[string]any{"titular_id": t, "substituto_id": s, "tipo": "venda", "inicio": time.Now().Add(-time.Hour).Format(time.RFC3339), "fim": time.Now().Add(24 * time.Hour).Format(time.RFC3339)}
	}
	expect(t, c.do("POST", "/v1/config/alcada/substitutos", corpo(idT, idT)), 422)
	expect(t, sub.do("POST", "/v1/config/alcada/substitutos", corpo(idT, idS)), 403) // só o titular, ou quem configura a alçada
	r := titular.do("POST", "/v1/config/alcada/substitutos", corpo(idT, idS))
	expect(t, r, 201)
	idReg := r.M()["id"].(string)
	var lst []map[string]any
	c.do("GET", "/v1/config/alcada/substitutos", nil).JSON(&lst)
	if len(lst) != 1 {
		t.Fatalf("lista %v", lst)
	}
	expect(t, c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite": "70,00", "ativo": true, "fluxo": map[string]any{"canal": "push", "niveis": []map[string]any{{"quem": "pessoa", "id": idT, "maximo": "100,00"}}}}), 200)
	expect(t, c.do("PUT", "/v1/config/alcada/opcoes", map[string]any{"links_por_mensagem": true, "exportacao": map[string]any{"marca": false, "motivo_acima": nil, "aprovar_acima": nil}}), 200)
	links := map[string]string{}
	h.app.Aprovacao.Push = func(_ context.Context, u uuid.UUID, link string) bool { links[u.String()] = link; return true }
	ap := solicitar(t, c, "venda", orcamentoAlcadaVenda(t, c, x, "5", "", "78,00"))
	if len(links) != 2 || links[idT] == "" || links[idS] == "" || links[idT] == links[idS] {
		t.Fatal("faltaram links pessoais para o titular e o substituto")
	}
	expect(t, sub.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200)
	expect(t, c.do("DELETE", "/v1/config/alcada/substitutos/"+idReg, nil), 204)
	expect(t, c.do("DELETE", "/v1/config/alcada/substitutos/"+idReg, nil), 404)
}

// PERM-18: o pedido de exportação não se repete, aparece no filtro da lista e a marca vai no arquivo; a lista de clientes também passa pelo guarda.
func TestAcessoPERM18Exportacoes(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Exporta Lista")
	a, _ := usuarioNoGrupo(t, h, c, "Aprova Lista", []string{"alcada.ver", "alcada.aprovar"})
	expect(t, c.do("POST", "/v1/clientes", clientePF("11144477735", "Cliente Lista", "Salvador")), 201)
	tenant := tenantDe(t, h, email)
	expect(t, c.do("PUT", "/v1/config/alcada/opcoes", map[string]any{"links_por_mensagem": false, "exportacao": map[string]any{"motivo_acima": 0, "aprovar_acima": 0, "marca": true}}), 200)
	baixar := func(motivo string) resp {
		req, _ := http.NewRequest("GET", h.srv.URL+"/v1/clientes/exportar", nil)
		req.Header.Set("Authorization", "Bearer "+c.token)
		if motivo != "" {
			req.Header.Set("X-Motivo-Exportacao", motivo)
		}
		return c.send(req)
	}
	expect(t, baixar(""), 200) // módulo ainda em compat: nada muda
	modosPERM19(t, h, tenant, `{"cadastros":"ativo"}`)
	expect(t, baixar(""), 422)
	expect(t, baixar("Conferência"), 409)
	for range 2 {
		expect(t, c.do("POST", "/v1/clientes/exportar/aprovacao", map[string]string{"motivo": "Conferência"}), 204)
	}
	var n int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM aprovacoes WHERE tenant_id=$1 AND tipo='exportacao'`, tenant).Scan(&n); err != nil || n != 1 {
		t.Fatal("pedido repetido", n, err)
	}
	var lista struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	a.do("GET", "/v1/aprovacoes?tipo=exportacao&estado=pendente", nil).JSON(&lista)
	if len(lista.Items) != 1 {
		t.Fatalf("filtro exportacao: %+v", lista.Items)
	}
	expect(t, a.do("POST", "/v1/aprovacoes/"+lista.Items[0].ID+"/aprovar", map[string]any{}), 200)
	expect(t, baixar("Conferência"), 200)
	expect(t, baixar("Conferência"), 409) // uma autorização, um arquivo
}
