package mail

import "testing"

// DUP-100: no webhook da Brevo, «Fulano <a@b.com>» suprime a@b.com, e um endereço que não se salva fica de fora sem
// reprovar o lote.
func TestSupressoesDoLoteExtraiNomeEPulaLixo(t *testing.T) {
	got, err := supressoesDoLote([]BrevoWebhookEvento{
		{Evento: "hard_bounce", Email: "Fulano <Fulano@Loja.nitrous.test>"},
		{Evento: "blocked", Email: "lixo sem arroba"},
		{Evento: "invalid_email", Email: ""},
		{Evento: "soft_bounce", Email: "outro@loja.nitrous.test"},
	})
	if err != nil {
		t.Fatalf("lote com nome e lixo não pode reprovar: %v", err)
	}
	if len(got) != 1 || got[0].motivo != "hard_bounce" || got[0].hash != hashEndereco("fulano@loja.nitrous.test") {
		t.Fatalf("supressões = %+v; queria só a de fulano@loja.nitrous.test", got)
	}
	if _, err := supressoesDoLote([]BrevoWebhookEvento{{Evento: ""}}); err == nil {
		t.Fatal("evento vazio deveria reprovar o lote")
	}
}
