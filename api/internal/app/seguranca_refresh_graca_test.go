package app_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/migrations"
)

// envelheceRotacao empurra a rotação do refresh token rt para além da janela de graça (S-07).
func envelheceRotacao(t *testing.T, h *harness, rt string) {
	t.Helper()
	idadeRotacao(t, h, rt, 3600)
}

func refreshDe(t *testing.T, h *harness, rt string) (resp, string) {
	t.Helper()
	r := h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": rt})
	if r.Status != 200 {
		return r, ""
	}
	return r, r.M()["refresh_token"].(string)
}

func statusRefresh(h *harness, rt string) int {
	return h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": rt}).Status
}

func logoutDe(h *harness, rt string) {
	h.anon().do("POST", "/v1/auth/logout?modo=token", map[string]any{"refresh_token": rt})
}

// aceitoPeloPredicadoAntigo diz se o código anterior ao S-07 (rollback do deploy) aceitaria o token: revoked_at IS NULL AND expires_at > now().
func aceitoPeloPredicadoAntigo(t *testing.T, h *harness, rt string) bool {
	t.Helper()
	sum := sha256.Sum256([]byte(rt))
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM refresh_tokens WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > now()`,
		hex.EncodeToString(sum[:])).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

// eventosSessao conta os registros de acesso (entidade "sessao") do usuário com a ação dada.
func eventosSessao(t *testing.T, h *harness, email, acao string) int {
	t.Helper()
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log a JOIN users u ON u.id = a.entidade_id
		WHERE lower(u.email) = $1 AND a.entidade = 'sessao' AND a.acao = $2`, strings.ToLower(email), acao).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// S-07: a resposta do refresh se perde (navegação abortada), o navegador reapresenta o token antigo e recebe uma sessão.
func TestRefreshRotadoDentroDaGracaObtemSessao(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Refresh")
	s := entrar(t, h, email, "senha-forte-123")

	r1, novo1 := refreshDe(t, h, s.refresh)
	expect(t, r1, 200)
	// o navegador nunca viu novo1: reapresenta o antigo
	r2, novo2 := refreshDe(t, h, s.refresh)
	expect(t, r2, 200)
	if novo1 == novo2 {
		t.Fatalf("cada uso deve emitir um sucessor próprio")
	}
	// O sucessor da resposta perdida foi revogado. A reapresentação entrega uma sessão renovável.
	expect(t, (&client{h: h, token: r2.M()["access_token"].(string)}).do("GET", "/v1/auth/me", nil), 200)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": novo1}), 401)
	r3, novo3 := refreshDe(t, h, novo2)
	expect(t, r3, 200)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": novo3}), 200)

	// fora da janela: o token rotado morreu
	envelheceRotacao(t, h, s.refresh)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": s.refresh}), 401)
}

func TestRefreshReusoRevogaDescendentesDoSucessorSubstituido(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Ramo Substituido")
	s := entrar(t, h, email, "senha-forte-123")

	r, filho := refreshDe(t, h, s.refresh)
	expect(t, r, 200)
	r, neto := refreshDe(t, h, filho)
	expect(t, r, 200)
	r, substituto := refreshDe(t, h, s.refresh)
	expect(t, r, 200)

	if status := statusRefresh(h, neto); status != 401 {
		t.Fatalf("descendente do sucessor substituído renovou: %d", status)
	}
	if status := statusRefresh(h, substituto); status != 200 {
		t.Fatalf("sucessor substituto não renovou: %d", status)
	}
}

// Auditoria (S-07): a renovação normal fica como sessao_renovada; reapresentar o rotado dentro da janela é marcado à parte.
func TestRefreshAuditaReusoDentroDaJanela(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Auditoria Reuso")
	s := entrar(t, h, email, "senha-forte-123")
	refreshDe(t, h, s.refresh)
	if n := eventosSessao(t, h, email, "sessao_renovada"); n != 1 {
		t.Fatalf("sessao_renovada: %d", n)
	}
	expect(t, s.renovar(), 200) // reuso na janela
	if n, m := eventosSessao(t, h, email, "sessao_renovada"), eventosSessao(t, h, email, "sessao_renovada_reuso"); n != 1 || m != 1 {
		t.Fatalf("sessao_renovada=%d sessao_renovada_reuso=%d", n, m)
	}
	if n := eventosSessao(t, h, email, "sessao_reuso_excedido"); n != 0 {
		t.Fatalf("reuso na janela não é incidente: %d", n)
	}
}

