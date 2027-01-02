package app

import (
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/limite"
)

// publicasSemGrupo (SEG-41) lista as operações públicas do OpenAPI (sem `security`) que grupoLimitadoPorIP deixa sem grupo, cada
// uma com o motivo. Rota pública nova precisa de um grupo em grupoLimitadoPorIP ou de uma linha aqui, com o motivo escrito: o
// TestTodaRotaPublicaTemGrupoOuMotivo reprova as duas faltas. A chave é o operationId.
var publicasSemGrupo = map[string]string{
	"duas-etapas-codigo-entrada": "o service limita por IP (limitarIPCodigos, iam/codigos.go) e exige o desafio assinado que o /auth/login devolve",
	"esqueci-senha-codigo":       "o service limita por IP (limitarIPCodigos) e por e-mail (esqueciEmail), iam/codigos_recuperacao_service.go",
	"redefinir-senha-codigo":     "o service limita por IP (limitarIPCodigos) e por e-mail (redefinirEmail), iam/codigos_recuperacao_service.go",
	"receber-aviso-canal":        "webhook do canal de venda, vindo de poucos IPs do provedor: o service limita por conta do canal (avisosLim, 600 por minuto) e confere a assinatura",
	"aviso-mercado-pago":         "avisos do Mercado Pago (MP-01): a proteção é o segredo no endereço, o x-signature e a consulta ao provedor antes de baixar",
	"aviso-banco-api":            "avisos do banco (F-20): vêm de poucos IPs do banco; a proteção é o segredo no endereço, o teto de itens e a consulta ao banco antes de baixar",
	"aviso-banco-api-pix":        "avisos de Pix do banco (F-20): mesmo desenho do aviso-banco-api",
	"catalogo-publico-foto":      "miniaturas do catálogo público: têm limite próprio por IP, bem maior (grupoFotoCatalogo, app.go), porque uma página abre dezenas de uma vez",
	"telegram-webhook":           "updates do Telegram (CON-11): a proteção é o secret_token do cabeçalho, conferido antes de ler o corpo, e o limite por chat",
	"entrada-xml-receber":        "só o Worker do Cloudflare chama (CON-10): antes de ler o corpo (até 56 MiB) o middleware da rota limita por IP (120 por minuto, menor que o dos webhooks de provedor) e exige carimbo e assinatura; o service limita por endereço",
	"entrada-correio-receber":    "só o Worker do Cloudflare chama (CD-35): antes de ler o corpo (até 11 MiB) a porta assinada limita por IP (120 por minuto) e exige carimbo e assinatura",
}

type opPublica struct{ id, metodo, caminho string }

// publicasDoOpenAPI devolve as operações do OpenAPI da API montada sem `security`. Lê o documento da própria API (sem banco, sem
// rede) e não o packages/api-client/openapi.json: o teste roda numa imagem que só monta a pasta api/.
func publicasDoOpenAPI(t testing.TB) []opPublica {
	t.Helper()
	a := New(config.Load(), &db.DB{})
	var ops []opPublica
	for caminho, it := range a.API.OpenAPI().Paths {
		for metodo, op := range map[string]*huma.Operation{"GET": it.Get, "POST": it.Post, "PUT": it.Put, "PATCH": it.Patch, "DELETE": it.Delete} {
			if op != nil && len(op.Security) == 0 {
				ops = append(ops, opPublica{op.OperationID, metodo, caminho})
			}
		}
	}
	sort.Slice(ops, func(i, j int) bool { return ops[i].id < ops[j].id })
	return ops
}

// semGrupo diz se a requisição escapa dos dois limites por IP da API (o geral e o do feed iCal da agenda).
func semGrupo(r *http.Request) bool { return grupoLimitadoPorIP(r) == "" && grupoIcalPorIP(r) == "" }

// faltasDeGrupo é a regra do teste, separada para o teste da regra poder plantar casos: as faltas, uma por linha.
func faltasDeGrupo(ops []opPublica, semGrp map[string]string, sem func(*http.Request) bool) []string {
	var faltas []string
	vistas := map[string]bool{}
	for _, o := range ops {
		vistas[o.id] = true
		// «{x}» do caminho vira um texto qualquer, como o chi faria com um valor de verdade.
		caminho := "/v1" + strings.NewReplacer("{", "x", "}", "x").Replace(o.caminho)
		req := httptest.NewRequest(o.metodo, caminho, nil)
		motivo, listada := semGrp[o.id]
		switch {
		case sem(req) && !listada:
			faltas = append(faltas, o.id+" ("+o.metodo+" "+o.caminho+"): rota pública sem grupo de limite por IP; dê um grupo em grupoLimitadoPorIP ou liste em publicasSemGrupo com o motivo")
		case !sem(req) && listada:
			faltas = append(faltas, o.id+": já tem grupo de limite por IP; tire de publicasSemGrupo")
		case listada && strings.TrimSpace(motivo) == "":
			faltas = append(faltas, o.id+": exceção sem motivo")
		}
	}
	for id := range semGrp {
		if !vistas[id] {
			faltas = append(faltas, id+": está em publicasSemGrupo, mas saiu do OpenAPI (ou passou a exigir sessão); tire da lista")
		}
	}
	sort.Strings(faltas)
	return faltas
}

