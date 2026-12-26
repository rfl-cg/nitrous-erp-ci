package plataforma

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/config"
)

func escrever(t *testing.T, dir, nome, conteudo string) {
	t.Helper()
	p := filepath.Join(dir, nome)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(conteudo), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestColetorLeOProcDoHost(t *testing.T) {
	dir := t.TempDir()
	escrever(t, dir, "stat", "cpu  1000 0 500 8000 500 0 0 0 0 0\ncpu0 500 0 250 4000 250 0 0 0 0 0\ncpu1 500 0 250 4000 250 0 0 0 0 0\n")
	escrever(t, dir, "meminfo", "MemTotal:        8000000 kB\nMemAvailable:    2000000 kB\n")
	escrever(t, dir, "loadavg", "1.24 0.90 0.80 1/200 123\n")
	escrever(t, dir, "uptime", "3600.50 7000.00\n")
	escrever(t, dir, "net/dev", "Inter-|   Receive |  Transmit\n face |bytes packets errs drop fifo frame compressed multicast|bytes packets errs drop fifo colls carrier compressed\n    lo: 999 1 0 0 0 0 0 0 999 1 0 0 0 0 0 0\n  eth0: 1000 1 0 0 0 0 0 0 2000 1 0 0 0 0 0 0\n")
	c := &coletor{cfg: config.Console{ProcDir: dir, DiscoPath: "/"}}
	c.prevCPU, c.prevCPUOk = [2]uint64{8000, 6000}, true // leitura anterior: 2000 de trabalho a mais abaixo
	t0 := time.Now()
	a := c.Coletar(context.Background(), t0)
	if !a.Disponivel || a.Nucleos != 2 || a.Load1 != 1.24 || a.UptimeSeg != 3600 {
		t.Fatalf("amostra: %+v", a)
	}
	if a.MemTotal != 8000000*1024 || a.MemUsada != 6000000*1024 || int(a.MemPct()) != 75 {
		t.Fatalf("memória: %+v", a)
	}
	// total agora 10000 (antes 8000) e ocioso 8500 (antes 6000): 2000 no total, 2500 ociosos -> o ocioso passou do total, mas nunca negativo
	if a.CPUPct < 0 || a.CPUPct > 100 {
		t.Fatalf("cpu: %v", a.CPUPct)
	}
	// segunda leitura: a rede vira bits por segundo
	escrever(t, dir, "net/dev", "Inter-|   Receive |  Transmit\n face |bytes\n  eth0: 2000 1 0 0 0 0 0 0 4000 1 0 0 0 0 0 0\n")
	b := c.Coletar(context.Background(), t0.Add(time.Second))
	if b.RedeRxBps != 8000 || b.RedeTxBps != 16000 {
		t.Fatalf("rede: rx=%d tx=%d", b.RedeRxBps, b.RedeTxBps)
	}
	// sem /proc montado: indisponível, sem erro
	vazio := &coletor{cfg: config.Console{}}
	if vazio.Coletar(context.Background(), time.Now()).Disponivel {
		t.Fatal("sem ProcDir a VPS é indisponível")
	}
}

func TestMedidorPercentisEJanela(t *testing.T) {
	m := NovoMedidor()
	for i := 1; i <= 100; i++ {
		st := 200
		if i%50 == 0 {
			st = 500
		}
		m.registrar("GET /v1/x", st, time.Duration(i)*time.Millisecond, false)
	}
	m.registrar("GET /v1/x", 499, time.Millisecond, false) // o cliente desistiu: não é erro do servidor
	a := m.Fechar()
	if a.Reqs != 101 || a.Erros5xx != 2 || a.P50 < 45 || a.P50 > 55 || a.P95 < 90 {
		t.Fatalf("janela: %+v", a)
	}
	if n := m.Agora().Reqs; n != 0 {
		t.Fatalf("a janela nova começa vazia: %d", n)
	}
	r := m.RotasLentas(5)
	if len(r) != 1 || r[0].Rota != "GET /v1/x" || r[0].Erros != 2 {
		t.Fatalf("rotas: %+v", r)
	}
}

func TestSentryEDockerComServidoresFalsos(t *testing.T) {
	var chamadasSentry int
	sentry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chamadasSentry++
		if r.Header.Get("Authorization") != "Bearer tok" || !strings.Contains(r.URL.Path, "/projects/org/proj/issues/") {
			w.WriteHeader(403)
			return
		}
		w.Write([]byte(`[{"shortId":"NITROUS-1","title":"pq: deadlock","culprit":"POST /v1/x","count":"17","userCount":3,"lastSeen":"2026-11-30T10:00:00Z","permalink":"https://sentry.test/1"}]`))
	}))
	defer sentry.Close()
	var caminhosDocker []string
	docker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		caminhosDocker = append(caminhosDocker, r.Method+" "+r.URL.Path)
		w.Write([]byte(`[{"Id":"a","Names":["/nitrous-api"],"Image":"ghcr.io/x/nitrous:abc123","State":"running","Status":"Up 5 hours (healthy)","Created":1700000000},
		{"Id":"b","Names":["/evolution"],"Image":"evo:2.3.1","State":"exited","Status":"Exited (1) 2 hours ago","Created":1700000000}]`))
	}))
	defer docker.Close()

	s := &Service{cfg: config.Console{SentryToken: "tok", SentryOrg: "org", SentryProj: "proj", SentryURL: sentry.URL, DockerURL: docker.URL}, Now: time.Now, httpCli: http.DefaultClient}
	st := s.sentryProblemas(context.Background())
	if !st.Configurado || !st.Disponivel || len(st.Problemas) != 1 || st.Problemas[0].Codigo != "NITROUS-1" || st.Problemas[0].Eventos != 17 {
		t.Fatalf("sentry: %+v", st)
	}
	s.sentryProblemas(context.Background())
	if chamadasSentry != 1 {
		t.Fatalf("o resultado fica em cache por 5 minutos, mas houve %d chamadas", chamadasSentry)
	}
	lista, ok := s.conteineres(context.Background())
	if !ok || len(lista) != 2 || lista[0].Nome != "evolution" || lista[0].Saudavel != "critico" || lista[1].Versao != "abc123" || lista[1].Saudavel != "ok" {
		t.Fatalf("contêineres: %+v", lista)
	}
	// o console só lista (GET /containers/json); nunca inspeciona, nem chama outra rota do Docker
	for _, c := range caminhosDocker {
		if c != "GET /containers/json" {
			t.Fatalf("chamada proibida ao Docker: %s", c)
		}
	}
	if len(caminhosDocker) == 0 {
		t.Fatal("a lista de contêineres não chamou o Docker")
	}
	// sem configuração, tudo degrada para «não configurado» sem tocar a rede
	vazio := &Service{Now: time.Now, httpCli: http.DefaultClient}
	if e := vazio.sentryProblemas(context.Background()); e.Configurado || len(e.Problemas) != 0 {
		t.Fatalf("sentry sem token: %+v", e)
	}
	if l, ok := vazio.conteineres(context.Background()); ok || len(l) != 0 {
		t.Fatal("docker sem URL")
	}
}