// Rollback do deploy (docs/PRODUCAO.md §14): o código anterior ao S-07 só aceita revoked_at IS NULL. A rotação grava revoked_at
// (no futuro, fim da janela), então nenhum token rotado volta a valer nele, nem dentro da janela; o sucessor segue vigente.
func TestRefreshRotadoNaoValeParaOCodigoAnterior(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Rollback")
	s := entrar(t, h, email, "senha-forte-123")
	if !aceitoPeloPredicadoAntigo(t, h, s.refresh) {
		t.Fatalf("o token ainda não rotado deveria valer")
	}
	refreshDe(t, h, s.refresh)
	if aceitoPeloPredicadoAntigo(t, h, s.refresh) {
		t.Fatalf("token rotado (em janela) aceito pelo predicado antigo")
	}
	r, novo := refreshDe(t, h, s.refresh)
	expect(t, r, 200) // reuso em janela não reabre o token
	if aceitoPeloPredicadoAntigo(t, h, s.refresh) {
		t.Fatalf("token rotado reapresentado aceito pelo predicado antigo")
	}
	envelheceRotacao(t, h, s.refresh)
	if aceitoPeloPredicadoAntigo(t, h, s.refresh) {
		t.Fatalf("token rotado fora da janela aceito pelo predicado antigo")
	}
	if !aceitoPeloPredicadoAntigo(t, h, novo) {
		t.Fatalf("o sucessor vigente deveria valer")
	}
}

// O Down da 0076 (rollback da migration) converte o rotado em revogado no instante da rotação e não ressuscita nenhum token.
func TestMigracao0076DownNaoRessuscitaTokensRotados(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	_, email := h.empresa("Graca Down")
	s := entrar(t, h, email, "senha-forte-123")
	refreshDe(t, h, s.refresh) // s.refresh rotado em janela (revoked_at no futuro)
	r, novo := refreshDe(t, h, s.refresh)
	expect(t, r, 200)

	sql, err := migrations.FS.ReadFile("0076_refresh_rotacao_tolerante.sql")
	if err != nil {
		t.Fatal(err)
	}
	down := strings.Split(string(sql), "-- +goose Down")[1]
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, down); err != nil {
		t.Fatalf("Down da 0076: %v", err)
	}
	hash := func(rt string) string { sum := sha256.Sum256([]byte(rt)); return hex.EncodeToString(sum[:]) }
	var passadoRotado, vigenteRotado, passadoNovo, vigenteNovo bool
	if err := tx.QueryRow(ctx, `SELECT revoked_at IS NOT NULL AND revoked_at <= now(), revoked_at IS NULL AND expires_at > now() FROM refresh_tokens WHERE token_hash = $1`, hash(s.refresh)).
		Scan(&passadoRotado, &vigenteRotado); err != nil {
		t.Fatal(err)
	}
	if !passadoRotado || vigenteRotado {
		t.Fatalf("após o Down o rotado deveria estar revogado no passado (revogado=%v vigente=%v)", passadoRotado, vigenteRotado)
	}
	if err := tx.QueryRow(ctx, `SELECT revoked_at IS NOT NULL, revoked_at IS NULL AND expires_at > now() FROM refresh_tokens WHERE token_hash = $1`, hash(novo)).
		Scan(&passadoNovo, &vigenteNovo); err != nil {
		t.Fatal(err)
	}
	if passadoNovo || !vigenteNovo {
		t.Fatalf("o sucessor ativo deveria continuar valendo após o Down")
	}
}

func TestRefreshRotadoNaoSobreviveAoLogout(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Logout")
	s := entrar(t, h, email, "senha-forte-123")
	_, novo := refreshDe(t, h, s.refresh)
	logoutDe(h, novo)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": s.refresh}), 401)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": novo}), 401)
}

