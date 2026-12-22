package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"testing"

	"nitrous/api/internal/integracoes"
)

// SEG-11: nenhum fluxo pode deixar dado pessoal ou segredo no log (slog) nem no corpo de erro (RFC 9457).
// O teste sobe a API de verdade, roda login, cliente com CPF, venda, nota simulada, boleto, aviso do banco e um 500
// provocado, e procura no log e nas respostas de erro os valores sensíveis que ele mesmo mandou.

type logCapturado struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logCapturado) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logCapturado) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// varredura reúne o que não pode aparecer: valor literal -> rótulo.
type varredura struct {
	t        *testing.T
	proibido map[string]string
	erros    []string // corpos de resposta de erro (4xx/5xx), como vieram
}

func (v *varredura) segredo(rotulo string, valores ...string) {
	for _, x := range valores {
		if x != "" {
			v.proibido[x] = rotulo
		}
	}
}

// resposta guarda o corpo se for erro; devolve a própria resposta.
func (v *varredura) resp(r resp) resp {
	if r.Status >= 400 {
		v.erros = append(v.erros, string(r.Body))
	}
	return r
}

var (
	reEmailLog  = regexp.MustCompile(`(?i)[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}`)
	reCPFFmt    = regexp.MustCompile(`\b\d{3}\.\d{3}\.\d{3}-\d{2}\b`)
	reCNPJFmt   = regexp.MustCompile(`\b\d{2}\.\d{3}\.\d{3}/\d{4}-\d{2}\b`)
	reTelefone  = regexp.MustCompile(`\(\d{2}\)\s?9?\d{4}-\d{4}`)
	reChavePEM  = regexp.MustCompile(`-----BEGIN [A-Z ]+-----`)
	reJWTSolto  = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{5,}\b`)
	reDigitos11 = regexp.MustCompile(`\b\d{11,14}\b`)
	// reUUIDLog: o último grupo de um UUID (request_id, ids) tem 12 hex e, por sorte, às vezes só dígitos.
	reUUIDLog = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
)

// excecoes: padrões que o varredor genérico aceita, cada um com a justificativa.
// (vazio de propósito: toda exceção entra aqui com o motivo)
var excecoes = []struct {
	re     *regexp.Regexp
	motivo string
}{}

func (v *varredura) confere(origem, texto string) {
	v.t.Helper()
	for valor, rotulo := range v.proibido {
		if strings.Contains(texto, valor) {
			v.t.Errorf("%s contém %s (%q)\n--- trecho: %s", origem, rotulo, valor, trecho(texto, valor))
		}
	}
	for _, g := range []struct {
		nome string
		re   *regexp.Regexp
	}{{"e-mail", reEmailLog}, {"CPF", reCPFFmt}, {"CNPJ", reCNPJFmt}, {"telefone", reTelefone}, {"chave PEM", reChavePEM}, {"JWT", reJWTSolto}, {"documento só dígitos", reDigitos11}} {
		alvo := texto
		if g.re == reDigitos11 {
			// UUID não é documento: tira antes de procurar dígitos soltos (o resto da varredura segue igual)
			alvo = reUUIDLog.ReplaceAllString(texto, "<uuid>")
		}
		for _, m := range g.re.FindAllString(alvo, -1) {
			ok := false
			for _, e := range excecoes {
				if e.re.MatchString(m) {
					ok = true
				}
			}
			if !ok {
				v.t.Errorf("%s contém %s: %q\n--- trecho: %s", origem, g.nome, m, trecho(texto, m))
			}
		}
	}
}

func trecho(texto, achado string) string {
	i := strings.Index(texto, achado)
	if i < 0 {
		return ""
	}
	a, b := max(0, i-120), min(len(texto), i+len(achado)+120)
	return texto[a:b]
}

func TestLogSemDadosPessoaisNemSegredos(t *testing.T) {
	logs := &logCapturado{}
	antes := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(antes) })
	v := &varredura{t: t, proibido: map[string]string{}}

	const (
		cpf        = "529.982.247-25"
		cpfDigitos = "52998224725"
		telefone   = "(11) 98765-4321"
		emailPF    = "maria.privada@nitrous.test"
		senha      = "Senha-Unica-Do-Teste-9981"
		obs        = "OBSERVACAO-LIVRE-QUE-NAO-PODE-IR-AO-LOG"
	)
	v.segredo("CPF", cpf, cpfDigitos)
	v.segredo("telefone", telefone, "11987654321", "987654321")
	v.segredo("e-mail completo", emailPF)
	v.segredo("senha", senha, "senha-forte-123")
	v.segredo("corpo de requisição", obs)

	// ---- fluxo A: cadastro, login, cliente PF, venda, 500 provocado ----
	h := setup(t)
	c, emailAdmin := h.empresa("Log Sem Dados")
	v.segredo("e-mail do usuário", emailAdmin)
	v.segredo("token de acesso", c.token)
	l := v.resp(h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": emailAdmin, "senha": "senha-forte-123"}))
	expect(t, l, 200)
	v.segredo("token de acesso (login)", l.M()["access_token"].(string))
	// login errado: o corpo de erro não pode ecoar e-mail nem senha
	expect(t, v.resp(h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": emailAdmin, "senha": senha})), 401)
	expect(t, v.resp(h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": emailPF, "senha": senha})), 401)

	x := montarVendas(t, c)
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Maria Privada", "documento": cpf, "email": emailPF, "telefone": telefone, "observacoes": obs})
	expect(t, v.resp(r), 201)
	pf := r.M()["id"].(string)
	// documento inválido e duplicado: erro de validação sem eco do valor
	expect(t, v.resp(c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Outra", "documento": "111.111.111-11", "email": "outra@nitrous.test"})), 422)
	expect(t, v.resp(c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Maria Privada 2", "documento": cpf, "email": emailPF})), 422)
	expect(t, v.resp(c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Sem tipo", "email": "isso-nao-e-email"})), 422)
	expect(t, v.resp(c.do("POST", "/v1/vendas", map[string]any{"cliente_id": pf, "data": diaRelogio(0), "condicao": "sem",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})), 201)
	// corpo malformado (o decodificador não pode ecoar o texto recebido)
	req := v.resp(c.do("POST", "/v1/clientes", "{"+obs+"}"))
	if req.Status < 400 {
		t.Fatalf("corpo inválido aceito: %d", req.Status)
	}

	// 500 provocado: um gatilho no banco levanta uma exceção com o valor da linha, como faz um erro de constraint
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `CREATE OR REPLACE FUNCTION public.seg11_falha() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'falha provocada para % / % / %', NEW.email, NEW.documento, NEW.telefone; END $$`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `CREATE TRIGGER seg11_falha BEFORE INSERT ON pessoas FOR EACH ROW EXECUTE FUNCTION public.seg11_falha()`); err != nil {
		t.Fatal(err)
	}
	cai := func() {
		h.db.Sys.Exec(ctx, `DROP TRIGGER IF EXISTS seg11_falha ON pessoas`)
		h.db.Sys.Exec(ctx, `DROP FUNCTION IF EXISTS public.seg11_falha()`)
	}
	t.Cleanup(cai)
	r500 := v.resp(c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Joao Falha", "documento": "390.533.447-05", "email": "falha@nitrous.test", "telefone": "(21) 91234-5678"}))
	cai()
	if r500.Status != 500 {
		t.Fatalf("esperava 500 provocado, veio %d: %s", r500.Status, r500.Body)
	}
	v.segredo("CPF do 500", "390.533.447-05", "39053344705")
	v.segredo("e-mail do 500", "falha@nitrous.test")
	v.segredo("telefone do 500", "(21) 91234-5678")

	// ---- fluxo B: NF-e simulada (certificado A1 e senha do emissor) ----
	{
		const senhaCert = "senha-do-emissor-91"
		h2, c2, x2 := cenarioEmissao(t, "Log Nota", nil, true)
		v.segredo("senha do certificado", senhaCert)
		v.segredo("token de acesso (nota)", c2.token)
		pfx := certificadoA1(t, cnpjLoja, senhaCert)
		v.segredo("certificado A1 (base64)", base64.StdEncoding.EncodeToString(pfx)[:60])
		id := novaNFe(t, c2, x2, nil)["id"].(string)
		r := c2.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
		expect(t, v.resp(r), 200)
		v.segredo("token público da nota", r.M()["token"].(string))
		v.segredo("chave da nota", r.M()["chave"].(string))
		// senha do certificado errada: erro sem eco da senha nem do arquivo
		expect(t, v.resp(c2.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(pfx), "senha": "senha-errada-do-certificado"})), 422)
		v.segredo("senha errada do certificado", "senha-errada-do-certificado")
		expect(t, v.resp(h2.anon().do("GET", "/v1/publico/notas/"+r.M()["token"].(string)+"/danfe", nil)), 200)
	}

	// ---- fluxo C: boleto por API do banco e aviso (webhook) ----
	{
		h3 := setupInter(t)
		e := montarInter(t, h3, "Log Boleto")
		v.segredo("client_secret do banco", interSegredo)
		v.segredo("client_id do banco", interClientID)
		cert, chave := certTeste(t)
		v.segredo("certificado do banco", cert, chave, strings.TrimSpace(strings.Split(cert, "\n")[1]), strings.TrimSpace(strings.Split(chave, "\n")[1]))
		v.segredo("token de acesso (boleto)", e.c.token)
		path := e.avisoPath(t)
		segredoNoEndereco := path[strings.LastIndex(path, "/")+1:]
		v.segredo("segredo do endereço do aviso", segredoNoEndereco)
		_, bol := e.emitir(t)
		v.segredo("linha digitável", bol["linha_digitavel"].(string))
		// aviso forjado e com corpo que o servidor não entende
		expect(t, v.resp(e.aviso(t, path+"x", []map[string]any{{"codigoSolicitacao": "x"}})), 404)
		expect(t, v.resp(e.c.do("PUT", "/v1/financeiro/contas-bancarias/"+e.conta+"/api", map[string]any{"banco": "077", "ambiente": "sandbox", "client_id": interClientID, "client_secret": interSegredo,
			"certificado_pem": "não é um PEM " + obs, "chave_pem": "nem este"})), 422)
		// Credenciais nunca se imprime inteira (fmt, slog, %+v, %#v)
		cred := integracoes.Credenciais{"access_token": "TOKEN-DE-ACESSO-DO-PROVEDOR", "client_secret": interSegredo}
		slog.Info("credenciais de teste", "cred", cred, "ptr", &cred)
		v.segredo("credenciais impressas", "TOKEN-DE-ACESSO-DO-PROVEDOR")
		for _, s := range []string{fmt.Sprintf("%v", cred), fmt.Sprintf("%+v", cred), fmt.Sprintf("%#v", cred), fmt.Sprint(&cred)} {
			if strings.Contains(s, "TOKEN-DE-ACESSO") || strings.Contains(s, interSegredo) {
				t.Fatalf("Credenciais vazou no fmt: %s", s)
			}
		}
	}

	// ---- confere ----
	v.confere("log da API", logs.String())
	for i, e := range v.erros {
		var pb map[string]any
		_ = json.Unmarshal([]byte(e), &pb)
		v.confere("corpo de erro #"+string(rune('0'+i%10)), e)
	}
	if len(v.erros) < 5 || !strings.Contains(logs.String(), "msg=http") {
		t.Fatalf("a captura não pegou os fluxos: %d erros, log %d bytes", len(v.erros), len(logs.String()))
	}
	t.Logf("log: %d bytes; erros inspecionados: %d", len(logs.String()), len(v.erros))
}
