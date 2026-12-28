package fiscal

import (
	"context"
	"testing"
	"time"
)

func TestSimulado(t *testing.T) {
	var e Emissor = Simulado{}
	r, err := e.Autorizar(context.Background(), Nota{})
	if err != nil || !r.Autorizada() || !r.Simulado || r.Protocolo == "" {
		t.Fatal(r, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = e.StatusServico(ctx); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestSimuladoContingencia(t *testing.T) {
	e := Simulado{}
	n := Nota{Modelo: 65, TipoEmissao: 9, DataContingencia: time.Now(), JustificativaContingencia: "Falha de comunicação com SEFAZ"}
	d, err := e.PrepararOffline(context.Background(), n)
	if err != nil || !d.Simulado || len(d.XML) != 0 {
		t.Fatal(d, err)
	}
	n.DataContingencia = time.Time{}
	if _, err = e.PrepararOffline(context.Background(), n); err == nil {
		t.Fatal("aceitou contingência incompleta")
	}
	n = Nota{UF: "SP", Modelo: 55, TipoEmissao: 6, DataContingencia: time.Now(), JustificativaContingencia: "Falha de comunicação com SEFAZ"}
	r, err := e.Autorizar(context.Background(), n)
	if err != nil || !r.Simulado {
		t.Fatal(r, err)
	}
	n.TipoEmissao = 7
	if _, err = e.Autorizar(context.Background(), n); err == nil {
		t.Fatal("aceitou SVC incorreta")
	}
}
