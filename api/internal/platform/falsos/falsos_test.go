package falsos_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/integracoes/correios"
	"nitrous/api/internal/integracoes/jadlog"
	"nitrous/api/internal/platform/falsos"
)

type simples struct{ zerado int }

func (s *simples) Reiniciar() { s.zerado++ }

type completo struct {
	simples
	falha  int
	atraso time.Duration
}

func (c *completo) DefinirFalha(n int)            { c.falha = n }
func (c *completo) DefinirAtraso(d time.Duration) { c.atraso = d }
func (c *completo) Contagens() map[string]int     { return map[string]int{"b": 2, "a": 1} }

func chamar(h http.Handler, metodo, alvo string) (int, string) {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(metodo, alvo, nil))
	b, _ := io.ReadAll(rec.Body)
	return rec.Code, string(b)
}

func TestPainel(t *testing.T) {
	c := &completo{}
	mux := http.NewServeMux()
	falsos.Painel(mux, c)
	casos := []struct {
		metodo, alvo string
		codigo       int
		corpo        string
	}{
		{"POST", "/__fake/reset", 204, ""},
		{"POST", "/__fake/falha?status=503", 204, ""},
		{"POST", "/__fake/falha?status=0", 204, ""},
		{"POST", "/__fake/falha?status=600", 400, "status inválido\n"},
		{"POST", "/__fake/falha?status=-1", 400, "status inválido\n"},
		{"POST", "/__fake/falha", 400, "status inválido\n"},
		{"POST", "/__fake/atraso?ms=250", 204, ""},
		{"POST", "/__fake/atraso?ms=-5", 400, "ms inválido\n"},
		{"POST", "/__fake/atraso?ms=x", 400, "ms inválido\n"},
		{"GET", "/__fake/chamadas", 200, "{\"a\":1,\"b\":2}\n"},
	}
	for _, k := range casos {
		code, corpo := chamar(mux, k.metodo, k.alvo)
		if code != k.codigo || corpo != k.corpo {
			t.Errorf("%s %s = %d %q; quero %d %q", k.metodo, k.alvo, code, corpo, k.codigo, k.corpo)
		}
	}
	if c.zerado != 1 || c.falha != 0 || c.atraso != 250*time.Millisecond {
		t.Errorf("estado = %+v", c)
	}
}

func TestPainelSoRegistraOQueOControleSuporta(t *testing.T) {
	mux := http.NewServeMux()
	falsos.Painel(mux, &simples{})
	if code, _ := chamar(mux, "POST", "/__fake/reset"); code != 204 {
		t.Errorf("reset = %d", code)
	}
	for _, alvo := range []string{"/__fake/falha?status=1", "/__fake/atraso?ms=1", "/__fake/chamadas"} {
		if code, _ := chamar(mux, "GET", alvo); code != 404 {
			t.Errorf("%s = %d; quero 404", alvo, code)
		}
	}
}

// Contrato dos binários correiosfake e jadlogfake: o mesmo painel montado sobre os simuladores reais.
type correiosCtl struct{ *correios.Falso }

func (c correiosCtl) Contagens() map[string]int {
	return map[string]int{"token": c.Contagem("token"), "preco": c.Contagem("preco"), "prazo": c.Contagem("prazo")}
}

type jadlogCtl struct{ *jadlog.Falso }

func (c jadlogCtl) Contagens() map[string]int { return map[string]int{"frete": c.Contagem()} }

func TestPainelSobreCorreiosEJadlog(t *testing.T) {
	for nome, esperado := range map[string]string{
		"correios": `{"prazo":0,"preco":0,"token":0}`,
		"jadlog":   `{"frete":0}`,
	} {
		mux := http.NewServeMux()
		if nome == "correios" {
			falsos.Painel(mux, correiosCtl{correios.NovoFalso()})
		} else {
			falsos.Painel(mux, jadlogCtl{jadlog.NovoFalso()})
		}
		srv := httptest.NewServer(mux)
		res, err := http.Post(srv.URL+"/__fake/falha?status=503", "", nil)
		if err != nil || res.StatusCode != 204 {
			t.Fatalf("%s falha: %v %v", nome, err, res)
		}
		res, err = http.Get(srv.URL + "/__fake/chamadas")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if strings.TrimSpace(string(b)) != esperado {
			t.Errorf("%s chamadas = %s; quero %s", nome, b, esperado)
		}
		srv.Close()
	}
}

func TestReiniciar(t *testing.T) {
	n := 0
	mux := http.NewServeMux()
	falsos.Reiniciar(mux, func() { n++ })
	if code, _ := chamar(mux, "POST", "/__fake/reset"); code != 204 || n != 1 {
		t.Errorf("reset = %d, chamadas = %d; quero 204 e 1", code, n)
	}
}

func TestJSON(t *testing.T) {
	casos := []struct {
		nome   string
		status int
		v      any
		corpo  string
	}{
		{"valor codificado", http.StatusCreated, map[string]int{"id": 7}, "{\"id\":7}\n"},
		{"[]byte vai como veio", http.StatusOK, []byte(`{"pronto":true}`), `{"pronto":true}`},
		{"erro com corpo", http.StatusUnprocessableEntity, map[string]string{"erro": "inválido"}, "{\"erro\":\"inválido\"}\n"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			rec := httptest.NewRecorder()
			falsos.JSON(rec, c.status, c.v)
			if rec.Code != c.status {
				t.Errorf("status = %d; quer %d", rec.Code, c.status)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q", ct)
			}
			if got := rec.Body.String(); got != c.corpo {
				t.Errorf("corpo = %q; quer %q", got, c.corpo)
			}
		})
	}
}
