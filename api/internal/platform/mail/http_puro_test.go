package mail

// TEST-127: a leitura do corpo das duas rotas públicas de e-mail (webhook da Brevo e descadastro em um clique).

import (
	"bytes"
	"mime/multipart"
	"reflect"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// loteBrevo é um lote JSON com n eventos iguais.
func loteBrevo(n int) []byte {
	return []byte("[" + strings.TrimSuffix(strings.Repeat(`{"event":"delivered"},`, n), ",") + "]")
}

func TestLerEventosBrevo(t *testing.T) {
	um := `{"event":"hard_bounce","email":"destino@nitrous.test","message-id":"<m1@nitrous.test>","X-Mailin-custom":"c","link":"l","ts_event":10,"ts_epoch":20,"extra":{"a":1}}`
	querUm := BrevoWebhookEvento{Evento: "hard_bounce", Email: "destino@nitrous.test", MessageID: "<m1@nitrous.test>", Custom: "c", Link: "l", Timestamp: 10, Epoch: 20}
	for nome, corpo := range map[string]string{"objeto": " \n" + um + "\n", "lista": "[" + um + "]"} {
		got, err := lerEventosBrevo([]byte(corpo))
		if err != nil || !reflect.DeepEqual(got, []BrevoWebhookEvento{querUm}) {
			t.Errorf("%s: %+v %v", nome, got, err)
		}
	}
	// objeto sem os campos passa daqui; a rota recusa o evento sem nome
	if got, err := lerEventosBrevo([]byte(`{}`)); err != nil || len(got) != 1 || got[0] != (BrevoWebhookEvento{}) {
		t.Errorf("objeto vazio: %+v %v", got, err)
	}
	if got, err := lerEventosBrevo(loteBrevo(500)); err != nil || len(got) != 500 || got[499].Evento != "delivered" {
		t.Errorf("teto de 500: %d %v", len(got), err)
	}
	ruins := map[string]string{
		"vazio": "", "só espaço": "  \n ", "lista vazia": "[]", "501 eventos": string(loteBrevo(501)), "nulo": "null", "número": "7",
		"texto": `"delivered"`, "lixo": "event=delivered", "objeto cortado": `{"event":"x"`, "lista cortada": `[{"event":"x"}`,
		"tipo errado": `{"event":5}`, "lista de números": `[1,2]`, "dois objetos": `{"event":"a"}{"event":"b"}`,
	}
	for nome, corpo := range ruins {
		got, err := lerEventosBrevo([]byte(corpo))
		ae, ok := apperr.As(err)
		if got != nil || !ok || ae.Kind != apperr.KindInvalid || ae.Fields["body"] != "Envie um evento JSON ou um lote com 1 a 500 eventos." {
			t.Errorf("%s: got=%d err=%v", nome, len(got), err)
		}
	}
}

// formularioMultipart monta o corpo com os pares dados e devolve o Content-Type com o separador.
func formularioMultipart(t *testing.T, pares ...[2]string) (string, []byte) {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for _, p := range pares {
		if err := w.WriteField(p[0], p[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return w.FormDataContentType(), b.Bytes()
}

func TestFormularioDescadastro(t *testing.T) {
	const url = "application/x-www-form-urlencoded"
	casos := []struct {
		nome, tipo, corpo string
		quer              bool
	}{
		{"um clique", url, "List-Unsubscribe=One-Click", true},
		{"com charset", url + "; charset=UTF-8", "List-Unsubscribe=One-Click&outro=1", true},
		{"sem o campo", url, "outro=One-Click", false},
		{"valor errado", url, "List-Unsubscribe=one-click", false},
		{"corpo vazio", url, "", false},
		{"escape quebrado", url, "List-Unsubscribe=%zz", false},
		{"sem tipo", "", "List-Unsubscribe=One-Click", false},
		{"tipo lixo", ";;;", "List-Unsubscribe=One-Click", false},
		{"tipo não aceito", "application/json", `{"List-Unsubscribe":"One-Click"}`, false},
		{"multipart sem separador", "multipart/form-data", "List-Unsubscribe=One-Click", false},
		{"multipart lixo", "multipart/form-data; boundary=x", "lixo", false},
	}
	for _, c := range casos {
		if got := FormularioDescadastro(c.tipo, []byte(c.corpo)); got != c.quer {
			t.Errorf("%s: %v, queria %v", c.nome, got, c.quer)
		}
	}

	um := [2]string{"List-Unsubscribe", "One-Click"}
	for nome, c := range map[string]struct {
		pares [][2]string
		quer  bool
	}{
		"um campo":         {[][2]string{um}, true},
		"com outro campo":  {[][2]string{um, {"outro", "1"}}, true},
		"campo repetido":   {[][2]string{um, um}, false},
		"valor errado":     {[][2]string{{"List-Unsubscribe", "Sim"}}, false},
		"sem o campo":      {[][2]string{{"outro", "One-Click"}}, false},
		"formulário vazio": {nil, false},
	} {
		tipo, corpo := formularioMultipart(t, c.pares...)
		if got := FormularioDescadastro(tipo, corpo); got != c.quer {
			t.Errorf("multipart %s: %v, queria %v", nome, got, c.quer)
		}
	}
	tipo, corpo := formularioMultipart(t, um)
	if FormularioDescadastro(tipo, corpo[:len(corpo)-10]) {
		t.Error("multipart cortado não vale")
	}
}
