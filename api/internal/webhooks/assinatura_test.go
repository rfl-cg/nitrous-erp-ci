package webhooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/eventos"
)

func TestAssinaturaConfere(t *testing.T) {
	corpo := []byte(`{"id":"x"}`)
	agora := time.Unix(1763491200, 0)
	h := Assinar(agora, corpo, "whsec_novo", "whsec_antigo")
	if !strings.HasPrefix(h, "t=1763491200,v1=") || strings.Count(h, "v1=") != 2 {
		t.Fatalf("cabeçalho: %s", h)
	}
	// o receptor com o segredo novo OU com o antigo confere
	for _, seg := range []string{"whsec_novo", "whsec_antigo"} {
		if err := Conferir(h, corpo, seg, agora.Add(time.Minute)); err != nil {
			t.Fatalf("%s: %v", seg, err)
		}
	}
	if err := Conferir(h, corpo, "whsec_outro", agora); err == nil {
		t.Fatal("segredo errado não pode conferir")
	}
	if err := Conferir(h, []byte(`{"id":"y"}`), "whsec_novo", agora); err == nil {
		t.Fatal("corpo alterado não pode conferir")
	}
	// reenvio de uma captura antiga (e relógio no futuro) é recusado
	if err := Conferir(h, corpo, "whsec_novo", agora.Add(6*time.Minute)); err == nil {
		t.Fatal("assinatura de mais de 5 minutos deveria ser recusada")
	}
	if err := Conferir(h, corpo, "whsec_novo", agora.Add(-6*time.Minute)); err == nil {
		t.Fatal("assinatura do futuro deveria ser recusada")
	}
	if err := Conferir("v1=abc", corpo, "x", agora); err == nil {
		t.Fatal("sem t deveria ser recusada")
	}
	// o algoritmo documentado: v1 = hex(HMAC-SHA256(segredo, t + "." + corpo))
	m := hmac.New(sha256.New, []byte("k"))
	m.Write([]byte("100.{}"))
	if got, want := Assinar(time.Unix(100, 0), []byte("{}"), "k"), "t=100,v1="+hex.EncodeToString(m.Sum(nil)); got != want {
		t.Fatalf("assinatura: %s, esperava %s", got, want)
	}
}

// O cabeçalho é contrato público com quem recebe os webhooks: este valor foi calculado antes da extração de assinaturaHex e não pode mudar.
func TestAssinaturaCabecalhoFixo(t *testing.T) {
	const esperado = "t=1700000000,v1=fa216b49096efaae0eac6111237eefc3bf3ee2f21b28a1af7e91c02410906f60,v1=17f3ec35a8bb01412a6ffc8188a3a05e099c5b16905bc9f520db44240a89db12"
	if got := Assinar(time.Unix(1700000000, 0), []byte(`{"a":1}`), "s1", "s2"); got != esperado {
		t.Fatalf("cabeçalho mudou:\n%s\nesperava\n%s", got, esperado)
	}
	agora := time.Unix(1700000000, 0)
	for _, seg := range []string{"s1", "s2"} {
		if err := Conferir(esperado, []byte(`{"a":1}`), seg, agora); err != nil {
			t.Fatalf("%s: %v", seg, err)
		}
	}
}

func TestConferirRecusaSegredoVazioEHexCurto(t *testing.T) {
	corpo := []byte(`{"a":1}`)
	agora := time.Unix(1700000000, 0)
	h := Assinar(agora, corpo, "s1")
	if err := Conferir(h, corpo, "", agora); err == nil {
		t.Fatal("segredo vazio não pode conferir")
	}
	hex := strings.TrimPrefix(strings.Split(h, ",")[1], "v1=")
	for _, v := range []string{"", hex[:len(hex)-2], hex + "00"} {
		if err := Conferir("t=1700000000,v1="+v, corpo, "s1", agora); err == nil {
			t.Fatalf("v1 de tamanho diferente (%d) não pode conferir", len(v))
		}
	}
}

func TestCorpoSemCusto(t *testing.T) {
	e := eventos.EventoSistema{ID: uuid.New(), Tipo: eventos.EstoqueAjustado, Versao: 1, Agregado: "ajuste_estoque", AgregadoID: uuid.New(), Canal: "api", OcorridoEm: time.Now(),
		Carga: json.RawMessage(`{"id":"1","numero":3,"custo_unit":"9,50","itens":[{"item_id":"a","quantidade":"2","Custo":"1","margem_pct":"3"},{"item_id":"b","lucro":"2"}],"total":"10"}`)}
	b, err := corpoDoEvento(e)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.ToLower(string(b))
	for _, proibido := range []string{"custo", "margem", "lucro"} {
		if strings.Contains(s, proibido) {
			t.Fatalf("o corpo vazou %q: %s", proibido, b)
		}
	}
	var env map[string]any
	if err := json.Unmarshal(b, &env); err != nil {
		t.Fatal(err)
	}
	carga := env["carga"].(map[string]any)
	if carga["total"] != "10" || carga["numero"].(float64) != 3 || env["tipo"] != eventos.EstoqueAjustado || env["versao"].(float64) != 1 {
		t.Fatalf("o resto da carga deveria ficar: %s", b)
	}
	if itens := carga["itens"].([]any); itens[0].(map[string]any)["quantidade"] != "2" {
		t.Fatalf("itens: %v", itens)
	}
}

func TestCasaEventos(t *testing.T) {
	cases := []struct {
		ass, tipo string
		ok        bool
	}{{"*", "venda.criada", true}, {"venda.*", "venda.criada", true}, {"venda.*", "venda_x.criada", false}, {"nota.*", "nota_compra.recebida", false},
		{"nota_compra.*", "nota_compra.recebida", true}, {"venda.criada", "venda.criada", true}, {"venda.criada", "venda.gerada", false}}
	for _, c := range cases {
		if casa(c.ass, c.tipo) != c.ok {
			t.Errorf("casa(%q, %q) deveria ser %v", c.ass, c.tipo, c.ok)
		}
	}
}
