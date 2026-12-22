package app_test

import (
	"bytes"
	"context"
	"github.com/xuri/excelize/v2"
	"net/http"
	"net/url"
	"nitrous/api/internal/platform/acesso"
	"strings"
	"testing"
)

func TestAcessoPERM18(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, email := h.empresa("Origem Exportacao")
	a, _ := usuarioNoGrupo(t, h, c, "Responsavel", []string{"alcada.ver", "alcada.aprovar"})
	expect(t, c.do("POST", "/v1/clientes", clientePF("11144477735", "Cliente Exportado", "Salvador")), 201)
	tenant := tenantDe(t, h, email)
	modosPERM19(t, h, tenant, `{"relatorios":"ativo"}`)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE acesso_config SET exportar_marca=true,exportar_aprovar_acima=0 WHERE tenant_id=$1`, tenant); err != nil {
		t.Fatal(err)
	}
	const base = "/v1/relatorios/clientes"
	baixar := func() resp {
		req, _ := http.NewRequest("GET", h.srv.URL+base+"/exportar?colunas=nome", nil)
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("X-Motivo-Exportacao", "Conferência")
		return c.send(req)
	}
	expect(t, baixar(), 409)
	expect(t, c.do("POST", base+"/aprovacao?colunas=nome", map[string]string{"motivo": "Conferência"}), 204)
	var id string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM aprovacoes WHERE tenant_id=$1 AND tipo='exportacao' AND valor=1`, tenant).Scan(&id); err != nil {
		t.Fatal(err)
	}
	expect(t, a.do("POST", "/v1/aprovacoes/"+id+"/aprovar", map[string]any{}), 200)
	r := baixar()
	expect(t, r, 200)
	x, err := excelize.OpenReader(bytes.NewReader(r.Body))
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	origem, err := x.GetCellValue("Origem", "A1")
	if err != nil || !strings.Contains(origem, "Admin Origem") {
		t.Fatal(origem, err)
	}
	rows, err := x.GetRows(x.GetSheetName(0))
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	expect(t, baixar(), 409)
}
func TestAcessoPERM18Historico(t *testing.T) {
	b, err := acesso.FiltrarJSON(map[string]string{"contato": "ocultar", "bancario": "mascarar"}, []byte(`{"itens":[{"para":"sigilo@nitrous.test","chave_pix":"sigilo","n":9007199254740993}]}`))
	if err != nil || strings.Contains(string(b), "sigilo") || !strings.Contains(string(b), "9007199254740993") {
		t.Fatal(string(b), err)
	}
}

// A prévia e o relatório salvo passam pelo mesmo guarda. A aprovação vale só para o conteúdo e o motivo vistos.
func TestAcessoPERM18Personalizados(t *testing.T) {
	h := setup(t)
	c := montarPers(t, h, "Pers Limite")
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE acesso_config SET modo='{"relatorios":"ativo"}',exportar_aprovar_acima=0 WHERE tenant_id=(SELECT tenant_id FROM lojas WHERE id=$1)`, c.x.lojaA); err != nil {
		t.Fatal(err)
	}
	const base = "/v1/relatorios-personalizados"
	receita := entradaPers("Conferência", "eu", defVendas(nil))
	salvo := c.dono.do("POST", base, receita)
	expect(t, salvo, 201)
	caminho := base + "/" + salvo.M()["id"].(string)
	expect(t, c.dono.do("POST", base+"/gerar", receita), 409)
	expect(t, c.dono.do("POST", base+"/exportar", receita), 422)
	expect(t, c.dono.do("GET", caminho+"/exportar", nil), 422)
	const motivo = "Conferência de vendas – revisão"
	expect(t, c.dono.do("POST", base+"/exportar/aprovacao", map[string]any{"receita": receita, "motivo": motivo}), 204)
	expect(t, c.dono.do("POST", caminho+"/exportar/aprovacao", map[string]any{"motivo": motivo}), 204)
	var lista struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	c.x.admin.do("GET", "/v1/aprovacoes?tipo=exportacao&estado=pendente", nil).JSON(&lista)
	if len(lista.Items) != 1 {
		t.Fatalf("esperava uma aprovação, veio %+v", lista)
	}
	expect(t, c.x.admin.do("POST", "/v1/aprovacoes/"+lista.Items[0].ID+"/aprovar", map[string]any{}), 200)
	baixar := func(m string) resp {
		req, _ := http.NewRequest("GET", h.srv.URL+caminho+"/exportar?formato=csv", nil)
		req.Header.Set("Authorization", "Bearer "+c.dono.token)
		req.Header.Set("X-Motivo-Exportacao", "utf8:"+url.PathEscape(m))
		return c.dono.send(req)
	}
	expect(t, baixar("Outro motivo"), 409)
	r := baixar(motivo)
	expect(t, r, 200)
	if !bytes.Contains(r.Body, []byte("Ana Pers")) {
		t.Fatal("faltou a cliente no CSV aprovado")
	}
	expect(t, baixar(motivo), 409)
	// PERM-18b: o motivo do relatório personalizado fica no histórico, como o dos prontos
	var guardado string
	if err := h.db.Sys.QueryRow(ctx, `SELECT dados->>'motivo' FROM audit_log WHERE entidade='exportacao' AND acao='exportada' AND tenant_id=(SELECT tenant_id FROM lojas WHERE id=$1)`, c.x.lojaA).Scan(&guardado); err != nil || guardado != motivo {
		t.Fatal("motivo não guardado", guardado, err)
	}
}
