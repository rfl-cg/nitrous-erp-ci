package config

// TEST-127: Conferir, a conferência das variáveis de produção antes do deploy. Todos os valores são inventados.

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// arquivoProd é um arquivo de variáveis de produção que passa, como o deploy o escreve (sem as URLs do banco).
func arquivoProd() map[string]string {
	p := prodValida()
	return map[string]string{
		"NITROUS_SMTP_ADDR":       p.SMTPAddr,
		"NITROUS_JWT_SECRET":      p.JWTSecret,
		"NITROUS_FISCAL_KEY":      p.FiscalKey,
		"NITROUS_PUBLIC_API_URL":  p.PublicURL,
		"NITROUS_APP_URL":         p.AppURL,
		"POSTGRES_PASSWORD":       "inventada-admin-7",
		"NITROUS_APP_DB_PASSWORD": "inventada-app-8",
		"NITROUS_SYS_DB_PASSWORD": "inventada-sys-9",
	}
}

var obrigatoriasTeste = []string{"NITROUS_APP_URL", "NITROUS_JWT_SECRET", "NITROUS_APP_DB_PASSWORD", "BACKUP_FICTICIO"}

func TestConferirArquivoBomNaoMudaOMapa(t *testing.T) {
	vars := arquivoProd()
	vars["BACKUP_FICTICIO"] = "s3://balde.nitrous.test/pg"
	antes := maps.Clone(vars)
	r := Conferir(vars, "prod", obrigatoriasTeste)
	if !r.OK() || r.Problemas != nil || r.Ausentes != nil {
		t.Fatalf("arquivo bom recusado: %+v", r)
	}
	if !maps.Equal(vars, antes) {
		t.Fatalf("Conferir alterou o mapa de quem chamou: %v", vars)
	}
}

func TestConferirSenhaDoBancoFaltandoSemFalsoAlarme(t *testing.T) {
	vars := arquivoProd()
	delete(vars, "POSTGRES_PASSWORD")
	vars["NITROUS_APP_DB_PASSWORD"] = "   "
	delete(vars, "NITROUS_JWT_SECRET")
	r := Conferir(vars, "prod", obrigatoriasTeste)
	// senhas primeiro (em ordem), depois as do modelo na ordem dele, sem repetir a senha já cobrada
	quer := []string{"NITROUS_APP_DB_PASSWORD", "POSTGRES_PASSWORD", "NITROUS_JWT_SECRET", "BACKUP_FICTICIO"}
	if !slices.Equal(r.Ausentes, quer) || r.OK() {
		t.Fatalf("ausentes = %v, queria %v", r.Ausentes, quer)
	}
	for _, p := range r.Problemas {
		if strings.Contains(p, "DATABASE") {
			t.Fatalf("senha ausente não deve virar «banco de desenvolvimento»: %v", r.Problemas)
		}
	}
}

func TestConferirAmbiente(t *testing.T) {
	ruim := map[string]string{"NITROUS_ENV": "dev"}
	if r := Conferir(ruim, "", nil); len(r.Problemas) != 0 {
		t.Fatalf("ambiente do arquivo (dev) não exige nada: %v", r.Problemas)
	}
	// o ambiente pedido vale sobre o do arquivo
	if r := Conferir(ruim, "prod", nil); len(r.Problemas) == 0 || r.OK() {
		t.Fatalf("prod pedido sobre arquivo dev: %+v", r)
	}
	vars := arquivoProd()
	vars["NITROUS_ENV"] = "producao"
	quer := []string{"NITROUS_ENV: valor inválido; use dev, test, ci ou prod"}
	if r := Conferir(vars, "", nil); !slices.Equal(r.Problemas, quer) {
		t.Fatalf("ambiente lixo: %v", r.Problemas)
	}
}

func TestConferirProblemasOrdenadosESemValor(t *testing.T) {
	vars := arquivoProd()
	segredos := map[string]string{
		"NITROUS_JWT_SECRET":             "curto-inventado",
		"NITROUS_FISCAL_KEY":             "nao-e-base64-inventado",
		"NITROUS_APP_URL":                "http://inventado.nitrous.test",
		"NITROUS_DATABASE_URL":           "postgres://nitrous_app:nitrous_app@inventado-host:5432/nitrous", // banco-teste:ok variável de configuração da API (compose), não o banco de teste
		"NITROUS_DATABASE_SYS_URL":       "postgres://outro:inventada-outro@inventado-host:5432/nitrous",
		"NITROUS_MP_WEBHOOK_SECRET":      "mp-inventado",
		"NITROUS_SHOPIFY_CLIENT_ID":      "id-inventado",
		"NITROUS_WHATSAPP_PROVEDOR":      "evolution",
		"NITROUS_WHATSAPP_EVOLUTION_URL": "ftp://inventado",
	}
	maps.Copy(vars, segredos)
	r := Conferir(vars, "prod", nil)
	if !slices.IsSorted(r.Problemas) {
		t.Fatalf("problemas fora de ordem: %v", r.Problemas)
	}
	texto := strings.Join(r.Problemas, "\n")
	// a URL informada no arquivo é a conferida (não a montada com a senha)
	for _, nome := range []string{"NITROUS_JWT_SECRET", "NITROUS_FISCAL_KEY", "NITROUS_APP_URL", "NITROUS_DATABASE_URL", "NITROUS_DATABASE_SYS_URL",
		"NITROUS_MP_WEBHOOK_SECRET", "NITROUS_SHOPIFY_CLIENT_SECRET", "NITROUS_WHATSAPP_EVOLUTION_URL"} {
		if !strings.Contains(texto, nome) {
			t.Errorf("faltou o problema de %s:\n%s", nome, texto)
		}
	}
	for _, v := range []string{"curto-inventado", "nao-e-base64-inventado", "inventado.nitrous.test", "inventado-host", "inventada-outro", "mp-inventado",
		"id-inventado", "ftp://inventado", "inventada-admin-7"} {
		if strings.Contains(texto, v) {
			t.Errorf("o relatório vazou o valor %q:\n%s", v, texto)
		}
	}
}

func TestConferirSenhaDeDesenvolvimento(t *testing.T) {
	vars := arquivoProd()
	vars["POSTGRES_PASSWORD"] = "nitrous"
	r := Conferir(vars, "prod", nil)
	quer := []string{"NITROUS_DATABASE_ADMIN_URL: ainda é o banco/senha de desenvolvimento"}
	if !slices.Equal(r.Problemas, quer) || r.Ausentes != nil {
		t.Fatalf("%+v", r)
	}
}
