package plataforma

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"nitrous/api/internal/platform/config"
)

func TestColetorMedeCadaNucleo(t *testing.T) {
	dir := t.TempDir()
	stat := func(geral, n0, n1, n2, n3 string) {
		escrever(t, dir, "stat", "cpu  "+geral+"\ncpu0 "+n0+"\ncpu1 "+n1+"\ncpu2 "+n2+"\ncpu3 "+n3+"\n")
	}
	escrever(t, dir, "meminfo", "MemTotal: 1000 kB\nMemAvailable: 500 kB\n")
	stat("4000 0 0 4000 0 0 0 0", "1000 0 0 1000 0 0 0 0", "1000 0 0 1000 0 0 0 0", "1000 0 0 1000 0 0 0 0", "1000 0 0 1000 0 0 0 0")
	c := &coletor{cfg: config.Console{ProcDir: dir, DiscoPath: "/"}}
	ctx, cancelar := context.WithCancel(context.Background())
	cancelar() // sem a segunda leitura da primeira coleta
	c.Coletar(ctx, time.Now())
	// cada núcleo andou 100: 100%, 75%, 25% e 0% de trabalho
	stat("4200 0 0 4200 0 0 0 0", "1100 0 0 1000 0 0 0 0", "1075 0 0 1025 0 0 0 0", "1025 0 0 1075 0 0 0 0", "1000 0 0 1100 0 0 0 0")
	a := c.Coletar(context.Background(), time.Now())
	if a.Nucleos != 4 || len(a.NucleosPct) != 4 {
		t.Fatalf("núcleos: %+v", a)
	}
	for i, quero := range []float64{100, 75, 25, 0} {
		if a.NucleosPct[i] != quero {
			t.Fatalf("núcleo %d: %v, quero %v", i+1, a.NucleosPct[i], quero)
		}
	}
	// leitura logo em seguida: repete o resultado em vez de mostrar 0%
	if r := c.Coletar(context.Background(), time.Now()); r.CPUPct != a.CPUPct || len(r.NucleosPct) != 4 || r.NucleosPct[0] != 100 {
		t.Fatalf("leitura em seguida: %+v", r)
	}
	// sem /proc: lista vazia, nunca zeros inventados
	if v := (&coletor{}).Coletar(context.Background(), time.Now()); v.Disponivel || v.NucleosPct == nil || len(v.NucleosPct) != 0 {
		t.Fatalf("sem ProcDir: %+v", v)
	}
}

func TestPrevisaoDeDisco(t *testing.T) {
	ini := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	serie := func(horas int, de, porDia float64) []pontoDisco {
		var p []pontoDisco
		for h := 0; h <= horas; h++ {
			p = append(p, pontoDisco{ini.Add(time.Duration(h) * time.Hour), de + porDia*float64(h)/24})
		}
		return p
	}
	if d := preverDisco(serie(10*24, 60, 1)); d == nil || *d != 20 { // hoje em 70%, 1 ponto por dia
		t.Fatalf("crescendo: %v", d)
	}
	for nome, p := range map[string][]pontoDisco{
		"sem medidas":         nil,
		"menos de 7 dias":     serie(6*24, 60, 1),
		"duas medidas soltas": {{ini, 50}, {ini.Add(20 * 24 * time.Hour), 60}},
		"estável":             serie(10*24, 60, 0),
		"diminuindo":          serie(10*24, 60, -1),
		"já passou de 90%":    serie(10*24, 85, 1),
		"crescimento ínfimo":  serie(10*24, 60, 0.001),
	} {
		if d := preverDisco(p); d != nil {
			t.Fatalf("%s: não devia prever, veio %d", nome, *d)
		}
	}
}

func TestMedirPasta(t *testing.T) {
	dir := t.TempDir()
	escrever(t, dir, "a.txt", "12345")
	escrever(t, dir, "sub/b.txt", "1234567890")
	if m := medirPasta(dir, 100, time.Minute); !m.ok || m.parcial || m.bytes != 15 {
		t.Fatalf("pasta: %+v", m)
	}
	if m := medirPasta(dir, 2, time.Minute); !m.ok || !m.parcial {
		t.Fatalf("no limite a contagem é parcial: %+v", m)
	}
	if m := medirPasta(filepath.Join(dir, "nao-existe"), 100, time.Minute); m.ok {
		t.Fatalf("pasta ausente: %+v", m)
	}
	var c cachePasta
	agora := time.Now()
	c.medir(context.Background(), dir, agora)
	escrever(t, dir, "c.txt", "123")
	if m := c.medir(context.Background(), dir, agora.Add(time.Hour)); m.bytes != 15 {
		t.Fatalf("vale a contagem do dia: %+v", m)
	}
	if m := c.medir(context.Background(), dir, agora.Add(25*time.Hour)); m.bytes != 18 {
		t.Fatalf("depois de 24 h conta de novo: %+v", m)
	}
}

func TestTempoNoEstadoDoDocker(t *testing.T) {
	for entrada, quero := range map[string]string{
		"Up 5 hours (healthy)":          "há 5 horas",
		"Up 1 second":                   "há 1 segundo",
		"Exited (1) 2 months ago":       "há 2 meses",
		"Up About an hour":              "há cerca de 1 hora",
		"Up About a minute":             "há cerca de 1 minuto",
		"Up Less than a second":         "há menos de 1 segundo",
		"Restarting (1) 3 days ago":     "há 3 dias",
		"Created":                       "",
		"Up 99999999999999999999 hours": "",
	} {
		if v := tempoNoEstado(entrada); v != quero {
			t.Fatalf("%q: %q, quero %q", entrada, v, quero)
		}
	}
}
