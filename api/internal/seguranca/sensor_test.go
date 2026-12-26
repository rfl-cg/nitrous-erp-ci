package seguranca

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
)

func TestLembrancasDespejaAMaisAntigaSemEsvaziarTudo(t *testing.T) {
	l := novasLembrancas[int](3)
	for i := range 3 {
		l.obter(fmt.Sprint(i), func() int { return i })
	}
	l.obter("3", func() int { return 3 })
	if _, ok := l.m["0"]; ok || len(l.m) != 3 {
		t.Fatalf("a mais antiga deveria sair e as outras ficar: %v", l.m)
	}
	if _, ok := l.m["1"]; !ok {
		t.Fatal("as recentes devem ficar")
	}
	if v := l.obter("1", func() int { return 99 }); v != 1 {
		t.Fatal("chave existente não é recriada")
	}
}

func TestSensorMemoriaTemTeto(t *testing.T) {
	z := NovoSensor(nil)
	z.contasIP = novasLembrancas[map[string]struct{}](50)
	z.empresas = novasLembrancas[map[uuid.UUID]time.Time](50)
	for i := range 500 {
		ip := fmt.Sprintf("198.51.100.%d", i)
		z.lembrar(ip, fmt.Sprintf("a%d@nitrous.test", i))
		z.lembrarEmpresa(ip, uuid.New())
	}
	if len(z.contasIP.m) != 50 || len(z.empresas.m) != 50 {
		t.Fatalf("passou do teto: %d, %d", len(z.contasIP.m), len(z.empresas.m))
	}
	// o IP recente continua lembrado (o atacante não zera o mapa para fugir do sensor)
	if _, ok := z.contasIP.m["198.51.100.499"]; !ok {
		t.Fatal("o IP mais recente deveria continuar lembrado")
	}
	for _, l := range []interface{ Chaves() int }{z.falhaConta, z.falhaIP, z.negados, z.avisaConta, z.avisaIP, z.avisaBloq, z.avisaNeg} {
		if l.Chaves() != 0 {
			t.Fatal("começa vazio")
		}
	}
	if z.negados.Teto != TetoChaves || z.falhaConta.Teto != TetoChaves {
		t.Fatal("os contadores precisam do teto de chaves")
	}
}

func TestSensorContadoresComTetoDeChaves(t *testing.T) {
	z := NovoSensor(nil)
	z.falhaConta.Teto = 100
	for i := range 1000 {
		z.falhaConta.Permitir(fmt.Sprintf("atacante%d@nitrous.test", i))
	}
	if n := z.falhaConta.Chaves(); n > 100 {
		t.Fatalf("e-mails inventados encheram a memória: %d", n)
	}
}

// Fila cheia: o trabalho é descartado e o «já avisei nesta janela» é devolvido, para o alerta não se perder.
func TestSensorFilaCheiaSoltaOAviso(t *testing.T) {
	z := NovoSensor(nil)
	for range vagasSensor {
		z.vagas <- struct{}{}
	}
	ctx := authctx.WithIP(context.Background(), "198.51.100.7")
	for range FalhasPorIP {
		z.LoginFalhou(ctx, "alvo@nitrous.test")
	}
	if z.avisaConta.Restam("alvo@nitrous.test") != 1 {
		t.Fatal("o aviso descartado deveria ter sido solto para tentar de novo")
	}
	if z.avisaIP.Restam("198.51.100.7") != 1 {
		t.Fatal("idem para a rede")
	}
	// com vaga de novo, o próximo fato avisa
	for range vagasSensor {
		<-z.vagas
	}
	if _, primeira := z.avisaConta.Permitir("alvo@nitrous.test"); !primeira {
		t.Fatal("deveria poder avisar")
	}
}