func TestTodaRotaPublicaTemGrupoOuMotivo(t *testing.T) {
	ops := publicasDoOpenAPI(t)
	if len(ops) < 40 {
		t.Fatalf("o OpenAPI trouxe só %d operações públicas: o teste leu o documento errado", len(ops))
	}
	if f := faltasDeGrupo(ops, publicasSemGrupo, semGrupo); len(f) > 0 {
		t.Errorf("limite por IP das rotas públicas (SEG-41):\n  %s", strings.Join(f, "\n  "))
	}
}

// Prova que a regra acima reprova: rota sem grupo e sem motivo, exceção que já tem grupo, exceção sem motivo e exceção de rota que saiu.
func TestFaltasDeGrupoAcusaOPlantado(t *testing.T) {
	ops := []opPublica{
		{"login", "POST", "/auth/login"},
		{"nova-publica", "POST", "/auth/nova-publica"},
		{"aviso-banco-api", "POST", "/publico/bancos/{banco}/{tenant}/{conexao}/{token}"},
		{"opcoes-de-entrada", "GET", "/auth/opcoes"},
		{"codigo", "POST", "/auth/senha/esqueci-codigo"},
	}
	f := faltasDeGrupo(ops, map[string]string{"aviso-banco-api": "motivo", "opcoes-de-entrada": "motivo velho", "codigo": " ", "sumiu": "x"}, semGrupo)
	juntas := strings.Join(f, "\n")
	for _, quer := range []string{"nova-publica", "opcoes-de-entrada: já tem grupo", "codigo: exceção sem motivo", "sumiu: está em publicasSemGrupo"} {
		if !strings.Contains(juntas, quer) {
			t.Errorf("faltou acusar %q em:\n%s", quer, juntas)
		}
	}
	if strings.Contains(juntas, "login") || strings.Contains(juntas, "aviso-banco-api") {
		t.Errorf("acusou o que está certo:\n%s", juntas)
	}
	if len(f) != 4 {
		t.Errorf("queria 4 faltas, vieram %d:\n%s", len(f), juntas)
	}
}

// Os grupos de SEG-41: o método e o caminho exatos (a irmã protegida /auth/codigos/canal e GET /auth/refresh ficam de fora).
func TestGruposDeAuthLeve(t *testing.T) {
	for _, c := range []struct{ metodo, caminho, quer string }{
		{"POST", "/v1/auth/refresh", "auth-renovar"},
		{"POST", "/v1/auth/refresh/", "auth-renovar"},
		{"POST", "/v1/auth/logout", "auth-leve"},
		{"GET", "/v1/auth/opcoes", "auth-leve"},
		{"GET", "/v1/auth/codigos", "auth-leve"},
		{"GET", "/v1/integracoes/retorno/mp", "integracoes-retorno"},
		{"POST", "/v1/auth/suporte/entrar", "suporte-entrar"},
		{"POST", "/v1/auth/suporte/encerrar", ""},
		{"GET", "/v1/auth/refresh", ""},
		{"POST", "/v1/auth/codigos/canal", ""},
		{"POST", "/v1/auth/opcoes", ""},
	} {
		if g := grupoLimitadoPorIP(httptest.NewRequest(c.metodo, c.caminho, nil)); g != c.quer {
			t.Errorf("%s %s: grupo %q, queria %q", c.metodo, c.caminho, g, c.quer)
		}
	}
}

