package whatsapp

import "testing"

func TestNumeroDoJid(t *testing.T) {
	for jid, want := range map[string]string{
		"5571999991234@s.whatsapp.net":   "+5571999991234",
		"5571999991234:7@s.whatsapp.net": "+5571999991234",
		"557199991234@s.whatsapp.net":    "+5571999991234", // sem o nono dígito
		"5571999991234@lid":              "",
		"5571999991234@g.us":             "",
		"551133334444@s.whatsapp.net":    "", // fixo
	} {
		got, ok := Chave{RemoteJid: jid}.Numero()
		if (want == "") == ok || (ok && got != want) {
			t.Errorf("%s: %q %v, esperava %q", jid, got, ok, want)
		}
	}
}

// O fixo (WhatsApp Business) só entra na caixa de conversas da empresa (Telefone); o Assistente segue só com celular (Numero).
func TestTelefoneAceitaFixo(t *testing.T) {
	k := Chave{RemoteJid: "551133334444@s.whatsapp.net"}
	if got, ok := k.Telefone(); !ok || got != "+551133334444" {
		t.Errorf("fixo: %q %v", got, ok)
	}
	if _, ok := k.Numero(); ok {
		t.Error("Numero não aceita fixo")
	}
	if got, ok := (Chave{RemoteJid: "557199991234@s.whatsapp.net"}).Telefone(); !ok || got != "+5571999991234" {
		t.Errorf("celular sem o nono dígito: %q %v", got, ok)
	}
}

func TestAssinaturaInstancia(t *testing.T) {
	a := AssinaturaInstancia("segredo", "nx1")
	if a == "" || a == AssinaturaInstancia("segredo", "nx2") || a == AssinaturaInstancia("outro", "nx1") || a != AssinaturaInstancia("segredo", "nx1") {
		t.Fatal("a assinatura depende do segredo e da instância, e é estável")
	}
}

func TestAssinaturaConfere(t *testing.T) {
	a := AssinaturaInstancia("segredo", "nx1")
	if !AssinaturaConfere("segredo", "nx1", a) || AssinaturaConfere("segredo", "nx2", a) || AssinaturaConfere("outro", "nx1", a) || AssinaturaConfere("segredo", "nx1", "") {
		t.Fatal("confere só a assinatura da própria instância")
	}
}

// WA-03: o estado da conexão vem em data.state (ou data.connection); outros eventos e estados desconhecidos não valem.
func TestEventoConexao(t *testing.T) {
	casos := []struct {
		corpo  string
		estado string
		ok     bool
	}{
		{`{"event":"connection.update","instance":"nitrous","data":{"instance":"nitrous","state":"open"}}`, "open", true},
		{`{"event":"CONNECTION_UPDATE","instance":"nitrous","data":{"state":"CLOSE"}}`, "close", true},
		{`{"event":"connection.update","instance":"nitrous","data":{"connection":"connecting"}}`, "connecting", true},
		{`{"event":"connection.update","instance":"nitrous","data":{"state":"refused"}}`, "", false},
		{`{"event":"messages.upsert","instance":"nitrous","data":{"state":"open"}}`, "", false},
		{`{"event":"connection.update","instance":"nitrous","data":"x"}`, "", false},
	}
	for _, c := range casos {
		ev, ok := LerEvento([]byte(c.corpo))
		if !ok {
			t.Fatalf("%s: envelope", c.corpo)
		}
		if estado, ok := ev.Conexao(); estado != c.estado || ok != c.ok {
			t.Errorf("%s: %q %v, esperava %q %v", c.corpo, estado, ok, c.estado, c.ok)
		}
	}
}
