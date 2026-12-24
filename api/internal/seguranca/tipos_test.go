package seguranca

import "testing"

func TestRedeEFamiliaDoNavegador(t *testing.T) {
	if redeDe("203.0.113.7") != redeDe("203.0.113.250") || redeDe("203.0.113.7") == redeDe("203.0.114.7") {
		t.Error("o IPv4 se agrupa por /24")
	}
	if redeDe("2001:db8:1::1") != redeDe("2001:db8:1:ffff::2") || redeDe("2001:db8:1::1") == redeDe("2001:db8:2::1") {
		t.Error("o IPv6 se agrupa por /48")
	}
	if got := familiaNavegador("Mozilla/5.0 (Windows NT 10.0) AppleWebKit/537.36 Chrome/130.0 Safari/537.36 Edg/130.0"); got != "Edge em Windows" {
		t.Errorf("navegador: %q", got)
	}
	if got := familiaNavegador("curl/8.0"); got != "Navegador" {
		t.Errorf("navegador: %q", got)
	}
}
