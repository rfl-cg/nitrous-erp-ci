package canais

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/segredo"
)

func novoCofreTeste(t *testing.T) *Cofre {
	t.Helper()
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		t.Fatal(err)
	}
	m, err := segredo.Novo(k)
	if err != nil {
		t.Fatal(err)
	}
	c, err := NovoCofre(m)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCofreCifraEAmarraEmpresaEConta(t *testing.T) {
	c := novoCofreTeste(t)
	tenant, conta := uuid.New(), uuid.New()
	cr := conector.Credencial{Acesso: "APP_USR-segredo-acesso", Renovacao: "TG-segredo-renovacao", ExpiraEm: time.Now().Add(time.Hour)}
	sel, err := c.Selar(tenant, conta, cr)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range [][]byte{sel.Acesso, sel.Renovacao} {
		if strings.Contains(string(b), "segredo") {
			t.Fatal("o texto cifrado contém o segredo em claro")
		}
	}
	volta, err := c.Abrir(tenant, conta, sel)
	if err != nil || volta.Acesso != cr.Acesso || volta.Renovacao != cr.Renovacao {
		t.Fatalf("ida e volta: %v", err)
	}
	// copiar a linha para outra conta ou empresa não decifra (o contexto autenticado inclui empresa e conta)
	if _, err := c.Abrir(tenant, uuid.New(), sel); err == nil {
		t.Fatal("abriu a credencial numa conta diferente")
	}
	if _, err := c.Abrir(uuid.New(), conta, sel); err == nil {
		t.Fatal("abriu a credencial numa empresa diferente")
	}
	// trocar acesso por renovação também não passa (o rótulo entra no contexto)
	if _, err := c.Abrir(tenant, conta, Selada{Acesso: sel.Renovacao, Renovacao: sel.Acesso, ExpiraEm: sel.ExpiraEm}); err == nil {
		t.Fatal("abriu com os campos trocados")
	}
	// outra chave mestra não abre
	if _, err := novoCofreTeste(t).Abrir(tenant, conta, sel); err == nil {
		t.Fatal("outra chave mestra abriu")
	}
}

// A credencial nunca vira texto: String, %v, %+v, %#v, JSON e log mostram só «[credencial]».
func TestCredencialNuncaViraTexto(t *testing.T) {
	cr := conector.Credencial{Acesso: "ACESSO-SECRETO-123", Renovacao: "RENOVACAO-SECRETA-456", ExpiraEm: time.Now()}
	for nome, s := range map[string]string{
		//lint:ignore S1025 o teste confere de propósito a formatação com %s
		"String": cr.String(), "%v": fmt.Sprintf("%v", cr), "%+v": fmt.Sprintf("%+v", cr), "%#v": fmt.Sprintf("%#v", cr), "%s": fmt.Sprintf("%s", cr), "ponteiro": fmt.Sprintf("%+v", &cr),
	} {
		if strings.Contains(s, "SECRET") {
			t.Errorf("%s vazou: %s", nome, s)
		}
	}
	b, _ := json.Marshal(map[string]any{"c": cr, "p": &cr})
	if strings.Contains(string(b), "SECRET") {
		t.Errorf("JSON vazou: %s", b)
	}
	var buf strings.Builder
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("teste", "cred", cr, "ponteiro", &cr)
	if strings.Contains(buf.String(), "SECRET") {
		t.Errorf("log vazou: %s", buf.String())
	}
}

func TestEstadoDoOAuthCifradoComValidade(t *testing.T) {
	c := novoCofreTeste(t)
	agora := time.Now()
	e := estado{Tenant: uuid.New(), ID: uuid.New(), Expira: agora.Add(10 * time.Minute).Unix()}
	s, err := c.SelarEstado(e)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s, e.Tenant.String()) {
		t.Fatal("o state mostra a empresa em claro")
	}
	if got, err := c.AbrirEstado(s, agora); err != nil || got != e {
		t.Fatalf("abrir: %v %+v", err, got)
	}
	if _, err := c.AbrirEstado(s, agora.Add(11*time.Minute)); err == nil {
		t.Fatal("state vencido foi aceito")
	}
	adulterado := s[:len(s)-2] + "AA"
	if _, err := c.AbrirEstado(adulterado, agora); err == nil {
		t.Fatal("state adulterado foi aceito")
	}
	if _, err := c.AbrirEstado("lixo", agora); err == nil {
		t.Fatal("lixo foi aceito")
	}
}
