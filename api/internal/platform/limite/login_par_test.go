package limite

import (
	"testing"
	"time"
)

const (
	ipA = "203.0.113.10:5000"
	ipB = "203.0.113.20:5000"
)

// relogio troca o relógio dos dois limitadores do LoginPar (testes).
func relogio(p *LoginPar, agora func() time.Time) { p.par.Agora, p.email.Agora = agora, agora }

func TestLoginParBloqueiaSoOIPQueErrou(t *testing.T) {
	p := NovoLoginPar(10, 15*time.Minute, 4)
	for i := 0; i < 10; i++ {
		if _, ok := p.Permitir("Contador@Nitrous.test", ipA); !ok {
			t.Fatalf("tentativa %d do IP A bloqueada cedo", i+1)
		}
		p.ErroDeSenha("contador@nitrous.test")
	}
	if retry, ok := p.Permitir("contador@nitrous.test", ipA); ok || retry <= 0 {
		t.Fatalf("o IP A deveria estar bloqueado, ok=%v retry=%v", ok, retry)
	}
	// o dono, de outro IP, ainda entra, e o acerto zera
	if _, ok := p.Permitir("contador@nitrous.test", ipB); !ok {
		t.Fatal("o IP B não pode ser travado pelas falhas do IP A")
	}
	p.Zerar("contador@nitrous.test", ipB)
	if _, ok := p.Permitir("contador@nitrous.test", ipB); !ok {
		t.Fatal("depois do acerto o IP B segue livre")
	}
}

func TestLoginParTetoDoEmailInteiro(t *testing.T) {
	p := NovoLoginPar(10, 15*time.Minute, 4)
	for i := 0; i < 40; i++ {
		ip := "198.51.100." + string(rune('0'+i%10)) + string(rune('0'+i/10)) + ":1"
		if _, ok := p.Permitir("x@nitrous.test", ip); !ok {
			t.Fatalf("o par de %s não deveria estar bloqueado (tentativa %d)", ip, i+1)
		}
		p.ErroDeSenha("x@nitrous.test")
	}
	retry, ok := p.Permitir("x@nitrous.test", "192.0.2.1:1")
	if ok || retry != 15*time.Minute {
		t.Fatalf("40 erros de IPs diferentes deveriam travar a conta por toda a janela, ok=%v retry=%v", ok, retry)
	}
}

func TestLoginParSoSenhaErradaContaParaOTeto(t *testing.T) {
	p := NovoLoginPar(10, 15*time.Minute, 4)
	// quem só tenta (sem errar a senha) de muitos IPs gasta o par de cada um, mas não trava o e-mail inteiro
	for i := 0; i < 100; i++ {
		ip := "198.51.100." + string(rune('0'+i%10)) + string(rune('0'+i/10%10)) + string(rune('0'+i/100)) + ":1"
		if _, ok := p.Permitir("y@nitrous.test", ip); !ok {
			t.Fatalf("tentativa %d de IP novo bloqueada", i+1)
		}
	}
	if _, ok := p.Permitir("y@nitrous.test", "192.0.2.9:1"); !ok {
		t.Fatal("tentativas sem erro de senha não contam para o teto do e-mail inteiro")
	}
}

func TestLoginParRedefinicaoZeraOsDois(t *testing.T) {
	p := NovoLoginPar(3, 15*time.Minute, 2)
	for i := 0; i < 3; i++ {
		p.Permitir("z@nitrous.test", ipA)
		p.ErroDeSenha("z@nitrous.test")
		p.Permitir("z@nitrous.test", ipB)
		p.ErroDeSenha("z@nitrous.test")
	}
	if _, ok := p.Permitir("z@nitrous.test", ipA); ok {
		t.Fatal("o e-mail deveria estar travado pelo teto (6 erros)")
	}
	p.ZerarEmail("Z@nitrous.test")
	for _, ip := range []string{ipA, ipB} {
		if _, ok := p.Permitir("z@nitrous.test", ip); !ok {
			t.Fatalf("depois da redefinição o IP %s deveria entrar", ip)
		}
	}
}

func TestLoginParLibera(t *testing.T) {
	p := NovoLoginPar(2, 15*time.Minute, 2)
	agora := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	relogio(p, func() time.Time { return agora })
	p.Permitir("w@nitrous.test", ipA)
	p.Permitir("w@nitrous.test", ipA)
	if _, ok := p.Permitir("w@nitrous.test", ipA); ok {
		t.Fatal("a terceira tentativa do par deveria bloquear")
	}
	agora = agora.Add(16 * time.Minute)
	if _, ok := p.Permitir("w@nitrous.test", ipA); !ok {
		t.Fatal("passada a janela o par deve liberar")
	}
}

func TestLoginParIPv6AgrupaPeloPrefixo(t *testing.T) {
	p := NovoLoginPar(2, 15*time.Minute, 2)
	p.Permitir("v@nitrous.test", "[2001:db8:1:2::1]:1")
	p.Permitir("v@nitrous.test", "[2001:db8:1:2::ffff]:1")
	if _, ok := p.Permitir("v@nitrous.test", "[2001:db8:1:2::abcd]:1"); ok {
		t.Fatal("endereços do mesmo /64 dividem o mesmo par")
	}
}