// O logout chegou primeiro à trava e revoga depois do início da transação de refresh.
func TestRefreshAposEsperarLogoutNaoEmiteSucessor(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Logout Concorrente")
	s := entrar(t, h, email, "senha-forte-123")
	r, novo := refreshDe(t, h, s.refresh)
	expect(t, r, 200)

	ctx := context.Background()
	trava, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer trava.Rollback(ctx)
	if _, err := trava.Exec(ctx, `SELECT id FROM users WHERE lower(email) = lower($1) FOR UPDATE`, email); err != nil {
		t.Fatal(err)
	}

	logout := make(chan resp, 1)
	go func() {
		logout <- h.anon().do("POST", "/v1/auth/logout?modo=token", map[string]any{"refresh_token": novo})
	}()
	pidLogout, _ := esperaTravaSessao(t, h, trava.Conn().PgConn().PID(), "FOR UPDATE")
	refresh := make(chan int, 1)
	go func() { refresh <- statusRefresh(h, s.refresh) }()
	_, inicioRefresh := esperaTravaSessao(t, h, pidLogout, "FOR NO KEY UPDATE")

	if err := trava.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	expect(t, <-logout, 204)
	if status := <-refresh; status != 401 {
		t.Fatalf("refresh após logout: %d, esperava 401", status)
	}

	sum := sha256.Sum256([]byte(s.refresh))
	var posterior bool
	var total int
	if err := h.db.Sys.QueryRow(ctx, `SELECT r.revoked_at > $2,
		(SELECT count(*) FROM refresh_tokens WHERE family_id = r.family_id)
		FROM refresh_tokens r WHERE r.token_hash = $1`, hex.EncodeToString(sum[:]), inicioRefresh).Scan(&posterior, &total); err != nil {
		t.Fatal(err)
	}
	if !posterior || total != 2 {
		t.Fatalf("família após logout: revogação posterior ao início do refresh=%v, tokens=%d (esperava 2)", posterior, total)
	}
}

