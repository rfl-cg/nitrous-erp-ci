package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	segJWT     = "JWTSEGREDOFALSO-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	segMP31    = "MPFALSO-1234567890123456789012" // 31 caracteres
	segBrevo   = "BREVOFALSO-abcdefghijklmnopqrstuvwxyz0123"
	segFiscal  = "QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVowMTIzNDU=" // base64 de 32 bytes, falso
	segSenhaDB = "SENHADBFALSA9876"
)

func envBom() string {
	return strings.Join([]string{
		"# arquivo de teste, tudo falso",
		`NITROUS_APP_URL="https://erp.nitrous.test"`,
		"NITROUS_PUBLIC_API_URL=https://erp.nitrous.test",
		"NITROUS_JWT_SECRET=" + segJWT,
		"export NITROUS_FISCAL_KEY=" + segFiscal,
		"NITROUS_SMTP_ADDR=smtp.nitrous.test:587",
		"NITROUS_DATABASE_URL=postgres://nitrous_app:" + segSenhaDB + "@db:5432/nitrous",
		"NITROUS_DATABASE_ADMIN_URL=postgres://nitrous:" + segSenhaDB + "@db:5432/nitrous",
		"NITROUS_DATABASE_SYS_URL=postgres://nitrous_sys:" + segSenhaDB + "@db:5432/nitrous",
		"NITROUS_SMTP_BREVO_WEBHOOK_SECRET=" + segBrevo,
		"",
	}, "\n")
}

const modeloFalso = `# [OBRIGATÓRIA] teste
NITROUS_APP_URL=
NITROUS_JWT_SECRET=
# [OPCIONAL] teste
NITROUS_ARGON2_SIMULTANEAS=
# [OBRIGATÓRIA] outra
NITROUS_SENTRY_ORG=
`

func rodar(t *testing.T, conteudo string, extra ...string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	arq := filepath.Join(dir, "env")
	mod := filepath.Join(dir, "modelo")
	if err := os.WriteFile(arq, []byte(conteudo), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mod, []byte(modeloFalso), 0o600); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	err := conferirConfig(append([]string{"--arquivo", arq, "--modelo", mod}, extra...), &b)
	return b.String(), err
}

func semValores(t *testing.T, saida string) {
	t.Helper()
	for _, v := range []string{segJWT, segMP31, segBrevo, segFiscal, segSenhaDB, "erp.nitrous.test", "smtp.nitrous.test"} {
		if strings.Contains(saida, v) {
			t.Fatalf("a saída vazou um valor (%q):\n%s", v, saida)
		}
	}
}

func TestConferirConfigArquivoBomPassa(t *testing.T) {
	t.Setenv("NITROUS_JWT_SECRET", "do-ambiente-nao-pode-valer")
	saida, err := rodar(t, envBom()+"NITROUS_SENTRY_ORG=org\n")
	if err != nil {
		t.Fatalf("arquivo bom deveria passar: %v\n%s", err, saida)
	}
	if !strings.Contains(saida, "conferência: ok") {
		t.Fatalf("saída: %s", saida)
	}
	semValores(t, saida)
}

func TestConferirConfigSegredoCurtoFalhaSemValor(t *testing.T) {
	saida, err := rodar(t, envBom()+"NITROUS_SENTRY_ORG=org\nNITROUS_MP_WEBHOOK_SECRET="+segMP31+"\n", "--ambiente", "production")
	if err == nil {
		t.Fatalf("segredo de 31 caracteres deveria falhar:\n%s", saida)
	}
	if !strings.Contains(saida, "NITROUS_MP_WEBHOOK_SECRET") {
		t.Fatalf("deveria citar a variável: %s", saida)
	}
	semValores(t, saida)
}

func TestConferirConfigSimuladorEmProducaoFalha(t *testing.T) {
	saida, err := rodar(t, envBom()+"NITROUS_SENTRY_ORG=org\nNITROUS_FISCAL_EMISSOR=simulado\nNITROUS_CONSULTAS_FAKE=true\n")
	if err == nil || !strings.Contains(saida, "NITROUS_FISCAL_EMISSOR=simulado") || !strings.Contains(saida, "NITROUS_CONSULTAS_FAKE") {
		t.Fatalf("simulador em produção deveria falhar: %v\n%s", err, saida)
	}
	semValores(t, saida)
}

