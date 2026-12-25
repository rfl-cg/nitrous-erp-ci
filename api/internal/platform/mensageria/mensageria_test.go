package mensageria

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestNormalizarContato(t *testing.T) {
	casos := []struct {
		canal, in, out string
		erro           bool
	}{
		{CanalWhatsApp, "(75) 99999-1234", "5575999991234", false},
		{CanalWhatsApp, "+55 75 3221-6181", "557532216181", false},
		{CanalWhatsApp, "123", "", true},
		{CanalTelegram, " 123 456 ", "123456", false},
		{CanalTelegram, "", "", true},
		{"sms", "1", "", true},
	}
	for _, c := range casos {
		got, err := NormalizarContato(c.canal, c.in)
		if (err != nil) != c.erro || got != c.out {
			t.Errorf("%s %q: %q %v", c.canal, c.in, got, err)
		}
	}
}

func TestEsperaCresceELimita(t *testing.T) {
	if Espera(1) != 30*time.Second || Espera(2) != time.Minute || Espera(3) != 2*time.Minute || Espera(30) != time.Hour {
		t.Fatalf("espera: %v %v %v %v", Espera(1), Espera(2), Espera(3), Espera(30))
	}
}

func TestMascararContato(t *testing.T) {
	// SEG-24: telefone com a máscara do IAM, e-mail com a da auditoria, o resto com no máximo 40% à mostra.
	// Os casos de runa do ROB-31 (acento e emoji nas pontas; 7 runas davam pânico e 8 saíam inteiras) continuam aqui.
	casos := []struct{ in, want string }{
		// telefones do Brasil (whatsapp.Mascarar)
		{"5575999991234", "(75) •••••-1234"}, // como a fila grava o WhatsApp
		{"+5571988887777", "(71) •••••-7777"},
		{"71988887777", "(71) •••••-7777"}, // celular sem +55
		{"(71) 98888-7777", "(71) •••••-7777"},
		{"+55 71 98888-7777", "(71) •••••-7777"},
		{"557532216181", "(75) ••••-6181"}, // fixo, como a fila grava
		{"(75) 3221-6181", "(75) ••••-6181"},
		{"+55 75 3221-6181", "(75) ••••-6181"},
		// e-mails (texto.MascararEmailASCII)
		{"ana.souza@nitrous.test", "a***@nitrous.test"},
		{"a@nitrous.test", "a***@nitrous.test"}, // parte local curta
		{"a@b.co", "a***@b.co"},
		{"a@b.com", "a***@b.com"},
		{"ab@cd.com", "a***@cd.com"},
		{"élida@nitrous.test", "é***@nitrous.test"},
		{"é@b.cô", "é***@b.cô"},
		{"😀ana@nitrous.test", "😀***@nitrous.test"},
		// o resto: até 6 runas, só asterisco
		{"", ""},
		{"123", "***"},
		{"àéîõü1", "******"}, // 6 runas (12 bytes)
		{"çã😀é12", "******"}, // 6 runas, mas bem mais de 6 bytes
		{"abcdefg", "a*****g"},
		{"abcdefgh", "a******h"},
		{"abcdefghi", "a*******i"}, // antes «abcd*fghi»: 8 de 9 à mostra
		{"abcdefghij", "ab******ij"},
		{"@usuario_tg", "@u*******tg"},   // usuário do Telegram não é e-mail
		{"123456789", "1*******9"},       // chat do Telegram
		{"+14155550100", "+1********00"}, // número de fora do Brasil
		{"abcdefghijklmnopqrst", "abcd************qrst"},
		{"ção999991234", "çã********34"},
		{"😀😀😀😀😀😀😀😀😀😀", "😀😀******😀😀"},
		{"éb@c.côm", "é***@c.côm"},
	}
	for _, c := range casos {
		got := MascararContato(c.in)
		if got != c.want {
			t.Errorf("MascararContato(%q)=%q, esperava %q", c.in, got, c.want)
		}
		if !utf8.ValidString(got) {
			t.Errorf("MascararContato(%q)=%q não é UTF-8 válido", c.in, got)
		}
	}
	// a regra geral nunca mostra mais de 40%, de 0 a 40 runas, com runas de 1 a 4 bytes
	pedacos := []rune("xé€😀")
	for n := 0; n <= 40; n++ {
		r := make([]rune, n)
		for i := range r {
			r[i] = pedacos[i%len(pedacos)]
		}
		in := string(r)
		got := MascararContato(in)
		if !utf8.ValidString(got) || utf8.RuneCountInString(got) != n {
			t.Fatalf("MascararContato(%q)=%q: UTF-8 inválido ou tamanho mudou", in, got)
		}
		if visiveis := n - strings.Count(got, "*"); visiveis*5 > n*2 {
			t.Errorf("MascararContato(%q)=%q mostra %d de %d (mais de 40%%)", in, got, visiveis, n)
		}
	}
}

// SEG-24 (revisão): no Telegram o destino é chat id; um id de 10 dígitos com «DDD» válido não vira telefone fixo.
func TestMascararContatoDoCanalTelegram(t *testing.T) {
	casos := []struct{ canal, entrada, quer string }{
		{CanalTelegram, "7123456789", "71******89"},
		{CanalTelegram, "@usuario_nitrous", "@us**********ous"},
		{CanalWhatsApp, "71999997777", "(71) •••••-7777"},
	}
	for _, c := range casos {
		if got := mascararContatoDoCanal(c.canal, c.entrada); got != c.quer {
			t.Errorf("mascararContatoDoCanal(%q, %q) = %q, quer %q", c.canal, c.entrada, got, c.quer)
		}
	}
}
