package app_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db/dbtest"
)

// CD-29: pedido de backup e de teste de restauração (o script do servidor é imitado pela pasta do teste), índices sem uso,
// consultas bloqueadas e crescimento por empresa.

func setupBanco(t *testing.T, pasta string) (*harness, *client) {
	t.Helper()
	h := setupCfg(t, func(c *config.Config) { consoleCfg(c); c.Console.PedidosDir = pasta })
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_auditoria, plataforma_sessoes, plataforma_metricas, plataforma_empresa_tamanho`); err != nil {
		t.Fatal(err)
	}
	return h, donoComDuasEtapas(t, h)
}

func gravarRetorno(t *testing.T, pasta, nome string, em time.Time, ok bool) {
	t.Helper()
	b, err := json.Marshal(map[string]any{"em": em.UTC().Format(time.RFC3339), "ok": ok, "duracao_segundos": 90})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pasta, "retorno", nome+".json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func pastaDePedidos(t *testing.T) string {
	t.Helper()
	p := t.TempDir()
	for _, d := range []string{"pedidos", "retorno"} {
		if err := os.Mkdir(filepath.Join(p, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestBancoPedidoDeBackupUmaVezSoComARotinaInstalada(t *testing.T) {
	pasta := pastaDePedidos(t)
	h, dono := setupBanco(t, pasta)
	outro, _ := h.empresa("Empresa Comum Banco")
	corpo := map[string]any{"tipo": "backup", "motivo": "antes de uma mudança grande"}
	arquivo := filepath.Join(pasta, "pedidos", "backup.json")
	semPedido := func(momento string) {
		t.Helper()
		if _, err := os.Stat(arquivo); !os.IsNotExist(err) {
			t.Fatalf("%s: não podia haver pedido (%v)", momento, err)
		}
	}

	expect(t, outro.do("POST", "/v1/plataforma/banco/pedidos", corpo), 404)
	expect(t, outro.do("GET", "/v1/plataforma/banco", nil), 404)

	// sem o sinal do script: recusa e não grava nada
	r := dono.do("POST", "/v1/plataforma/banco/pedidos", corpo)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "rotina-nao-instalada") {
		t.Fatalf("%s", r.Body)
	}
	semPedido("sem rotina")

	agora := h.app.Plataforma.Now()
	gravarRetorno(t, pasta, "rotina", agora.Add(-6*time.Minute), true)
	expect(t, dono.do("POST", "/v1/plataforma/banco/pedidos", corpo), 409)
	semPedido("sinal velho")

	gravarRetorno(t, pasta, "rotina", agora, true)
	expect(t, dono.do("POST", "/v1/plataforma/banco/pedidos", map[string]any{"tipo": "backup", "motivo": "curto"}), 422)
	semPedido("motivo curto")

	var b plataforma.Banco
	dono.do("GET", "/v1/plataforma/banco", nil).JSON(&b)
	if !b.Rotina.Instalada || len(b.Rotina.Pedidos) != 2 || b.Rotina.Pedidos[0].Situacao != "nenhum" {
		t.Fatalf("rotina: %+v", b.Rotina)
	}

	var rot plataforma.RotinaConsole
	r = dono.do("POST", "/v1/plataforma/banco/pedidos", corpo)
	expect(t, r, 202)
	r.JSON(&rot)
	if rot.Pedidos[0].Situacao != "aguardando" {
		t.Fatalf("pedido: %+v", rot.Pedidos[0])
	}
	// uma vez só, aguardando ou em execução
	expect(t, dono.do("POST", "/v1/plataforma/banco/pedidos", corpo), 409)
	gravarRetorno(t, pasta, "andamento-backup", agora, false)
	if err := os.Remove(arquivo); err != nil {
		t.Fatal(err)
	}
	expect(t, dono.do("POST", "/v1/plataforma/banco/pedidos", corpo), 409)
	semPedido("em execução")
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'banco.pedir_backup'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("auditoria: %d %v", n, err)
	}

	// o script termina: o resultado aparece e um novo pedido volta a valer
	if err := os.Remove(filepath.Join(pasta, "retorno", "andamento-backup.json")); err != nil {
		t.Fatal(err)
	}
	gravarRetorno(t, pasta, "resultado-backup", agora.Add(-31*time.Minute), true)
	dono.do("GET", "/v1/plataforma/banco", nil).JSON(&b)
	if p := b.Rotina.Pedidos[0]; p.Situacao != "nenhum" || p.UltimoEm == nil || !p.UltimoOk || p.UltimaDurMin != 90 {
		t.Fatalf("resultado: %+v", p)
	}
	expect(t, dono.do("POST", "/v1/plataforma/banco/pedidos", corpo), 202)
}

func TestBancoSemPastaDePedidosNaoAceita(t *testing.T) {
	_, dono := setupBanco(t, "")
	expect(t, dono.do("POST", "/v1/plataforma/banco/pedidos", map[string]any{"tipo": "restauracao", "motivo": "conferência mensal"}), 409)
	var b plataforma.Banco
	dono.do("GET", "/v1/plataforma/banco", nil).JSON(&b)
	if b.Rotina.Instalada || b.CopiaGitHub.Configurado {
		t.Fatalf("%+v %+v", b.Rotina, b.CopiaGitHub)
	}
}

func TestBancoCrescimentoIndicesEBloqueios(t *testing.T) {
	h, dono := setupBanco(t, "")
	h.empresa("Empresa Que Cresce")
	ctx := context.Background()
	s := h.app.Plataforma
	if err := s.FotografarTamanhos(ctx); err != nil {
		t.Fatal(err)
	}
	var linhas int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM plataforma_empresa_tamanho`).Scan(&linhas); err != nil || linhas == 0 {
		t.Fatalf("medição: %d %v", linhas, err)
	}
	if err := s.FotografarTamanhos(ctx); err != nil { // uma por dia
		t.Fatal(err)
	}
	var depois int
	if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM plataforma_empresa_tamanho`).Scan(&depois); err != nil || depois != linhas {
		t.Fatalf("repetiu a medição do dia: %d %d %v", linhas, depois, err)
	}
	// a medição de ontem, menor, vira a base do crescimento
	if _, err := h.db.Sys.Exec(ctx, `UPDATE plataforma_empresa_tamanho SET dia = dia - 1, bytes = 0`); err != nil {
		t.Fatal(err)
	}

	// um bloqueio de verdade: uma transação segura a linha e outra espera
	if _, err := h.db.Sys.Exec(ctx, `CREATE TABLE IF NOT EXISTS console_trava_teste (id int PRIMARY KEY, n int); INSERT INTO console_trava_teste VALUES (1, 0) ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = h.db.Sys.Exec(ctx, `DROP TABLE IF EXISTS console_trava_teste`) })
	segura, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = segura.Rollback(ctx) }()
	if _, err := segura.Exec(ctx, `UPDATE console_trava_teste SET n = 1 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	espera := make(chan error, 1)
	go func() {
		_, err := h.db.Sys.Exec(ctx, `UPDATE console_trava_teste SET n = 2 WHERE id = 1 /* segredo-digitado */`)
		espera <- err
	}()
	dbtest.Esperar(t, func() bool {
		var n int
		_ = h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM app_console_consultas_travadas(10)`).Scan(&n)
		return n > 0
	}, 10*time.Second, func() string { return "o bloqueio não apareceu" })

	r := dono.do("GET", "/v1/plataforma/banco", nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), "segredo-digitado") {
		t.Fatal("o texto da consulta bloqueada não pode sair do banco")
	}
	var b plataforma.Banco
	r.JSON(&b)
	if len(b.Bloqueadas) != 1 || b.Bloqueadas[0].Operacao != "UPDATE" || b.Bloqueadas[0].BloqueadaPor != 1 {
		t.Fatalf("bloqueadas: %+v", b.Bloqueadas)
	}
	if len(b.IndicesSemUso) > 10 {
		t.Fatalf("índices: %d", len(b.IndicesSemUso))
	}
	achou := false
	for _, e := range b.Crescimento {
		achou = achou || (e.Variacao != nil && *e.Variacao == e.Bytes && e.Desde != nil)
	}
	if !achou {
		t.Fatalf("crescimento: %+v", b.Crescimento)
	}
	if err := segura.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-espera; err != nil {
		t.Fatal(err)
	}
}
