package plataforma

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/config"
)

// AVISO-78: o atraso é medido só pelas cópias agendadas; a feita antes de um deploy ou sob demanda não esconde a agenda parada.
func TestBackupAtrasadoSoContaCopiaAgendada(t *testing.T) {
	agora := time.Date(2030, 3, 20, 12, 0, 0, 0, time.UTC)
	const agendada, deploy, manual = "nitrous-", "nitrous-deploy-", "nitrous-manual-"
	type copia struct {
		prefixo string
		horas   int
	}
	for _, c := range []struct {
		nome   string
		copias []copia
		quer   string
	}{
		{"agendada parada e deploy recente", []copia{{agendada, 50}, {deploy, 2}}, tituloBackupAtrasado},
		{"agendada parada e sob demanda recente", []copia{{agendada, 50}, {manual, 1}}, tituloBackupAtrasado},
		{"agendada em dia", []copia{{agendada, 2}, {deploy, 50}}, ""},
		{"instalação nova, só a cópia do deploy", []copia{{deploy, 2}}, ""},
		{"nunca houve agendada e há cópias antigas", []copia{{deploy, 40}, {manual, 1}}, tituloBackupAtrasado},
		{"pasta vazia", nil, tituloSemBackup},
	} {
		dir := t.TempDir()
		for i, cp := range c.copias {
			p := filepath.Join(dir, cp.prefixo+"2030010"+string(rune('1'+i))+"-000000.dump")
			em := agora.Add(-time.Duration(cp.horas) * time.Hour)
			if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(p, em, em); err != nil {
				t.Fatal(err)
			}
		}
		s := &Service{cfg: config.Console{BackupDir: dir}, Now: func() time.Time { return agora }}
		var got []string
		for _, a := range s.alertasBanco(Banco{Backup: s.backups()}) {
			if a.Titulo == tituloSemBackup || a.Titulo == tituloBackupAtrasado {
				got = append(got, a.Titulo)
			}
		}
		if strings.Join(got, ",") != c.quer {
			t.Errorf("%s: %q, quer %q", c.nome, got, c.quer)
		}
	}
}
