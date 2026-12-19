package whatsapp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalizar(t *testing.T) {
	ok := map[string]string{
		"(71) 99999-1234":   "+5571999991234",
		"71999991234":       "+5571999991234",
		"+55 71 99999-1234": "+5571999991234",
		"5571999991234":     "+5571999991234",
		"071 99999 1234":    "+5571999991234",
		" +5511988887777 ":  "+5511988887777",
	}
	for in, want := range ok {
		got, err := Normalizar(in)
		if err != nil || got != want {
			t.Errorf("Normalizar(%q) = %q, %v; quer %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "1234", "7133334444", "+14155550100", "(71) 89999-1234", "(07) 99999-1234", "abc", "+5571999991234x", "7199999123", "719999912345"} {
		if got, err := Normalizar(in); err == nil {
			t.Errorf("Normalizar(%q) = %q; devia recusar", in, got)
		}
	}
}

func TestNormalizarTelefone(t *testing.T) {
	// SEG-24: o mesmo Normalizar, mas o fixo também passa (só para reconhecer e mascarar)
	ok := map[string]string{
		"(71) 99999-1234":  "+5571999991234",
		"5571999991234":    "+5571999991234",
		"7133334444":       "+557133334444",
		"(75) 3221-6181":   "+557532216181",
		"+55 75 3221-6181": "+557532216181",
		"557532216181":     "+557532216181",
		"075 3221 6181":    "+557532216181",
	}
	for in, want := range ok {
		got, err := NormalizarTelefone(in)
		if err != nil || got != want {
			t.Errorf("NormalizarTelefone(%q) = %q, %v; quer %q", in, got, err, want)
		}
	}
	// fixo começa de 2 a 5; 0800, outros países e e-mail ficam de fora
	for _, in := range []string{"", "1234", "7163334444", "7193334444", "(07) 3221-6181", "+14155550100", "08001234567", "a@b.com", "123456789", "55753221618"} {
		if got, err := NormalizarTelefone(in); err == nil {
			t.Errorf("NormalizarTelefone(%q) = %q; devia recusar", in, got)
		}
	}
}

func TestMascarar(t *testing.T) {
	if got := Mascarar("+5571999991234"); got != "(71) •••••-1234" {
		t.Fatal(got)
	}
	if got := Mascarar("+557532216181"); got != "(75) ••••-6181" {
		t.Fatal(got)
	}
	for _, in := range []string{"x", "", "+14155550100", "+55719999912345"} {
		if got := Mascarar(in); got != "••••" {
			t.Fatalf("Mascarar(%q) = %q", in, got)
		}
	}
}

func evolutionFake(t *testing.T, estado string) (*Evolution, *[]string) {
	t.Helper()
	var chamadas []string
	existe := estado != "ausente"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("apikey") != "chave-secreta" {
			w.WriteHeader(401)
			return
		}
		chamadas = append(chamadas, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == "GET" && r.URL.Path == "/instance/connectionState/nitrous":
			if !existe {
				w.WriteHeader(404)
				return
			}
			fmt.Fprintf(w, `{"instance":{"instanceName":"nitrous","state":%q}}`, estado)
		case r.Method == "POST" && r.URL.Path == "/instance/create":
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b["instanceName"] != "nitrous" || b["qrcode"] != true {
				w.WriteHeader(400)
				return
			}
			existe = true
			fmt.Fprint(w, `{"instance":{"instanceName":"nitrous"},"hash":"x","qrcode":{"base64":"data:image/png;base64,AAAA","pairingCode":"AB12"}}`)
		case r.Method == "GET" && r.URL.Path == "/instance/connect/nitrous":
			fmt.Fprint(w, `{"base64":"data:image/png;base64,BBBB","code":"2@x","pairingCode":null,"count":1}`)
		case r.Method == "POST" && r.URL.Path == "/message/sendText/nitrous":
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b["number"] != "5571999991234" || b["text"] != "oi" {
				w.WriteHeader(400)
				return
			}
			fmt.Fprint(w, `{"key":{"id":"3EB0X"},"status":"PENDING"}`)
		case r.Method == "DELETE" && r.URL.Path == "/instance/logout/nitrous":
			fmt.Fprint(w, `{"status":"SUCCESS"}`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return &Evolution{URL: srv.URL, Chave: "chave-secreta", Instancia: "nitrous"}, &chamadas
}

func TestEvolutionEnviar(t *testing.T) {
	e, _ := evolutionFake(t, "open")
	id, err := e.Enviar(context.Background(), Mensagem{Para: "+5571999991234", Texto: "oi"})
	if err != nil || id != "3EB0X" {
		t.Fatalf("id=%q err=%v", id, err)
	}
}

func TestEvolutionEstado(t *testing.T) {
	for estado, want := range map[string]string{"open": "conectado", "connecting": "conectando", "close": "desconectado", "ausente": "ausente"} {
		e, _ := evolutionFake(t, estado)
		st, err := e.Estado(context.Background())
		if err != nil || st.Situacao != want || st.Conectado != (want == "conectado") {
			t.Errorf("%s: %+v %v", estado, st, err)
		}
	}
}

func TestEvolutionConectar(t *testing.T) {
	// instância nova: cria e já devolve o QR
	e, ch := evolutionFake(t, "ausente")
	q, err := e.Conectar(context.Background())
	if err != nil || q.Imagem != "data:image/png;base64,AAAA" || q.Codigo != "AB12" {
		t.Fatalf("%+v %v", q, err)
	}
	if len(*ch) != 2 {
		t.Fatalf("chamadas: %v", *ch)
	}
	// instância existente e desconectada: lê o QR em /instance/connect
	e, _ = evolutionFake(t, "close")
	q, err = e.Conectar(context.Background())
	if err != nil || q.Imagem != "data:image/png;base64,BBBB" {
		t.Fatalf("%+v %v", q, err)
	}
	// já conectada: nada a parear
	e, _ = evolutionFake(t, "open")
	if q, err = e.Conectar(context.Background()); err != nil || q.Imagem != "" {
		t.Fatalf("%+v %v", q, err)
	}
	if err := e.Desconectar(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestEvolutionErrosNaoVazamSegredos(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }))
	e := &Evolution{URL: srv.URL, Chave: "chave-secreta", Instancia: "nitrous"}
	_, err := e.Enviar(context.Background(), Mensagem{Para: "+5571999991234", Texto: "x"})
	srv.Close()
	if x, ok := err.(*Erro); !ok || x.Status != 500 || strings.Contains(err.Error(), "chave-secreta") || strings.Contains(err.Error(), "5571999991234") {
		t.Fatal(err)
	}
	// servidor fora do ar: o erro de rede não traz a URL
	_, err = e.Enviar(context.Background(), Mensagem{Para: "+5571999991234", Texto: "x"})
	if err == nil || strings.Contains(err.Error(), srv.URL) || strings.Contains(err.Error(), "chave-secreta") {
		t.Fatal(err)
	}
}

func TestEvolutionRecusaImagemQueNaoEPNG(t *testing.T) {
	r := respQR{Base64: "javascript:alert(1)"}
	if r.qr().Imagem != "" {
		t.Fatal("só data URL PNG")
	}
}

func TestSimulado(t *testing.T) {
	s := &Simulado{}
	if st, _ := s.Estado(context.Background()); !st.Conectado {
		t.Fatal("começa conectado")
	}
	s.DefinirConectado(false)
	if _, err := s.Enviar(context.Background(), Mensagem{Para: "+5571999991234", Texto: "x"}); err == nil {
		t.Fatal("desconectado não envia")
	}
	q, err := s.Conectar(context.Background())
	if err != nil || q.Imagem == "" {
		t.Fatal(q, err)
	}
	if st, _ := s.Estado(context.Background()); st.Situacao != "conectando" || st.Conectado {
		t.Fatalf("depois do QR fica conectando: %+v", st)
	}
	if _, err := s.Enviar(context.Background(), Mensagem{Para: "+5571999991234", Texto: "x"}); err == nil {
		t.Fatal("conectando não envia")
	}
	s.DefinirConectado(true)
	if _, err := s.Enviar(context.Background(), Mensagem{Para: "+5571999991234", Texto: "x"}); err != nil {
		t.Fatal(err)
	}
}

// ROB-43: resposta acima do teto (1 MiB) é erro, nunca dado cortado; corpo vazio continua valendo como sucesso.
func TestEvolutionRespostaAcimaDoTetoECorpoVazio(t *testing.T) {
	var corpo string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, corpo) }))
	defer srv.Close()
	e := &Evolution{URL: srv.URL, Chave: "chave-secreta", Instancia: "nitrous"}
	for _, vazio := range []string{"", " \n"} {
		corpo = vazio
		var out struct{ Status string }
		if st, err := e.chamar(context.Background(), "a consulta", http.MethodGet, "/x", nil, &out); err != nil || st != 200 {
			t.Fatalf("corpo %q: status %d, %v", vazio, st, err)
		}
	}
	valido := `{"key":{"id":"3EB0X"}}`
	corpo = valido + strings.Repeat(" ", 1<<20+1-len(valido))
	var out struct {
		Key struct{ ID string } `json:"key"`
	}
	_, err := e.chamar(context.Background(), "o envio", http.MethodPost, "/message/sendText/nitrous", map[string]any{"text": "oi"}, &out)
	if err == nil || out.Key.ID != "" || !strings.Contains(err.Error(), "resposta grande demais") {
		t.Fatalf("corpo de 1 MiB + 1: id=%q err=%v", out.Key.ID, err)
	}
}
