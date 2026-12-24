package app_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/app"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mail"
)

// setupPoolUnico sobe a API com UM só conexão no pool da aplicação: qualquer fluxo que abra uma 2ª transação
// enquanto segura a 1ª trava. Usa o mesmo banco (e os dados) do harness h.
func setupPoolUnico(t *testing.T, h *harness) (*harness, string) {
	t.Helper()
	ctx := context.Background()
	urls := dbtest.Ambiente()
	admin, appURL := urls.Admin, urls.App
	sep := "?"
	if strings.Contains(appURL, "?") {
		sep = "&"
	}
	d, err := db.Open(ctx, appURL+sep+"pool_max_conns=1", admin)
	if err != nil {
		t.Fatal(err)
	}
	papelSys, err := db.Open(ctx, appURL, urls.Sys)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	a := app.New(config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: dir, ConsultasFake: true, LimiteIPPorMin: 100000}, &db.DB{App: d.App, Sys: papelSys.Sys})
	srv := httptest.NewServer(a.Router)
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close(); d.Close(); papelSys.Close() })
	return &harness{t: t, srv: srv, app: a, db: h.db}, dir
}

// semTravar roda fn e falha se ela não terminar: o envoltório antigo de e-mail travava o pool.
func semTravar(t *testing.T, fn func()) {
	t.Helper()
	feito := make(chan struct{})
	go func() { defer close(feito); fn() }()
	select {
	case <-feito:
	case <-time.After(30 * time.Second):
		t.Fatal("a API travou (transação aninhada com o pool de 1 conexão)")
	}
}

func pngPequeno() []byte {
	var img bytes.Buffer
	_ = png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	return img.Bytes()
}

func ultimaMsg(h *harness) mail.Msg {
	m := h.app.Mail.(*mail.Memoria).Todas()
	return m[len(m)-1]
}

func TestEnvioEmailNaoTravaComPoolUnico(t *testing.T) {
	h0 := setup(t)
	h, _ := setupPoolUnico(t, h0)
	c, _ := h.empresa("Pool Unico")
	lojaID := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	x := montarVendas(t, c)
	b := carregarBase(t, c)
	f1 := fornecedor(t, c, "04221987000125", "Espumil")
	prod := c.do("POST", "/v1/produtos", produto(b, "Sabão", nil))
	expect(t, prod, 201)
	fin := montarFin(t, c)
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+fin.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "cnpj", "pix_chave": "42407426000104"}), 200)
	cli := c.do("POST", "/v1/clientes", clientePJ("42407426000104", "Cliente Pix"))
	expect(t, cli, 201)

	enviarTudo := func(comLogo bool) {
		semTravar(t, func() {
			p := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-12", "itens": []map[string]any{{"item_id": x.servico, "quantidade": "1"}}})
			expect(t, p, 201)
			r := c.do("POST", "/v1/orcamentos/enviar", map[string]any{"ids": []string{p.M()["id"].(string)}})
			expect(t, r, 200)
			if comLogo != strings.Contains(ultimaMsg(h).HTML, "cid:logomarca") {
				t.Fatalf("orçamento: logo=%v, HTML=%q", comLogo, ultimaMsg(h).HTML)
			}
			cot := c.do("POST", "/v1/cotacoes", map[string]any{"data": "2026-11-05", "prazo": "2026-11-12",
				"fornecedores": []map[string]any{{"fornecedor_id": f1, "email": "vendas@espumil.test"}},
				"itens":        []map[string]any{{"item_id": prod.M()["id"], "quantidade": "4"}}})
			expect(t, cot, 201)
			expect(t, c.do("POST", "/v1/cotacoes/"+cot.M()["id"].(string)+"/enviar", map[string]any{}), 200)
			if comLogo != strings.Contains(ultimaMsg(h).HTML, "cid:logomarca") {
				t.Fatalf("cotação: logo=%v", comLogo)
			}
			l := c.do("POST", "/v1/financeiro/contas-a-receber", fin.receber(map[string]any{"pessoa_id": cli.M()["id"], "vencimento": "2026-12-10"}))
			expect(t, l, 201)
			r = c.do("POST", "/v1/financeiro/contas-a-receber/"+l.M()["id"].(string)+"/enviar-pix", map[string]any{})
			expect(t, r, 200)
			if comLogo != strings.Contains(ultimaMsg(h).HTML, "cid:logomarca") {
				t.Fatalf("pix: logo=%v", comLogo)
			}
		})
	}
	enviarTudo(false)
	semTravar(t, func() { expect(t, c.upload("/v1/lojas/"+lojaID+"/logo", "marca.png", pngPequeno()), 200) })
	enviarTudo(true)
}

// Chave gravada e arquivo sumido: o documento sai sem logo, sem erro (regra 11).
func TestLogoArquivoAusenteNaoDa500(t *testing.T) {
	h0 := setup(t)
	h, dir := setupPoolUnico(t, h0)
	c, _ := h.empresa("Logo Sumida")
	lojaID := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	x := montarVendas(t, c)
	path := "/v1/lojas/" + lojaID + "/logo"
	expect(t, c.upload(path, "marca.png", pngPequeno()), 200)
	p := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-12", "itens": []map[string]any{{"item_id": x.servico, "quantidade": "1"}}})
	expect(t, p, 201)
	id := p.M()["id"].(string)
	if v := c.do("GET", "/v1/orcamentos/"+id+"/impressao", nil).M()["logo"]; v == "" {
		t.Fatal("deveria ter logo antes de apagar o arquivo")
	}
	apagados := 0
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			apagados++
			return os.Remove(p)
		}
		return nil
	})
	if apagados == 0 {
		t.Fatal("nenhum arquivo de logo no armazenamento")
	}
	r := c.do("GET", "/v1/orcamentos/"+id+"/impressao", nil)
	expect(t, r, 200)
	if v := r.M()["logo"]; v != "" {
		t.Fatalf("logo = %v", v)
	}
	expect(t, c.do("GET", path, nil), 200)
	expect(t, c.do("POST", "/v1/orcamentos/enviar", map[string]any{"ids": []string{id}}), 200)
	if strings.Contains(ultimaMsg(h).HTML, "cid:") {
		t.Fatal("e-mail não deveria ter logo")
	}
}

func TestPermissaoConfigEmpresaNoCatalogo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Perm Marca")
	if !strings.Contains(string(c.do("GET", "/v1/permissoes", nil).Body), `"config.empresa"`) {
		t.Fatal("config.empresa fora do catálogo")
	}
	lojaID := c.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	path := "/v1/lojas/" + lojaID + "/logo"
	marca := pixUsuario(t, h, c, "Marca", "config.empresa")
	expect(t, marca.upload(path, "marca.png", pngPequeno()), 200)
	expect(t, marca.do("DELETE", path, nil), 204)
	outro := pixUsuario(t, h, c, "SemMarca", "vendas.vendas.ver")
	expect(t, outro.upload(path, "marca.png", pngPequeno()), 403)
}