// Regra 11: o teto novo não pode derrubar o uso legítimo. O refresh (uma chamada por carga de página e por aba) aguenta 10 vezes o
// teto padrão e as rotas leves 4 vezes, cada grupo com contador próprio, e o teto padrão alto do dev e do E2E vale para os dois.
func TestTetosDeAuthLeveSeguemOPadrao(t *testing.T) {
	const padrao = 3
	h := limite.IPComTetos(padrao, tetosLimiteIPDe(padrao), 60e9, grupoLimitadoPorIP)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	chamar := func(metodo, caminho string) int {
		req := httptest.NewRequest(metodo, caminho, nil)
		req.RemoteAddr = "203.0.113.7:4000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := 0; i < padrao*fatorTetoAuthRenovar; i++ {
		if c := chamar("POST", "/v1/auth/refresh"); c != 200 {
			t.Fatalf("refresh %d: %d", i+1, c)
		}
	}
	if c := chamar("POST", "/v1/auth/refresh"); c != http.StatusTooManyRequests {
		t.Fatalf("refresh acima do teto: %d", c)
	}
	for i := 0; i < padrao*fatorTetoAuthLeve; i++ {
		if c := chamar("GET", "/v1/auth/opcoes"); c != 200 {
			t.Fatalf("opcoes %d: %d (o contador do refresh vazou para o auth-leve?)", i+1, c)
		}
	}
	if c := chamar("GET", "/v1/auth/opcoes"); c != http.StatusTooManyRequests {
		t.Fatalf("opcoes acima do teto: %d", c)
	}
	if c := chamar("GET", "/v1/auth/codigos"); c != http.StatusTooManyRequests {
		t.Fatalf("codigos divide o contador do auth-leve: %d", c)
	}
	if got := tetosLimiteIPDe(100000); got["mcp"] != limiteIPMCPPorMin || got["auth-renovar"] != 100000*fatorTetoAuthRenovar {
		t.Fatalf("tetos com padrão do E2E: %v", got)
	}
}

// SEG-42: os dois webhooks de provedor têm grupo e teto próprios; o resto de /publico/ segue no grupo geral.
func TestGrupoWebhooksProvedor(t *testing.T) {
	for _, c := range []struct{ metodo, caminho, quer string }{
		{"POST", "/v1/publico/whatsapp/evolution", "webhooks-provedor"},
		{"POST", "/v1/publico/whatsapp/evolution/", "webhooks-provedor"},
		{"POST", "/v1/publico/email/brevo-webhook", "webhooks-provedor"},
		{"POST", "/v1/publico/integracoes/mp-point", "webhooks-provedor"},
		{"GET", "/v1/publico/whatsapp/evolution", "publico"},
		{"GET", "/v1/publico/email/brevo-webhook", "publico"},
		{"POST", "/v1/publico/email/outro", "publico"},
		{"GET", "/v1/publico/abc123", "publico"},
	} {
		if g := grupoLimitadoPorIP(httptest.NewRequest(c.metodo, c.caminho, nil)); g != c.quer {
			t.Errorf("%s %s: grupo %q, queria %q", c.metodo, c.caminho, g, c.quer)
		}
	}
}

// Regra 11: o webhook que dava 429 aos 31 por minuto passa a aceitar até o teto novo; a rota pública geral continua no padrão e os
// dois grupos contam à parte.
func TestTetoWebhooksProvedor(t *testing.T) {
	const padrao = 30
	if got := tetosLimiteIPDe(padrao)["webhooks-provedor"]; got <= padrao || got != padrao*fatorTetoWebhooksProvedor {
		t.Fatalf("teto dos webhooks %d com padrão %d", got, padrao)
	}
	if got := tetosLimiteIPDe(100000)["webhooks-provedor"]; got != 100000*fatorTetoWebhooksProvedor {
		t.Fatalf("teto dos webhooks com padrão do E2E: %d", got)
	}
	h := limite.IPComTetos(padrao, tetosLimiteIPDe(padrao), 60e9, grupoLimitadoPorIP)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	chamar := func(metodo, caminho string) int {
		req := httptest.NewRequest(metodo, caminho, nil)
		req.RemoteAddr = "203.0.113.9:4000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := 0; i < padrao+10; i++ { // passa da 31ª e da 40ª: no grupo geral já teria dado 429
		if c := chamar("POST", "/v1/publico/email/brevo-webhook"); c != 200 {
			t.Fatalf("brevo %d: %d", i+1, c)
		}
	}
	if c := chamar("POST", "/v1/publico/whatsapp/evolution"); c != 200 {
		t.Fatalf("evolution: %d (as duas rotas dividem o grupo, 41ª chamada de 1200)", c)
	}
	for i := 0; i < padrao; i++ {
		if c := chamar("GET", "/v1/publico/abc123"); c != 200 {
			t.Fatalf("publico %d: %d (o contador dos webhooks vazou para o grupo geral?)", i+1, c)
		}
	}
	if c := chamar("GET", "/v1/publico/abc123"); c != http.StatusTooManyRequests {
		t.Fatalf("publico acima do teto padrão: %d", c)
	}
}
