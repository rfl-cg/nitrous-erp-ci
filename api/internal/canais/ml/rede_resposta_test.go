package ml

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nitrous/api/internal/canais/conector"
)

// servidorCorpo devolve um servidor que responde com o status e o corpo dados.
func servidorCorpo(t *testing.T, status int, corpo string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(corpo))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// ROB-44: resposta de sucesso acima do teto vira erro claro (não JSON truncado, não «ilegível»).
func TestRespostaDeSucessoAcimaDoTetoFalhaClaro(t *testing.T) {
	c := &Conector{cliente: http.DefaultClient}
	srv := servidorCorpo(t, http.StatusOK, strings.Repeat("a", limiteCorpo+1))
	_, err := c.fazer(context.Background(), http.MethodGet, srv.URL, "tok", "", nil)
	var ind *conector.ErrIndisponivel
	if !errors.As(err, &ind) || ind.Msg != "A resposta do Mercado Livre veio grande demais." {
		t.Fatalf("200 acima do teto: veio %v", err)
	}
}

// ROB-44: resposta de sucesso exatamente no teto passa inteira.
func TestRespostaDeSucessoNoTetoPassa(t *testing.T) {
	c := &Conector{cliente: http.DefaultClient}
	srv := servidorCorpo(t, http.StatusOK, strings.Repeat("a", limiteCorpo))
	r, err := c.fazer(context.Background(), http.MethodGet, srv.URL, "tok", "", nil)
	if err != nil || r.status != http.StatusOK || len(r.corpo) != limiteCorpo {
		t.Fatalf("200 no teto: status=%d len=%d err=%v", r.status, len(r.corpo), err)
	}
}

// ROB-44: um 401 com corpo acima do teto mantém o status e cai na mesma reconexão de um 401 pequeno.
func TestRecusaGrandeTraduzPeloStatus(t *testing.T) {
	c := &Conector{cliente: http.DefaultClient}

	pequeno := servidorCorpo(t, http.StatusUnauthorized, `{"message":"invalid token"}`)
	rp, err := c.fazer(context.Background(), http.MethodGet, pequeno.URL, "tok", "", nil)
	if err != nil {
		t.Fatalf("401 pequeno: %v", err)
	}
	errPequeno := traduzir(rp)

	grande := servidorCorpo(t, http.StatusUnauthorized, strings.Repeat("a", limiteCorpo+10))
	rg, err := c.fazer(context.Background(), http.MethodGet, grande.URL, "tok", "", nil)
	if err != nil {
		t.Fatalf("401 grande deveria chegar como resposta, veio erro %v", err)
	}
	if rg.status != http.StatusUnauthorized {
		t.Fatalf("401 grande perdeu o status: %d", rg.status)
	}
	errGrande := traduzir(rg)

	var aut *conector.ErrAutenticacao
	if !errors.As(errGrande, &aut) || aut.Codigo != "token_invalido" || aut.Msg != "O Mercado Livre recusou o acesso da conta. Reconecte a conta." {
		t.Fatalf("401 grande: veio %v", errGrande)
	}
	if errPequeno == nil || errPequeno.Error() != errGrande.Error() {
		t.Fatalf("401 grande deveria dar a mesma mensagem do pequeno: %v x %v", errGrande, errPequeno)
	}
}

// ROB-44: a etiqueta acima do teto dela mantém a mensagem de hoje.
func TestEtiquetaAcimaDoTetoMantemMensagem(t *testing.T) {
	c := &Conector{cliente: http.DefaultClient}
	srv := servidorCorpo(t, http.StatusOK, strings.Repeat("a", limiteArquivoEtiquetas+1))
	_, err := c.fazerLimite(context.Background(), http.MethodGet, srv.URL, "tok", "", nil, limiteArquivoEtiquetas)
	var ind *conector.ErrIndisponivel
	if !errors.As(err, &ind) || ind.Msg != "O arquivo de etiquetas do Mercado Livre é grande demais. Gere com menos pedidos." {
		t.Fatalf("etiqueta acima do teto: veio %v", err)
	}
}
