package mail

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/rede"
)

type transporteBrevoTeste func(*http.Request) (*http.Response, error)

func (f transporteBrevoTeste) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBrevoAPIPromocao(t *testing.T) {
	id, campanha := uuid.New(), uuid.New()
	cliente := &http.Client{Transport: transporteBrevoTeste(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		if r.URL.String() != "https://api.brevo.com/v3/smtp/email" || r.Method != "POST" || r.Header.Get("api-key") != "chave-falsa" {
			t.Fatalf("requisição ao provedor: %s %s", r.Method, r.URL)
		}
		var dados struct {
			Sender                   map[string]string
			To                       []map[string]string
			Headers                  map[string]string
			Tags                     []string
			TextContent, HTMLContent string
		}
		if err := json.NewDecoder(r.Body).Decode(&dados); err != nil {
			t.Fatal(err)
		}
		if len(dados.To) != 1 || dados.To[0]["email"] != "cliente@nitrous.test" ||
			dados.Sender["email"] != "plataforma@nitrous.test" || dados.Sender["name"] != "Loja Centro" ||
			dados.TextContent == "" || dados.HTMLContent == "" || len(dados.Tags) != 1 || dados.Tags[0] != "mk-"+campanha.String() {
			t.Fatalf("dados do envio: %+v", dados)
		}
		if dados.Headers["List-Unsubscribe"] != "<https://nitrous.test/v1/publico/descadastro/token>" ||
			dados.Headers["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" ||
			dados.Headers["X-Mailin-custom"] != "nitrous_envio:"+id.String() ||
			dados.Headers["IdempotencyKey"] != id.String() {
			t.Fatalf("cabeçalhos: %v", dados.Headers)
		}
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"messageId":"<envio@nitrous.test>"}`))}, nil
	})}
	p := BrevoAPI{Chave: "chave-falsa", De: "Nitrous ERP <plataforma@nitrous.test>", cliente: cliente}
	msg, err := p.EnviarPromocao(context.Background(), Promocao{
		Msg: Msg{Para: "cliente@nitrous.test", Assunto: "Oferta", HTML: "<p>Oferta</p>", Corpo: "Oferta"},
		ID:  id, CampanhaID: campanha, RemetenteNome: "Loja Centro", Descadastro: "https://nitrous.test/v1/publico/descadastro/token",
	})
	if err != nil || msg != "<envio@nitrous.test>" {
		t.Fatalf("identificador: %q (%v)", msg, err)
	}
}

// ROB-43: confirmação acima do teto (4096 bytes) é erro do Brevo, nunca um identificador lido de corpo cortado.
func TestBrevoAPIRecusaConfirmacaoAcimaDoTeto(t *testing.T) {
	corpo := `{"messageId":"<envio@nitrous.test>"}`
	cliente := &http.Client{Transport: transporteBrevoTeste(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(corpo + strings.Repeat(" ", 4097-len(corpo))))}, nil
	})}
	p := BrevoAPI{Chave: "chave-falsa", De: "Nitrous ERP <plataforma@nitrous.test>", cliente: cliente}
	id, err := p.EnviarPromocao(context.Background(), Promocao{
		Msg: Msg{Para: "cliente@nitrous.test", Assunto: "Oferta", HTML: "<p>Oferta</p>", Corpo: "Oferta"},
		ID:  uuid.New(), CampanhaID: uuid.New(), RemetenteNome: "Loja", Descadastro: "https://nitrous.test/d",
	})
	var eb ErroBrevo
	if id != "" || !errors.As(err, &eb) || eb.Status != 201 || !errors.Is(err, rede.ErrCorpoGrande) || !strings.Contains(err.Error(), "Falha ao ler a confirmação") {
		t.Fatalf("id=%q err=%v", id, err)
	}
}
