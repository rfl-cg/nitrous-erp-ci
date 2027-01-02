package app_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"nitrous/api/internal/platform/config"
)

// CD-27: períodos, pico, previsão de disco e espaço ocupado. As medidas são gravadas direto na tabela, em relação a agora.
func TestPlataformaServidorEmDetalhe(t *testing.T) {
	backups := t.TempDir()
	if err := os.WriteFile(filepath.Join(backups, "nitrous-exemplo.dump"), make([]byte, 2048), 0o600); err != nil {
		t.Fatal(err)
	}
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		c.Console.BackupDir = backups
		c.UploadDir = t.TempDir()
	})
	ctx := context.Background()
	execSys(t, h, `TRUNCATE plataforma_auditoria, plataforma_sessoes, plataforma_metricas`)
	dono := donoComDuasEtapas(t, h)
	// 20 dias de linhas de hora com o disco subindo 1 ponto por dia, até 60%; uma medida de minuto com o pico de 87% há 3 dias
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO plataforma_metricas (resolucao, coletado_em, cpu_pct, mem_total, mem_usada, disco_total, disco_usado, load1)
		SELECT 'hora', date_trunc('hour', now()) - make_interval(hours => h), 10, 100, 50, 24000, (14400 - h * 10), 1 FROM generate_series(1, 480) h`); err != nil {
		t.Fatal(err)
	}
	execSys(t, h, `INSERT INTO plataforma_metricas (resolucao, coletado_em, cpu_pct, mem_total, mem_usada, load1) VALUES
		('min', now() - interval '3 days', 87, 100, 40, 1), ('min', now() - interval '1 hour', 30, 100, 40, 1)`)

	type resposta struct {
		Periodo   string
		Historico []struct{ CpuPct float64 }
		Pico      *struct {
			Pct     float64
			PorHora bool `json:"por_hora"`
		} `json:"pico_cpu"`
		Dias   *int `json:"disco_90_em_dias"`
		Espaco []struct {
			Chave, Estado, Variavel string
			Bytes                   *int64
		}
		Docker bool `json:"conteineres_configurado"`
	}
	ler := func(periodo string) (v resposta) {
		t.Helper()
		r := dono.do("GET", "/v1/plataforma/vps"+periodo, nil)
		expect(t, r, 200)
		r.JSON(&v)
		return v
	}
	dia := ler("")
	if dia.Periodo != "24h" || dia.Pico == nil || dia.Pico.Pct != 30 || dia.Pico.PorHora || len(dia.Historico) != 1 || dia.Docker {
		t.Fatalf("24h: %+v", dia)
	}
	semana := ler("?periodo=7d")
	if semana.Pico == nil || semana.Pico.Pct != 87 || len(semana.Historico) < 160 {
		t.Fatalf("7d: pico %+v, %d pontos", semana.Pico, len(semana.Historico))
	}
	trimestre := ler("?periodo=90d")
	if trimestre.Pico == nil || trimestre.Pico.Pct != 10 || !trimestre.Pico.PorHora || len(trimestre.Historico) < 20 || len(trimestre.Historico) > 22 {
		t.Fatalf("90d: pico %+v, %d pontos", trimestre.Pico, len(trimestre.Historico))
	}
	if dia.Dias == nil || *dia.Dias < 30 || *dia.Dias > 31 {
		t.Fatalf("previsão: %v", dia.Dias)
	}
	estados := map[string]string{}
	for _, e := range dia.Espaco {
		estados[e.Chave] = e.Estado + " " + e.Variavel
		if (e.Chave == "banco" && (e.Bytes == nil || *e.Bytes <= 0)) || (e.Chave == "backups" && (e.Bytes == nil || *e.Bytes != 2048)) {
			t.Fatalf("espaço %s: %+v", e.Chave, e)
		}
	}
	if estados["arquivos"] != "medido " || estados["backups"] != "medido " || estados["demais"] != "nao_configurado NITROUS_CONSOLE_PROC_DIR" {
		t.Fatalf("estados: %v", estados)
	}
	expect(t, dono.do("GET", "/v1/plataforma/vps?periodo=1a", nil), 422)
}
