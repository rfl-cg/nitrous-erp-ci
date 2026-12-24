package exportacao

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
)

func TestMetodoPara(t *testing.T) {
	for _, c := range []struct {
		mime, nome string
		quer       uint16
	}{
		{"image/jpeg", "a", zip.Store}, {"application/pdf", "a", zip.Store}, {"application/zip", "a", zip.Store}, {"video/mp4", "a", zip.Store},
		{"", "foto.PNG", zip.Store}, {"application/octet-stream", "x.zip", zip.Store},
		{"text/plain", "a.txt", zip.Deflate}, {"image/svg+xml", "a.svg", zip.Deflate}, {"application/xml", "n.xml", zip.Deflate},
	} {
		if got := metodoPara(c.mime, c.nome); got != c.quer {
			t.Errorf("%s %s: método %d, queria %d", c.mime, c.nome, got, c.quer)
		}
	}
}

func TestExigirAdmin(t *testing.T) {
	base := authctx.Principal{TenantID: uuid.New(), UserID: uuid.New(), Tipo: "usuario", Canal: "api", Perms: []string{"*"}}
	if _, err := exigirAdmin(authctx.With(context.Background(), base)); err != nil {
		t.Fatalf("administrador da API web: %v", err)
	}
	for nome, mod := range map[string]func(*authctx.Principal){
		"mcp":         func(p *authctx.Principal) { p.Canal = "mcp" },
		"link":        func(p *authctx.Principal) { p.Canal = "link" },
		"chave":       func(p *authctx.Principal) { p.Tipo = "chave_api" },
		"sem curinga": func(p *authctx.Principal) { p.Perms = []string{"cadastros.*", "config.seguranca"} },
	} {
		p := base
		mod(&p)
		if _, err := exigirAdmin(authctx.With(context.Background(), p)); err == nil {
			t.Errorf("%s não podia passar", nome)
		}
	}
}

func TestTokenDeDownload(t *testing.T) {
	s := &Service{segredo: "segredo-de-teste", agora: time.Now}
	tenant, id, nonce := uuid.New(), uuid.New(), uuid.New()
	tk := s.assinar(tenant, id, nonce, time.Now().Add(time.Minute))
	if a, b, c, err := s.conferirToken(tk); err != nil || a != tenant || b != id || c != nonce {
		t.Fatalf("token bom: %v", err)
	}
	if _, _, _, err := s.conferirToken(tk[:len(tk)-2] + "00"); err == nil {
		t.Error("assinatura adulterada passou")
	}
	if _, _, _, err := s.conferirToken(s.assinar(tenant, id, nonce, time.Now().Add(-time.Minute))); err == nil {
		t.Error("token vencido passou")
	}
	outro := &Service{segredo: "outro", agora: time.Now}
	if _, _, _, err := outro.conferirToken(tk); err == nil {
		t.Error("token de outra chave passou")
	}
}

func TestVarrerPastaTemporaria(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tmp-exportacao")
	s := &Service{tmpDir: dir}
	if err := s.garantirPasta(); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"exportacao-empresa-1.zip", "exportacao-empresa-2.zip"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s.varrerPasta()
	if itens, _ := os.ReadDir(dir); len(itens) != 0 {
		t.Errorf("sobrou %d arquivo(s)", len(itens))
	}
}

func TestCaminhoDoZIPSemDoisPontos(t *testing.T) {
	s := &Service{agora: time.Now}
	var buf nopBuffer
	zw := zip.NewWriter(&buf)
	if _, err := s.novoArquivoComo(zw, "anexos/a:b/c:d.txt", zip.Deflate); err != nil {
		t.Fatal(err)
	}
	zw.Close()
	r, err := zip.NewReader(&buf, int64(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	if r.File[0].Name != "anexos/a_b/c_d.txt" {
		t.Errorf("nome: %s", r.File[0].Name)
	}
}

type nopBuffer []byte

func (b *nopBuffer) Write(p []byte) (int, error) { *b = append(*b, p...); return len(p), nil }
func (b *nopBuffer) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(*b)) {
		return 0, os.ErrClosed
	}
	return copy(p, (*b)[off:]), nil
}