// ROB-13: sem leitura anterior o coletor espera 250 ms; com o contexto cancelado (desligamento) não espera.
func TestColetorNaoEsperaComContextoCancelado(t *testing.T) {
	dir := t.TempDir()
	escrever(t, dir, "stat", "cpu  1000 0 500 8000 500 0 0 0 0 0\ncpu0 500 0 250 4000 250 0 0 0 0 0\n")
	escrever(t, dir, "meminfo", "MemTotal:        8000000 kB\nMemAvailable:    2000000 kB\n")
	escrever(t, dir, "loadavg", "1.24 0.90 0.80 1/200 123\n")
	escrever(t, dir, "uptime", "3600.50 7000.00\n")
	escrever(t, dir, "net/dev", "Inter-|\n face |\n  eth0: 1000 1 0 0 0 0 0 0 2000 1 0 0 0 0 0 0\n")
	c := &coletor{cfg: config.Console{ProcDir: dir, DiscoPath: "/"}}
	ctx, cancelar := context.WithCancel(context.Background())
	cancelar()
	ini := time.Now()
	a := c.Coletar(ctx, time.Now())
	if d := time.Since(ini); d >= 200*time.Millisecond {
		t.Fatalf("esperou %v com o contexto cancelado", d)
	}
	if !a.Disponivel {
		t.Fatalf("a amostra continua válida: %+v", a)
	}
}