func TestRefreshRotadoNaoSobreviveATrocaDeSenhaNemADesativacao(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Senha")
	a := entrar(t, h, email, "senha-forte-123")
	b := entrar(t, h, email, "senha-forte-123")
	_, novoA := refreshDe(t, h, a.refresh)
	_, novoB := refreshDe(t, h, b.refresh) // b: rotado há pouco, dentro da janela
	_ = novoA
	expect(t, (&client{h: h, token: a.token}).do("POST", "/v1/auth/minha-senha", map[string]any{"senha_atual": "senha-forte-123", "senha_nova": "outra-senha-456", "refresh_token": novoA}), 204)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": b.refresh}), 401)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": novoB}), 401)

	// desativação: revoga tudo, inclusive o rotado dentro da janela
	_, email2 := h.empresa("Graca Desativa")
	c := entrar(t, h, email2, "senha-forte-123")
	refreshDe(t, h, c.refresh)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE refresh_tokens SET revoked_at = now() WHERE user_id = (SELECT id FROM users WHERE lower(email) = $1) AND (revoked_at IS NULL OR revoked_at > now())`, email2); err != nil {
		t.Fatal(err)
	}
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": c.refresh}), 401)
}

func idadeRotacao(t *testing.T, h *harness, rt string, seg int) {
	t.Helper()
	sum := sha256.Sum256([]byte(rt))
	// a janela é revoked_at (rotated_at + 20 s): os dois andam juntos
	tag, err := h.db.Sys.Exec(context.Background(), `UPDATE refresh_tokens SET rotated_at = now() - make_interval(secs => $2),
		revoked_at = now() - make_interval(secs => $2) + interval '20 seconds' WHERE token_hash = $1 AND rotated_at IS NOT NULL`, hex.EncodeToString(sum[:]), seg)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("não ajustou a rotação: %v (%v)", err, tag)
	}
}

// Teto de reusos: 3 dentro da janela, o 4º dá 401 e revoga a família (os sucessores também), sem tocar a sessão de outro aparelho.
func TestRefreshRotadoTemTetoDeReusos(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Teto")
	s := entrar(t, h, email, "senha-forte-123")
	outro := entrar(t, h, email, "senha-forte-123") // outro aparelho: família própria
	_, primeiro := refreshDe(t, h, s.refresh)       // rotação
	sucessores := []string{primeiro}
	for i := 1; i <= 3; i++ {
		r, novo := refreshDe(t, h, s.refresh)
		expect(t, r, 200)
		sucessores = append(sucessores, novo)
	}
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": s.refresh}), 401)
	// a revogação foi confirmada (não desfeita com o erro): nenhum sucessor vale
	for i, n := range sucessores {
		if r := h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": n}); r.Status != 401 {
			t.Fatalf("sucessor %d sobreviveu à revogação da família: %d", i, r.Status)
		}
	}
	// o outro aparelho não é da família: continua logado
	expect(t, outro.renovar(), 200)
	if n := eventosSessao(t, h, email, "sessao_reuso_excedido"); n != 1 {
		t.Fatalf("sessao_reuso_excedido: %d", n)
	}
}

// RFC 9700 §4.14.2: reapresentar o token rotado depois da janela revoga a família inteira (inclusive o sucessor legítimo) e é auditado.
func TestRefreshRotadoForaDaJanelaRevogaAFamilia(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Reuso Fora")
	s := entrar(t, h, email, "senha-forte-123")
	outro := entrar(t, h, email, "senha-forte-123")
	_, novo := refreshDe(t, h, s.refresh)
	_, tardio := refreshDe(t, h, s.refresh) // sucessor emitido por reuso na janela
	envelheceRotacao(t, h, s.refresh)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": s.refresh}), 401)
	for _, rt := range []string{novo, tardio} {
		expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": rt}), 401)
	}
	expect(t, outro.renovar(), 200)
	if n := eventosSessao(t, h, email, "sessao_reuso_excedido"); n != 1 {
		t.Fatalf("sessao_reuso_excedido: %d", n)
	}
	// repetir com a família já revogada não é incidente novo
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": s.refresh}), 401)
	if n := eventosSessao(t, h, email, "sessao_reuso_excedido"); n != 1 {
		t.Fatalf("sessao_reuso_excedido repetido: %d", n)
	}
}

func TestRefreshJanelaDeGracaFronteira(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Fronteira")
	a := entrar(t, h, email, "senha-forte-123")
	refreshDe(t, h, a.refresh)
	idadeRotacao(t, h, a.refresh, 15)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": a.refresh}), 200)
	idadeRotacao(t, h, a.refresh, 25)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": a.refresh}), 401)
}

func TestLogoutComTokenRotadoRevogaTudo(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Logout Rotado")
	s := entrar(t, h, email, "senha-forte-123")
	outro := entrar(t, h, email, "senha-forte-123")
	_, novo := refreshDe(t, h, s.refresh)
	_, tardio := refreshDe(t, h, s.refresh) // substitui o primeiro sucessor dentro da janela
	// o logout chega com o token já rotado (a resposta da renovação se perdeu)
	logoutDe(h, s.refresh)
	for i, rt := range []string{s.refresh, novo, tardio} {
		if st := statusRefresh(h, rt); st != 401 {
			t.Fatalf("token %d sobreviveu ao logout: %d", i, st)
		}
	}
	// o outro aparelho segue logado
	expect(t, outro.renovar(), 200)
	if n := eventosSessao(t, h, email, "logout"); n != 1 {
		t.Fatalf("logout: %d", n)
	}
}

// Logout com um token antigo (rotado, fora da janela): ainda encerra a sessão viva da família e é auditado.
func TestLogoutComTokenRotadoForaDaJanelaEncerraASessaoViva(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Logout Velho")
	s := entrar(t, h, email, "senha-forte-123")
	_, vivo := refreshDe(t, h, s.refresh)
	envelheceRotacao(t, h, s.refresh)
	logoutDe(h, s.refresh)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": vivo}), 401)
	if n := eventosSessao(t, h, email, "logout"); n != 1 {
		t.Fatalf("logout: %d", n)
	}
	// logout repetido, com a família já revogada, não registra de novo
	logoutDe(h, s.refresh)
	if n := eventosSessao(t, h, email, "logout"); n != 1 {
		t.Fatalf("logout repetido: %d", n)
	}
}

func TestRefreshReusoConcorrenteRespeitaOTeto(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Concorrente")
	s := entrar(t, h, email, "senha-forte-123")
	refreshDe(t, h, s.refresh)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, negados := 0, 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": s.refresh})
			mu.Lock()
			defer mu.Unlock()
			if r.Status == 200 {
				ok++
			} else {
				negados++
			}
		}()
	}
	wg.Wait()
	if ok != 3 || negados != 3 {
		t.Fatalf("esperava 3 reusos aceitos e 3 negados, veio %d e %d", ok, negados)
	}
}

// A troca de senha não poupa o token "atual" quando ele já foi rotado, nem os sucessores da família.
func TestMinhaSenhaRevogaTokenAtualJaRotado(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Senha Rotado")
	a := entrar(t, h, email, "senha-forte-123")
	_, novo := refreshDe(t, h, a.refresh) // a.refresh agora está rotado, dentro da janela
	expect(t, a.do("POST", "/v1/auth/minha-senha", map[string]any{"senha_atual": "senha-forte-123", "senha_nova": "outra-senha-456", "refresh_token": a.refresh}), 204)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": a.refresh}), 401)
	expect(t, h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": novo}), 401)
}

// esperaTravaSessao observa o bloqueio no Postgres antes de liberar a transação que o segura.
func esperaTravaSessao(t *testing.T, h *harness, bloqueador uint32, trecho string) (uint32, time.Time) {
	t.Helper()
	ctx, cancelar := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelar()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		var pid int32
		var inicio time.Time
		err := h.db.Sys.QueryRow(ctx, `SELECT pid, xact_start FROM pg_stat_activity
			WHERE datname = current_database() AND usename = 'nitrous_sys' AND wait_event_type = 'Lock'
				AND strpos(query, $1) > 0 AND $2 = ANY(pg_blocking_pids(pid))`, trecho, int32(bloqueador)).Scan(&pid, &inicio)
		if err == nil {
			return uint32(pid), inicio
		}
		if err != pgx.ErrNoRows {
			t.Fatalf("observando a trava em %q: %v", trecho, err)
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatalf("transação não chegou à trava em %q", trecho)
		}
	}
}

// S-07 (revisão): a detecção de reuso não pode deixar vivo o sucessor de uma renovação legítima ainda não confirmada. A renovação A
// (token T1, legítimo) fica parada entre o INSERT do sucessor T2 e o commit (trava em audit_log, tomada de outra conexão); a
// detecção B (T0, rotado fora da janela) chega nesse intervalo. A trava do usuário serializa as duas: B espera, enxerga T2 e o revoga.
func TestRefreshDeteccaoRevogaSucessorEmCriacao(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Corrida Sucessor")
	s := entrar(t, h, email, "senha-forte-123")
	_, t1 := refreshDe(t, h, s.refresh) // T0 rotado, T1 vivo
	envelheceRotacao(t, h, s.refresh)   // T0 fora da janela: reapresentá-lo é reuso

	ctx := context.Background()
	trava, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	liberada := false
	liberar := func() {
		if !liberada {
			liberada = true
			trava.Rollback(ctx)
		}
	}
	defer liberar()
	if _, err := trava.Exec(ctx, `LOCK TABLE audit_log IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var stA, stB int
	var t2 string
	wg.Add(1)
	go func() {
		defer wg.Done()
		r := h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": t1})
		stA = r.Status
		if r.Status == 200 {
			t2 = r.M()["refresh_token"].(string)
		}
	}()
	// A já inseriu T2 e segura a trava do usuário ao parar em audit_log.
	pidA, _ := esperaTravaSessao(t, h, trava.Conn().PgConn().PID(), "INSERT INTO audit_log")
	wg.Add(1)
	go func() {
		defer wg.Done()
		stB = statusRefresh(h, s.refresh)
	}()
	esperaTravaSessao(t, h, pidA, "FOR NO KEY UPDATE")
	liberar()
	wg.Wait()
	if stA != 200 || stB != 401 {
		t.Fatalf("A=%d B=%d, esperava 200 e 401", stA, stB)
	}
	if st := statusRefresh(h, t2); st != 401 {
		t.Fatalf("o sucessor T2 sobreviveu à detecção de reuso: %d", st)
	}
	if st := statusRefresh(h, t1); st != 401 {
		t.Fatalf("T1 sobreviveu: %d", st)
	}
}