func TestConferirConfigFaltandoEValoresRuins(t *testing.T) {
	// JWT curto, URL sem https, ambiente de teste com valor inventado: nada disso pode aparecer na saída.
	saida, err := rodar(t, "NITROUS_APP_URL=http://leak.nitrous.test\nNITROUS_JWT_SECRET=curto-vazado\n")
	if err == nil {
		t.Fatal("deveria falhar")
	}
	for _, esperado := range []string{"FALHOU", "NITROUS_JWT_SECRET", "NITROUS_APP_URL", "AUSENTE NITROUS_SENTRY_ORG"} {
		if !strings.Contains(saida, esperado) {
			t.Fatalf("faltou %q:\n%s", esperado, saida)
		}
	}
	if strings.Contains(saida, "NITROUS_ARGON2_SIMULTANEAS") && strings.Contains(saida, "AUSENTE NITROUS_ARGON2") {
		t.Fatal("variável opcional não pode ser cobrada")
	}
	for _, v := range []string{"leak.nitrous.test", "curto-vazado"} {
		if strings.Contains(saida, v) {
			t.Fatalf("vazou %q:\n%s", v, saida)
		}
	}
}

func TestConferirConfigAmbienteInvalidoNaoVazaValor(t *testing.T) {
	saida, err := rodar(t, envBom(), "--ambiente", "producaoo-vazada")
	if err == nil || strings.Contains(saida, "producaoo-vazada") {
		t.Fatalf("erro=%v saída=%s", err, saida)
	}
}

func TestConferirConfigUsoEArquivoAusente(t *testing.T) {
	var b bytes.Buffer
	if err := conferirConfig(nil, &b); err == nil {
		t.Fatal("sem --arquivo deveria falhar")
	}
	if err := conferirConfig([]string{"--arquivo", filepath.Join(t.TempDir(), "nao-existe")}, &b); err == nil {
		t.Fatal("arquivo inexistente deveria falhar")
	}
}

// Arquivo real de produção não traz as URLs do banco ([FIXA]: o .kamal/secrets as monta das três senhas).
func envSemURLsDoBanco() string {
	return strings.Join([]string{
		`NITROUS_APP_URL="https://erp.nitrous.test"`,
		"NITROUS_PUBLIC_API_URL=https://erp.nitrous.test",
		"NITROUS_JWT_SECRET=" + segJWT,
		"NITROUS_FISCAL_KEY=" + segFiscal,
		"NITROUS_SMTP_ADDR=smtp.nitrous.test:587",
		"NITROUS_SENTRY_ORG=org",
		"POSTGRES_PASSWORD=" + segSenhaDB + "a",
		"NITROUS_APP_DB_PASSWORD=" + segSenhaDB + "b",
		"NITROUS_SYS_DB_PASSWORD=" + segSenhaDB + "c",
		"",
	}, "\n")
}

func TestConferirConfigSemURLsDoBancoMontaDasSenhas(t *testing.T) {
	saida, err := rodar(t, envSemURLsDoBanco())
	if err != nil {
		t.Fatalf("deveria passar sem as URLs do banco: %v\n%s", err, saida)
	}
	semValores(t, saida)
	for _, sufixo := range []string{"a", "b", "c"} {
		if strings.Contains(saida, segSenhaDB+sufixo) {
			t.Fatal("vazou senha do banco")
		}
	}
}

func TestConferirConfigSenhaDoBancoAusente(t *testing.T) {
	conteudo := strings.Replace(envSemURLsDoBanco(), "NITROUS_SYS_DB_PASSWORD="+segSenhaDB+"c\n", "", 1)
	saida, err := rodar(t, conteudo)
	if err == nil || !strings.Contains(saida, "AUSENTE NITROUS_SYS_DB_PASSWORD") {
		t.Fatalf("deveria acusar a senha ausente: %v\n%s", err, saida)
	}
	if strings.Contains(saida, "desenvolvimento") || strings.Count(saida, "AUSENTE NITROUS_SYS_DB_PASSWORD") != 1 {
		t.Fatalf("saída ruidosa ou repetida:\n%s", saida)
	}
	semValores(t, saida)
}
