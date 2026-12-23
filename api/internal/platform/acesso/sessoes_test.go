package acesso

import (
	"testing"

	"github.com/google/uuid"
)

func TestAcessoPERM20Decisao(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	abertas := []SessaoAberta{{Familia: a}, {Familia: b, MesmoAparelho: true}, {Familia: c}}

	if d := DecidirEntrada(PoliticaSessao{}, false, false, abertas); d.Recusar || d.Restrita || len(d.Encerrar) != 0 {
		t.Fatalf("sem regra nada muda: %+v", d)
	}
	// cabe: nada sai
	if d := DecidirEntrada(PoliticaSessao{Max: 4}, false, false, abertas); len(d.Encerrar) != 0 {
		t.Fatalf("dentro do limite: %+v", d)
	}
	// a do mesmo aparelho sai primeiro, mesmo sem ser a mais parada e mesmo com «recusar»
	if d := DecidirEntrada(PoliticaSessao{Max: 3, Recusar: true}, false, false, abertas); d.Recusar || len(d.Encerrar) != 1 || d.Encerrar[0] != b {
		t.Fatalf("mesmo aparelho: %+v", d)
	}
	// depois vão as mais paradas
	if d := DecidirEntrada(PoliticaSessao{Max: 2}, false, false, abertas); len(d.Encerrar) != 2 || d.Encerrar[0] != b || d.Encerrar[1] != a {
		t.Fatalf("mais parada: %+v", d)
	}
	if d := DecidirEntrada(PoliticaSessao{Max: 2, Recusar: true}, false, false, abertas); !d.Recusar || len(d.Encerrar) != 0 {
		t.Fatalf("recusa: %+v", d)
	}
	// o dono nunca é recusado nem restrito
	d := DecidirEntrada(PoliticaSessao{Max: 1, Recusar: true, ExigeConfiavel: true}, true, false, abertas)
	if d.Recusar || d.Restrita || len(d.Encerrar) != 3 {
		t.Fatalf("dono: %+v", d)
	}
	if d := DecidirEntrada(PoliticaSessao{ExigeConfiavel: true}, false, false, nil); !d.Restrita {
		t.Fatalf("aparelho novo: %+v", d)
	}
	if d := DecidirEntrada(PoliticaSessao{ExigeConfiavel: true}, false, true, nil); d.Restrita {
		t.Fatalf("aparelho confiável: %+v", d)
	}

	p := CombinarSessoes([]PoliticaSessao{{Max: 3}, {Max: 2}, {Max: 2, Recusar: true}, {ExigeConfiavel: true, ConfiarCom2FA: true}})
	if p != (PoliticaSessao{Max: 2, Recusar: true, ExigeConfiavel: true, ConfiarCom2FA: true}) {
		t.Fatalf("combinação: %+v", p)
	}
	if p := CombinarSessoes([]PoliticaSessao{{ExigeConfiavel: true, ConfiarCom2FA: true}, {ExigeConfiavel: true}}); p.ConfiarCom2FA {
		t.Fatalf("um grupo sem confirmação pela pessoa vence: %+v", p)
	}
	if ModoSessoes(nil) != ModoCompat || ModoSessoes(map[string]string{"*": "ativo"}) != ModoAtivo || ModoSessoes(map[string]string{"config": "sombra", "*": "ativo"}) != ModoSombra {
		t.Fatal("modo das regras de sessão")
	}
}
