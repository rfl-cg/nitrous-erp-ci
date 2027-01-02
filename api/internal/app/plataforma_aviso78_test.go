package app_test

import (
	"context"
	"testing"
	"time"

	"nitrous/api/internal/canais"
	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/fake"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/jobs"
)

func novasAnunciadas() *anunciadas {
	return &anunciadas{vistas: map[string]bool{}, feitas: map[string]bool{}, dados: map[string]jobs.Rotina{}, sinal: make(chan struct{}, 1)}
}

// ALE-71C: a fila de marketing, os canais de venda, o Telegram e o despacho de eventos também são cobrados, e a rotina que
// nunca executa vira alerta com o nome dela.
func TestLacosPropriosSaoCobrados(t *testing.T) {
	tg, _ := novoTelegram(t, "ok")
	c := novoCenarioAlertas(t)
	a := novasAnunciadas()
	ctx, cancelar := context.WithCancel(jobs.ComAcompanhamento(context.Background(), a))
	var fins []<-chan struct{}
	defer func() {
		cancelar()
		for _, f := range fins {
			<-f
		}
	}()
	fins = append(fins, c.h.app.Marketing.Iniciar(ctx), c.h.app.Canais.Iniciar(ctx), c.h.app.Eventos.Iniciar(ctx), tg.app.Telegram.Iniciar(ctx))

	nomes := map[string]string{
		"marketing: fila":                 "Envio das campanhas de marketing",
		"canais: rodada":                  "Canais de venda",
		"eventos: despacho":               "Despacho de eventos",
		"eventos: varredura por tempo":    "Conferência de prazos e vencimentos",
		"telegram: webhook da plataforma": "Registro do endereço do Telegram",
	}
	var todas []string
	for r := range nomes {
		todas = append(todas, r)
	}
	a.esperar(t, todas, []string{"canais: rodada", "eventos: despacho", "telegram: webhook da plataforma"})

	// nenhuma rodada chega ao console: depois do prazo, cada uma alerta pelo nome
	a.mu.Lock()
	rotinas := []jobs.Rotina{}
	for r := range nomes {
		rotinas = append(rotinas, a.dados[r])
	}
	a.mu.Unlock()
	for _, r := range rotinas {
		c.programar(c.agora, r)
	}
	c.rodar(t, c.agora.Add(3*time.Hour))
	for _, nome := range nomes {
		if _, aberto, _ := c.episodio(t, "tarefa|"+nome); !aberto {
			t.Errorf("rotina que nunca executou sem alerta: %s", nome)
		}
	}
}

// Sem o bot da plataforma não há o que registrar: a rotina não é anunciada e não gera «Tarefa não executada».
func TestTelegramSemBotNaoECobrado(t *testing.T) {
	h := setup(t)
	a := novasAnunciadas()
	ctx, cancelar := context.WithCancel(jobs.ComAcompanhamento(context.Background(), a))
	fim := h.app.Telegram.Iniciar(ctx)
	cancelar()
	<-fim
	if len(a.faltam([]string{"telegram: webhook da plataforma"})) != 1 {
		t.Fatal("sem bot configurado, a rotina não é cobrada")
	}
}

// A rodada que falha conta como execução (a falha tem o próprio registro): o alerta é só da rotina que parou.
func TestLacoComFalhaContaComoExecucao(t *testing.T) {
	setup(t)
	urls := dbtest.Ambiente()
	d, err := db.Open(context.Background(), urls.App, urls.Sys)
	if err != nil {
		t.Fatal(err)
	}
	d.Close() // toda consulta passa a falhar
	a := novasAnunciadas()
	ctx, cancelar := context.WithCancel(jobs.ComAcompanhamento(context.Background(), a))
	c := canais.New(d, nil, canais.Config{Intervalo: time.Millisecond})
	e := eventos.NovoDespachante(d, eventos.Config{Intervalo: time.Millisecond})
	fc, fe := c.Iniciar(ctx), e.Iniciar(ctx)
	defer func() { cancelar(); <-fc; <-fe }()
	querem := []string{"canais: rodada", "eventos: despacho"}
	a.esperar(t, querem, querem)
}

// canalComDemora faz cada consulta de pedido passar pelo gancho do teste antes de ir ao canal falso.
type canalComDemora struct {
	conector.Conector
	antes func()
}

func (c canalComDemora) ObterPedido(ctx context.Context, cr conector.Credencial, id string) (conector.PedidoCanal, error) {
	c.antes()
	return c.Conector.ObterPedido(ctx, cr, id)
}

// AVISO-78: uma rodada longa dos canais que avança (canal lento e muita coisa na fila) não é «Tarefa não executada»; a que fica
// parada em uma chamada continua alertando.
func TestRodadaLongaDosCanaisNaoAlertaEParadaAlerta(t *testing.T) {
	c := novoCenarioAlertas(t)
	x := novoCenarioCanais(t, c.h, "Canal lento")
	svc := c.h.app.Plataforma
	relogio, demora, chamadas := c.agora, time.Duration(0), 0
	var alertouEm []int
	x.h.app.Canais.Registrar(canalComDemora{Conector: fake.NovoConector(x.mundo.Servidor, nil), antes: func() {
		chamadas++
		relogio = relogio.Add(demora)
		svc.ResetarPassoAlertas()
		if err := svc.Avisar(context.Background()); err != nil {
			t.Error(err)
		}
		if _, aberto, _ := c.episodio(t, "tarefa|Canais de venda"); aberto {
			alertouEm = append(alertouEm, chamadas)
		}
	}})
	x.conectar(t, "v1", "PJ")
	svc.Now = func() time.Time { return relogio }
	defer func() { svc.Now = time.Now }()
	rotina := jobs.Rotina{Rotulo: "canais: rodada", Intervalo: 2 * time.Second}
	ctx := jobs.ComAcompanhamento(context.Background(), svc)
	jobs.Anunciar(ctx, rotina)
	rodada := func(pedidos ...string) {
		t.Helper()
		for _, p := range pedidos {
			if s := x.aviso(t, "v1", "pedidos", p, "aviso-"+p); s != 200 {
				t.Fatalf("aviso recusado: %d", s)
			}
		}
		if err := jobs.Acompanhada(ctx, rotina, func(ctx context.Context) error {
			_, err := c.h.app.Canais.Rodada(ctx)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}

	demora = 7 * time.Minute // cada chamada demora, mas a rodada segue: 28 minutos ao todo
	rodada("P1", "P2", "P3", "P4")
	if chamadas < 4 {
		t.Fatalf("a rodada deveria consultar os quatro pedidos: %d", chamadas)
	}
	if len(alertouEm) > 0 {
		t.Fatalf("rodada em andamento alertou nas chamadas %v", alertouEm)
	}

	demora = 25 * time.Minute // uma chamada parada além do prazo, sem nenhum sinal
	rodada("P5")
	if len(alertouEm) == 0 {
		t.Fatal("a rodada parada deveria alertar")
	}
}
