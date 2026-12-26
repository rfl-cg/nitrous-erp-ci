package graph

// conversas-57 (L5): a Meta devolve o endereço do arquivo e o token vai junto no pedido; só vale https num domínio dela (ou o da
// própria Graph API configurada) e sem seguir redirecionamento.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestDestinoDeMidia(t *testing.T) {
	c := &Cliente{URL: "https://graph.facebook.com"}
	for _, ok := range []string{
		"https://lookaside.fbsbx.com/whatsapp_business/attachments/?mid=1",
		"https://scontent.xx.fbcdn.net/v/arquivo.jpg",
		"https://mmg.whatsapp.net/d/arquivo",
		"https://graph.facebook.com/v1/arquivo",
	} {
		if _, aceito := c.destinoDeMidia(ok); !aceito {
			t.Errorf("recusou o endereço da Meta: %s", ok)
		}
	}
	for _, ruim := range []string{
		"", "arquivo", "ftp://lookaside.fbsbx.com/a",
		"http://lookaside.fbsbx.com/a",        // sem TLS o token iria em claro
		"https://example.com/a",               // outro domínio
		"https://evilfbsbx.com/a",             // só o sufixo do nome
		"https://fbsbx.com.example.org/a",     // o domínio da Meta no começo
		"https://203.0.113.5/a",               // IP
		"https://127.0.0.1/a",                 // a própria máquina
		"https://[::1]/a",                     // idem, IPv6
		"https://169.254.169.254/latest",      // metadados da nuvem
		"https://token@lookaside.fbsbx.com/a", // usuário no endereço
		"https://lookaside.fbsbx.com@example.com/a",
	} {
		if _, aceito := c.destinoDeMidia(ruim); aceito {
			t.Errorf("aceitou um endereço que não é da Meta: %q", ruim)
		}
	}
}

func TestBaixarMidiaNaoSegueRedirecionamento(t *testing.T) {
	var fora atomic.Int32
	outro := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fora.Add(1)
		_, _ = w.Write([]byte("outro lugar"))
	}))
	defer outro.Close()
	var base string
	meta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/arquivo" {
			http.Redirect(w, r, outro.URL+"/x", http.StatusFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"url": base + "/arquivo", "file_size": 10})
	}))
	defer meta.Close()
	base = meta.URL
	c := &Cliente{URL: meta.URL, PermitirLocal: true}
	if b, err := c.BaixarMidia(context.Background(), Cred{Token: "token-de-teste"}, "123", 1<<20); err == nil {
		t.Fatalf("seguiu o redirecionamento: %q", b)
	}
	if n := fora.Load(); n != 0 {
		t.Fatalf("o outro servidor recebeu %d pedido(s)", n)
	}
}
