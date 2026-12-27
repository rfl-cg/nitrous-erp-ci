package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/mail"
)

func TestNFSeEnvioPorEmail(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Email")
	x := montarNFSe(t, c)
	r := c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	// rascunho não envia
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/email", map[string]any{"para": "tomador@nitrous.test"}), 409)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil), 200)

	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/email", map[string]any{"para": "isso-nao-e-email"}), 422)
	var vazio []map[string]any
	c.do("GET", "/v1/fiscal/nfse/"+id+"/envios", nil).JSON(&vazio)
	if len(vazio) != 0 {
		t.Fatalf("e-mail inválido não deve gerar histórico: %v", vazio)
	}

	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/email", map[string]any{"para": "tomador@nitrous.test"})
	expect(t, r, 200)
	if r.M()["status"] != "enviado" || r.M()["destino"] != "tomador@nitrous.test" || len(r.M()["anexos"].([]any)) != 2 {
		t.Fatalf("envio: %s", r.Body)
	}
	var m *mail.Msg
	msgs := h.app.Mail.(*mail.Memoria).Todas()
	for i := range msgs {
		if msgs[i].Para == "tomador@nitrous.test" {
			m = &msgs[i]
		}
	}
	if m == nil || len(m.Anexos) != 2 || !strings.Contains(m.Corpo, "nfse.gov.br/ConsultaPublica") {
		t.Fatalf("e-mail: %+v", m)
	}
	var xml, pdf bool
	for _, a := range m.Anexos {
		switch {
		case strings.HasSuffix(a.Nome, ".xml") && strings.Contains(string(a.Dados), "NFSe"):
			xml = true
		case strings.HasSuffix(a.Nome, ".pdf") && strings.HasPrefix(string(a.Dados), "%PDF"):
			pdf = true
		}
	}
	if !xml || !pdf {
		t.Fatalf("anexos esperados (XML e PDF): %+v", m.Anexos)
	}

	// anexos independentes e segundo envio (reenvio) vira outra linha do histórico
	f := false
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/email", map[string]any{"para": "tomador@nitrous.test", "anexar_pdf": f})
	expect(t, r, 200)
	if len(r.M()["anexos"].([]any)) != 1 {
		t.Fatalf("só o XML: %s", r.Body)
	}
	var envios []map[string]any
	c.do("GET", "/v1/fiscal/nfse/"+id+"/envios", nil).JSON(&envios)
	if len(envios) != 2 || envios[0]["status"] != "enviado" {
		t.Fatalf("histórico: %v", envios)
	}

	// o histórico da NF-e não mistura com o da NFS-e
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM nota_envios WHERE nota_id IS NOT NULL AND destino = 'tomador@nitrous.test'`).Scan(&n)
	if n != 0 {
		t.Fatalf("envio da NFS-e gravado como NF-e: %d", n)
	}

	// cancelada não envia
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/cancelar", map[string]any{"motivo": 2, "justificativa": "Teste de cancelamento ok"}), 200)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/email", map[string]any{"para": "tomador@nitrous.test"}), 409)
}

func TestNFSeEnvioPorEmailIsolamentoEMCP(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("NFSe Email A")
	b, _ := h.empresa("NFSe Email B")
	xa := montarNFSe(t, a)
	r := a.do("POST", "/v1/fiscal/nfse", notaServicoBody(xa, nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, a.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil), 200)
	expect(t, a.do("POST", "/v1/fiscal/nfse/"+id+"/email", map[string]any{"para": "a@nitrous.test"}), 200)

	expect(t, b.do("POST", "/v1/fiscal/nfse/"+id+"/email", map[string]any{"para": "b@nitrous.test"}), 404)
	expect(t, b.do("GET", "/v1/fiscal/nfse/"+id+"/envios", nil), 404)
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM nota_envios`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("papel da aplicação sem tenant não deve ver envios: %d %v", n, err)
	}

	// MCP: a chave só de leitura não envia; a de escrita envia e registra
	ctx := context.Background()
	regrasMCP(t, a, true, map[string]string{"fiscal": "liberar"})
	leitura := h.sessaoMCP(t, a)
	escrita := h.sessaoMCP(t, a, "mcp:read", "mcp:write")
	res, _ := leitura.CallTool(ctx, &mcp.CallToolParams{Name: "enviar_nfse_email", Arguments: map[string]any{"id": id, "para": "mcp@nitrous.test"}})
	if !res.IsError {
		t.Fatal("enviar_nfse_email sem mcp:write deveria falhar")
	}
	// SEG-38: o e-mail a um cliente sempre espera uma pessoa, mesmo com a classe em «liberar»; ao aprovar, o envio sai e é registrado.
	res, _ = escrita.CallTool(ctx, &mcp.CallToolParams{Name: "enviar_nfse_email", Arguments: map[string]any{"id": id, "para": "mcp@nitrous.test"}})
	pedido := pendenteDe(t, res)
	if n := len(emailsPara(h, "mcp@nitrous.test", "")); n != 0 {
		t.Fatalf("o e-mail não pode sair antes da aprovação: %d", n)
	}
	if txt := aprovarPedidoMCP(t, a, pedido); !strings.Contains(txt, `"status":"enviado"`) {
		t.Fatalf("enviar_nfse_email: %s", txt)
	}
}

func TestNFSeEnvioPorEmailPermissaoELimite(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Email Perm")
	x := montarNFSe(t, c)
	r := c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil), 200)

	usuario := func(nome string, perms []string) *client {
		g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": nome, "permissoes": perms})
		expect(t, g, 201)
		email := nome + "@nitrous.test"
		expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []string{x.b.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "atendente-123"}}), 201)
		l := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "atendente-123"})
		expect(t, l, 200)
		return &client{h: h, token: l.M()["access_token"].(string)}
	}
	// quem só consulta lista os envios, mas não manda a nota a um cliente
	leitor := usuario("leitoremail", []string{"fiscal.nfse.ver"})
	expect(t, leitor.do("GET", "/v1/fiscal/nfse/"+id+"/envios", nil), 200)
	expect(t, leitor.do("POST", "/v1/fiscal/nfse/"+id+"/email", map[string]any{"para": "x@nitrous.test"}), 403)
	editor := usuario("editoremail", []string{"fiscal.nfse.ver", "fiscal.nfse.editar"})
	body := map[string]any{"para": "x@nitrous.test", "anexar_pdf": false}
	expect(t, editor.do("POST", "/v1/fiscal/nfse/"+id+"/email", body), 200)

	// no máximo 5 envios por documento na hora
	for i := 0; i < 4; i++ {
		expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/email", body), 200)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/email", body), 429)
	var envios []map[string]any
	c.do("GET", "/v1/fiscal/nfse/"+id+"/envios", nil).JSON(&envios)
	if len(envios) != 5 {
		t.Fatalf("o sexto envio não pode ser registrado: %d", len(envios))
	}
}
