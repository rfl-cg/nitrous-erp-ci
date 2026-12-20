package app_test

import (
	"bytes"
	"context"
	"github.com/xuri/excelize/v2"
	"net/http"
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
