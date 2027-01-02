package asaas

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/shopspring/decimal"
)

// O contrato A0 do falso: o cliente fala com ele sem sair do processo, o pagamento e o estorno mudam o estado e o aviso leva o token.
func TestFalsoAtendeOCliente(t *testing.T) {
	ctx := context.Background()
	f := NovoFalso("chave-de-teste", "token-do-webhook-com-32-caracteres!!")
	c := Novo(Config{Chave: "chave-de-teste", HTTP: &http.Client{Transport: f}})
	var avisos []string
	f.Destino = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var e Evento
		_ = json.NewDecoder(r.Body).Decode(&e)
		if r.URL.Path == RotaWebhook && r.Header.Get("asaas-access-token") == f.TokenWebhook {
			avisos = append(avisos, e.Evento)
		}
	})

	cli, err := c.CriarCliente(ctx, NovoClienteExterno{Nome: "Empresa Teste", CpfCnpj: "00000000000191", ReferenciaExterna: "e1", SemAvisosDoProvedor: true})
	if err != nil {
		t.Fatal(err)
	}
	if achados, err := c.BuscarClientes(ctx, "00000000000191"); err != nil || len(achados) != 1 || achados[0].ID != cli.ID {
		t.Fatalf("clientes: %v %v", achados, err)
	}
	f.PerderResposta = 1
	nova := NovaCobranca{Cliente: cli.ID, Forma: FormaLivre, Valor: "99.90", Vencimento: "2027-02-01", ReferenciaExterna: "f1"}
	if _, err := c.CriarCobranca(ctx, nova); !Incerto(err) {
		t.Fatalf("resposta perdida deveria ser incerta: %v", err)
	}
	achadas, _, err := c.ListarCobrancas(ctx, Filtro{ReferenciaExterna: "f1"})
	if err != nil || len(achadas) != 1 || LinkSeguro(achadas[0].Link) == "" {
		t.Fatalf("cobranças: %+v %v", achadas, err)
	}
	id := achadas[0].ID
	if err := f.Confirmar(id, FormaPix); err != nil {
		t.Fatal(err)
	}
	if got, err := c.Estornar(ctx, id, decimal.RequireFromString("10")); err != nil || !got.Paga() || got.Estornado().String() != "10" {
		t.Fatalf("estorno parcial: %+v %v", got, err)
	}
	if len(avisos) != 1 || avisos[0] != "PAYMENT_RECEIVED" {
		t.Fatalf("avisos: %v", avisos)
	}
	if _, err := Novo(Config{Chave: "outra", HTTP: &http.Client{Transport: f}}).ObterCobranca(ctx, id); err == nil {
		t.Fatal("chave errada tinha de ser recusada")
	}
}

func TestLinkSeguroSoAsaas(t *testing.T) {
	for endereco, quer := range map[string]bool{
		"https://www.asaas.com/i/abc": true, "https://sandbox.asaas.com/i/abc": true, "http://www.asaas.com/i/abc": false,
		"https://asaas.com.exemplo.test/i": false, "https://exemplo.test/asaas.com": false, "https://u@asaas.com/i": false, "javascript:alert(1)": false, "": false,
	} {
		if (LinkSeguro(endereco) != "") != quer {
			t.Errorf("%q: esperado %v", endereco, quer)
		}
	}
}
