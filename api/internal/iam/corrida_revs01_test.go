package iam

import (
	"context"
	"testing"
	"time"

	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/migrations"
)

// Revisão da S-01 (M4): o Login lê o usuário numa transação, confere a senha fora dela e emite a sessão
// noutra. Se a senha for trocada (ou o usuário desativado) enquanto o login espera o Argon2id, a sessão
// sai com o estado antigo, e o refresh token novo escapa da revogação feita na troca de senha.

// abrirRevS01 devolve a visão do teste (pool Sys = superusuário, para preparar dados) e o DB da API sob teste
// (pool Sys = papel nitrous_sys, o de produção).
func abrirRevS01(t *testing.T) (*db.DB, *db.DB) {
	t.Helper()
	ctx := context.Background()
	urls := dbtest.Ambiente()
	admin, appURL, sysURL := urls.Admin, urls.App, urls.Sys
	dbtest.Travar(t, admin)
	if err := db.Migrate(ctx, admin, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.PrepararPapelSys(ctx, admin, sysURL); err != nil {
		t.Fatalf("papel sys: %v", err)
	}
	d, err := db.Open(ctx, appURL, admin)
	if err != nil {
		t.Fatal(err)
	}
	papelSys, err := db.Open(ctx, appURL, sysURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close(); papelSys.Close() })
	return d, &db.DB{App: d.App, Sys: papelSys.Sys}
}

func loginNoMeio(t *testing.T, email string, mexer func(context.Context, *db.DB), s *Service, d *db.DB) (Tokens, error) {
	t.Helper()
	ctx := context.Background()
	anterior := LimiteArgon2()
	LimitarArgon2(1)
	t.Cleanup(func() { LimitarArgon2(anterior) })
	HashFalso() // calcula antes de segurar a vaga
	libera, err := (*argonVagas.Load()).Adquirir(ctx)
	if err != nil {
		t.Fatal(err)
	}
	type res struct {
		tk  Tokens
		err error
	}
	ch := make(chan res, 1)
	go func() {
		tk, err := s.Login(ctx, LoginInput{Email: email, Senha: "senha-forte-123"})
		ch <- res{tk, err}
	}()
	time.Sleep(700 * time.Millisecond) // espera:ok o login já leu o usuário e espera a vaga do Argon2id; não há marca de fila para esperar
	mexer(ctx, d)
	libera()
	r := <-ch
	return r.tk, r.err
}

func TestRevS01LoginNaoSobreviveTrocaDeSenhaNoMeio(t *testing.T) {
	d, dsys := abrirRevS01(t)
	s := NewService(dsys, "segredo-de-teste-com-tamanho-suficiente")
	email := "corrida-senha@nitrous.test"
	if _, err := d.Sys.Exec(context.Background(), `TRUNCATE tenants CASCADE`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Cadastrar(context.Background(), CadastroInput{Empresa: "Corrida Senha", Nome: "Admin", Email: email, Senha: "senha-forte-123"}); err != nil {
		t.Fatal(err)
	}
	novo, _ := HashSenha(context.Background(), "senha-nova-456789")
	tk, err := loginNoMeio(t, email, func(ctx context.Context, d *db.DB) {
		// o mesmo que SalvarUsuario faz ao trocar a senha: novo hash e revoga os refresh tokens
		if _, err := d.Sys.Exec(ctx, `UPDATE users SET senha_hash = $2 WHERE lower(email) = $1`, email, novo); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Sys.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = now() WHERE user_id = (SELECT id FROM users WHERE lower(email) = $1) AND revoked_at IS NULL`, email); err != nil {
			t.Fatal(err)
		}
	}, s, d)
	if err == nil {
		t.Errorf("a senha antiga ganhou sessão depois da troca de senha")
		if _, err := s.Refresh(context.Background(), tk.RefreshToken, [16]byte{}); err == nil {
			t.Errorf("e o refresh token emitido com a senha antiga continua valendo (escapou da revogação)")
		}
	}
}

func TestRevS01LoginNaoSobreviveDesativacaoNoMeio(t *testing.T) {
	d, dsys := abrirRevS01(t)
	s := NewService(dsys, "segredo-de-teste-com-tamanho-suficiente")
	email := "corrida-ativo@nitrous.test"
	if _, err := d.Sys.Exec(context.Background(), `TRUNCATE tenants CASCADE`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Cadastrar(context.Background(), CadastroInput{Empresa: "Corrida Ativo", Nome: "Admin", Email: email, Senha: "senha-forte-123"}); err != nil {
		t.Fatal(err)
	}
	_, err := loginNoMeio(t, email, func(ctx context.Context, d *db.DB) {
		if _, err := d.Sys.Exec(ctx, `UPDATE users SET ativo = false WHERE lower(email) = $1`, email); err != nil {
			t.Fatal(err)
		}
	}, s, d)
	if err == nil {
		t.Errorf("usuário desativado enquanto o login conferia a senha ganhou sessão")
	}
}
