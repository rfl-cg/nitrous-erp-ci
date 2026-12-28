package catalogo

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/pdfkit/pdfkittest"
)

func catalogoExemplo(n int, comContato bool) CatalogoPublico {
	ate := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	c := CatalogoPublico{Nome: "Atacado de dezembro", Empresa: "Mercado Serra Ltda", Tabela: "Atacado", GeradoEm: time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC), ValidoAte: &ate, TotalItens: n}
	if comContato {
		c.Contato = &CatalogoContato{Nome: "Loja Centro", WhatsApp: "5511987654321"}
	}
	for i := range n {
		c.Itens = append(c.Itens, CatalogoItem{Codigo: fmt.Sprintf("P%03d", i), Nome: fmt.Sprintf("Produto de teste número %d com nome comprido para cortar na coluna", i),
			Unidade: "UN", Grupo: []string{"Mercearia", "Bebidas", ""}[i*3/n], Preco: fmt.Sprintf("%d.50", 10+i*3), Disponivel: i%5 != 0})
	}
	return c
}

func TestCatalogoPDFDourado(t *testing.T) {
	for nome, tc := range map[string]struct {
		n       int
		contato bool
		link    string
		hash    string
	}{
		"catalogo_curto_contato_qr": {6, true, "https://app.nitrous.test/catalogo/abc123def456", "4cd231877ba60ec710f54503d51421e2c03357abaf3625abe218cf4d973edd24"},
		"catalogo_longo":            {60, false, "", "fb9eb677aed27d9482f8570be650f94e94d0bf2d822ba0d1ab3a18760a595dbf"},
	} {
		pdf, err := catalogoPDF(catalogoExemplo(tc.n, tc.contato), nil, tc.link)
		if err != nil {
			t.Fatal(err)
		}
		if got := pdfkittest.Hash(pdf); got != tc.hash {
			t.Errorf("%s: sha256 = %s", nome, got)
		}
	}
}

func TestCatalogoPDFSemCustoNemSaldo(t *testing.T) {
	pdf, err := catalogoPDF(catalogoExemplo(6, true), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	paginas, err := pdfkittest.Paginas(pdf)
	if err != nil {
		t.Fatal(err)
	}
	texto := strings.ToLower(strings.Join(paginas, "\n"))
	for _, esperado := range []string{"(atacado", "(loja centro", `\(11\) 98765-4321`, "dispon", "r$ 10,50"} {
		if !strings.Contains(texto, esperado) {
			t.Errorf("o PDF deveria conter %q", esperado)
		}
	}
	for _, proibido := range []string{"custo", "margem", "lucro"} {
		if strings.Contains(texto, proibido) {
			t.Errorf("o PDF não pode conter %q", proibido)
		}
	}
}

func TestCatalogoPDFComFoto(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for x := range 40 {
		for y := range 30 {
			img.Set(x, y, color.RGBA{uint8(x * 6), uint8(y * 8), 120, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	c := catalogoExemplo(3, false)
	sem, _ := catalogoPDF(c, nil, "")
	com, err := catalogoPDF(c, map[int][]byte{0: b.Bytes(), 2: b.Bytes()}, "")
	if err != nil || len(com) <= len(sem) || !bytes.Contains(com, []byte("/Subtype /Image")) {
		t.Fatalf("a foto deveria entrar no PDF: %d x %d %v", len(com), len(sem), err)
	}
}

func TestDigitosWhatsApp(t *testing.T) {
	for _, tc := range []struct {
		in   []string
		want string
	}{
		{[]string{"(11) 98765-4321"}, "5511987654321"},
		{[]string{"", "11 3333-4444"}, "551133334444"},
		{[]string{"+55 21 98888-7777"}, "5521988887777"},
		{[]string{"123"}, ""},
		{nil, ""},
	} {
		if got := digitosWhatsApp(tc.in...); got != tc.want {
			t.Errorf("digitosWhatsApp(%v) = %q, quero %q", tc.in, got, tc.want)
		}
	}
	if got := formatarWhatsApp("5511987654321"); got != "(11) 98765-4321" {
		t.Errorf("formatarWhatsApp: %q", got)
	}
}

func TestTokenSoGuardaHash(t *testing.T) {
	tok, h, err := novoToken()
	if err != nil || len(tok) < 40 || len(h) != 64 || h == tok || hashToken(" "+tok+" ") != h {
		t.Fatalf("token: %q %q %v", tok, h, err)
	}
	if t2, _, _ := novoToken(); t2 == tok {
		t.Fatal("tokens repetidos")
	}
}

func TestLerFiltrosRecusaCampoDesconhecido(t *testing.T) {
	if _, err := lerFiltros([]byte(`{"so_com_saldo":true,"custo":1}`)); err == nil {
		t.Fatal("campo desconhecido deveria ser recusado")
	}
	if f, err := lerFiltros([]byte(`{"so_com_saldo":true}`)); err != nil || !f.SoComSaldo {
		t.Fatalf("filtros válidos: %+v %v", f, err)
	}
}

func TestVagaPDFCheiaDaTooManyRequests(t *testing.T) {
	s := &Service{pdfSem: limite.NovoSemaforo(1)}
	livre, err := s.vagaPDF(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.vagaPDF(context.Background()); err == nil {
		t.Fatal("com as vagas cheias deveria recusar")
	} else if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindTooManyRequests {
		t.Fatalf("esperava 429: %v", err)
	}
	livre()
	if l, err := s.vagaPDF(context.Background()); err != nil {
		t.Fatal(err)
	} else {
		l()
	}
}

func TestCacheDoCatalogoExpiraELimpaPorLink(t *testing.T) {
	s := &Service{cache: map[string]saidaCache{}}
	id := uuid.New()
	s.cachePut(id.String()+":pdf", []byte("x"))
	s.cachePut(uuid.NewString()+":pdf", []byte("y"))
	if _, ok := s.cacheGet(id.String() + ":pdf"); !ok {
		t.Fatal("deveria estar no cache")
	}
	s.cacheLimpar(id)
	if _, ok := s.cacheGet(id.String() + ":pdf"); ok || len(s.cache) != 1 {
		t.Fatal("revogar limpa só o cache do link")
	}
	s.cache["velho:pdf"] = saidaCache{ate: time.Now().Add(-time.Second)}
	if _, ok := s.cacheGet("velho:pdf"); ok {
		t.Fatal("entrada vencida não vale")
	}
}
