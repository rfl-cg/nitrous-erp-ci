package dbtest

import "testing"

// Sem banco: o Ambiente só lê variáveis e aplica os padrões.
func TestAmbiente(t *testing.T) {
	limpar := func(t *testing.T) {
		for _, k := range []string{"NITROUS_TEST_DATABASE_ADMIN_URL", "NITROUS_TEST_DATABASE_URL", "NITROUS_TEST_DATABASE_SYS_URL"} {
			t.Setenv(k, "")
		}
	}
	t.Run("sem variáveis valem os padrões e a Sys troca o papel", func(t *testing.T) {
		limpar(t)
		u := Ambiente()
		if u.Admin != urlAdminPadrao || u.App != urlAppPadrao {
			t.Fatalf("padrões: %+v", u)
		}
		if want := "postgres://nitrous_sys:nitrous_sys@localhost:5433/nitrous_test?sslmode=disable"; u.Sys != want {
			t.Fatalf("Sys = %q, quero %q", u.Sys, want)
		}
	})
	t.Run("variável definida vale", func(t *testing.T) {
		limpar(t)
		t.Setenv("NITROUS_TEST_DATABASE_ADMIN_URL", "postgres://a@h/x")
		t.Setenv("NITROUS_TEST_DATABASE_URL", "postgres://nitrous_app:nitrous_app@h/y")
		u := Ambiente()
		if u.Admin != "postgres://a@h/x" || u.App != "postgres://nitrous_app:nitrous_app@h/y" {
			t.Fatalf("variáveis: %+v", u)
		}
		if u.Sys != "postgres://nitrous_sys:nitrous_sys@h/y" {
			t.Fatalf("Sys derivada da App definida: %q", u.Sys)
		}
	})
	t.Run("Sys definida vale mesmo com a App padrão", func(t *testing.T) {
		limpar(t)
		t.Setenv("NITROUS_TEST_DATABASE_SYS_URL", "postgres://s@h/z")
		if u := Ambiente(); u.Sys != "postgres://s@h/z" || u.App != urlAppPadrao {
			t.Fatalf("Sys explícita: %+v", u)
		}
	})
	t.Run("variável vazia conta como ausente", func(t *testing.T) {
		limpar(t)
		t.Setenv("NITROUS_TEST_DATABASE_URL", "")
		if u := Ambiente(); u.App != urlAppPadrao {
			t.Fatalf("vazia deveria valer o padrão: %q", u.App)
		}
	})
}

// Exigir não pula quando a variável do administrador está definida (o teste segue e falha de verdade se o banco estiver fora).
func TestExigirComVariavelNaoPula(t *testing.T) {
	t.Setenv("NITROUS_TEST_DATABASE_ADMIN_URL", "postgres://x@127.0.0.1:1/x")
	if u := Exigir(t); u.Admin != "postgres://x@127.0.0.1:1/x" {
		t.Fatalf("Admin: %q", u.Admin)
	}
}
