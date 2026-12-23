package app_test

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"nitrous/api/internal/platform/rede"
)

// Chamadas públicas dos canais de venda que os testes de todos os canais compartilham (retorno do OAuth e receptor de avisos).

// retornoCanal chama o retorno público do canal como o navegador do lojista: os parâmetros que o canal devolveu (code, state e o que
// mais ele mandar) e o cookie do nonce da conexão. Devolve o destino do redirecionamento (303).
func retornoCanal(t *testing.T, h *harness, canal, state string, extras url.Values) string {
	t.Helper()
	cl := &http.Client{CheckRedirect: rede.SemRedirecionar}
	q := url.Values{"state": {state}}
	for k, v := range extras {
		q[k] = v
	}
	req, _ := http.NewRequest(http.MethodGet, h.srv.URL+"/v1/canais/retorno/"+canal+"?"+q.Encode(), nil)
	if n, ok := noncesCanais.Load(state); ok {
		req.AddCookie(&http.Cookie{Name: "nitrous_canais_nonce", Value: n.(string)})
	}
	res, err := cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("o retorno deveria redirecionar (303): %d %s", res.StatusCode, b)
	}
	return res.Header.Get("Location")
}

// postAvisoCanal entrega um aviso (webhook) ao receptor público do canal e devolve o status.
func postAvisoCanal(t *testing.T, h *harness, canal string, corpo []byte, cab http.Header) int {
	t.Helper()
	return postAvisoCanalEm(t, h, canal, "", "application/json", corpo, cab)
}

// postAvisoCanalEm é o postAvisoCanal com a consulta da URL de avisos (canais cuja prova de origem vai nela, como a Tray) e o tipo do corpo
// (a Tray manda formulário).
func postAvisoCanalEm(t *testing.T, h *harness, canal, consulta, tipo string, corpo []byte, cab http.Header) int {
	t.Helper()
	destino := h.srv.URL + "/v1/canais/avisos/" + canal
	if consulta != "" {
		destino += "?" + consulta
	}
	req, _ := http.NewRequest(http.MethodPost, destino, strings.NewReader(string(corpo)))
	req.Header.Set("Content-Type", tipo)
	for k, v := range cab {
		req.Header[k] = v
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode
}
