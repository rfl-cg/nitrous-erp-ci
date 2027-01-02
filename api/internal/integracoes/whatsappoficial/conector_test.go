package whatsappoficial

import "testing"

func TestSoDigitosSoAscii(t *testing.T) {
	for s, quer := range map[string]bool{"100200300100": true, "": false, "12a": false, "٣٣٣": false, "１２３": false, "12 3": false} {
		if soDigitos(s) != quer {
			t.Errorf("soDigitos(%q) = %v", s, !quer)
		}
	}
}