func expiraDe(t *testing.T, h *harness, rt string) time.Time {
	t.Helper()
	sum := sha256.Sum256([]byte(rt))
	var e time.Time
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT expires_at FROM refresh_tokens WHERE token_hash = $1`, hex.EncodeToString(sum[:])).Scan(&e); err != nil {
		t.Fatal(err)
	}
	return e
}

// A família tem vida máxima: os sucessores herdam o expires_at do primeiro token (a rotação não estende a sessão), e passado esse
// instante nenhum token da família renova.
func TestRefreshFamiliaTemVidaMaxima(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Graca Vida Maxima")
	s := entrar(t, h, email, "senha-forte-123")
	primeiro := expiraDe(t, h, s.refresh)
	_, t1 := refreshDe(t, h, s.refresh)
	_, t2 := refreshDe(t, h, t1)
	_, t3 := refreshDe(t, h, s.refresh) // reuso dentro da janela também herda
	for i, rt := range []string{t1, t2, t3} {
		if e := expiraDe(t, h, rt); !e.Equal(primeiro) {
			t.Fatalf("sucessor %d: expires_at %v, esperava o da família %v", i+1, e, primeiro)
		}
	}
	// vence a família: o vigente deixa de renovar
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE refresh_tokens SET expires_at = now() - interval '1 second' WHERE user_id = (SELECT id FROM users WHERE lower(email) = $1)`, strings.ToLower(email)); err != nil {
		t.Fatal(err)
	}
	if st := statusRefresh(h, t3); st != 401 {
		t.Fatalf("família vencida renovou: %d", st)
	}
}
