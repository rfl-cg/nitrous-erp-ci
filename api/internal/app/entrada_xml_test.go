package app_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/entradaxml"
	"nitrous/api/internal/platform/config"
)

// CON-10: XML de compras encaminhado por e-mail. O «Worker falso» abaixo faz o que o script do Cloudflare faz: assina o corpo e chama
// POST /v1/entrada/xml com o e-mail já separado.

const segredoEntradaXML = "segredo-de-teste-da-entrada-xml-0123456789"

func setupEntradaXML(t *testing.T) *harness {
	t.Helper()
	arq := filepath.Join(t.TempDir(), "entrada-xml.segredo")
	if err := os.WriteFile(arq, []byte(segredoEntradaXML+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return setupCfg(t, func(c *config.Config) { c.EntradaXMLSegredoArquivo = arq })
}

type emailFalso struct {
	Para, De, Assunto, MensagemID, DMARC string
	Anexos                               map[string][]byte // nome → conteúdo (a ordem não importa)
}

func (e emailFalso) corpo() []byte {
	var anexos []map[string]string
	for n, b := range e.Anexos {
		anexos = append(anexos, map[string]string{"nome": n, "conteudo_base64": base64.StdEncoding.EncodeToString(b)})
	}
	b, _ := json.Marshal(map[string]any{"para": e.Para, "de": e.De, "assunto": e.Assunto, "mensagem_id": e.MensagemID, "dmarc": e.DMARC, "anexos": anexos})
	return b
}

// enviarWorker assina e envia. carimbo vazio = agora; assinatura vazia = a correta.
func enviarWorker(t *testing.T, h *harness, e emailFalso, carimbo, assinatura string) resp {
	t.Helper()
	corpo := e.corpo()
	if carimbo == "" {
		carimbo = strconv.FormatInt(time.Now().Unix(), 10)
	}
	if assinatura == "" {
		assinatura = entradaxml.Assinar([]byte(segredoEntradaXML), carimbo, corpo)
	}
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/v1/entrada/xml", bytes.NewReader(corpo))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(entradaxml.CabecalhoCarimbo, carimbo)
	req.Header.Set(entradaxml.CabecalhoAssinatura, assinatura)
	return h.anon().send(req)
}

func enderecoDe(t *testing.T, c *client) string {
	t.Helper()
	var o struct {
		Endereco *struct {
			Endereco string `json:"endereco"`
		} `json:"endereco"`
	}
	r := c.do("GET", "/v1/fiscal/entrada-xml", nil)
	expect(t, r, 200)
	r.JSON(&o)
	if o.Endereco == nil {
		return ""
	}
	return o.Endereco.Endereco
}

func zipMapa(t *testing.T, arqs map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for n, b := range arqs {
		f, err := w.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		f.Write(b)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func totalNotasCompras(t *testing.T, c *client) int {
	t.Helper()
	var lista struct{ Total int }
	r := c.do("GET", "/v1/fiscal/notas-compras", nil)
	expect(t, r, 200)
	r.JSON(&lista)
	return lista.Total
}

func TestEntradaXMLPontaAPonta(t *testing.T) {
	h := setupEntradaXML(t)
	c, _ := h.empresa("Entrada XML")
	montarFiscal(t, c)
	if enderecoDe(t, c) != "" {
		t.Fatal("o endereço não deveria existir antes de gerar")
	}
	expect(t, c.do("POST", "/v1/fiscal/entrada-xml/endereco", nil), 200)
	end := enderecoDe(t, c)
	if !strings.HasPrefix(end, "xml-") || !strings.HasSuffix(end, "@entrada.nitrouserp.com") {
		t.Fatalf("endereço: %q", end)
	}

	nfe := xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 8101, true)

	// lista de remetentes vazia: nada importa direto, tudo espera conferência (descartar não importa)
	vazia := enviarWorker(t, h, emailFalso{Para: end, De: "vendas@fornecedor.test", MensagemID: "<w0@x>", Anexos: map[string][]byte{"n.xml": nfe}}, "", "")
	expect(t, vazia, 200)
	if vazia.M()["estado"] != "aguardando_confirmacao" || totalNotasCompras(t, c) != 0 {
		t.Fatalf("lista vazia deveria esperar conferência: %s", vazia.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/entrada-xml/mensagens/"+vazia.M()["id"].(string)+"/descartar", nil), 204)
	expect(t, c.do("PUT", "/v1/fiscal/entrada-xml/remetentes", map[string]any{"remetentes": []string{"@fornecedor.test"}}), 200)
	email := emailFalso{Para: end, De: "Vendas <vendas@fornecedor.test>", Assunto: "Sua nota", MensagemID: "<a1@fornecedor.test>",
		Anexos: map[string][]byte{"nota.xml": nfe, "danfe.pdf": []byte("%PDF-1.4")}}

	// assinatura errada, carimbo velho e carimbo de futuro: recusados, nada entra
	expect(t, enviarWorker(t, h, email, "", "00"+strings.Repeat("ab", 31)), 401)
	velho := strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10)
	expect(t, enviarWorker(t, h, email, velho, entradaxml.Assinar([]byte(segredoEntradaXML), velho, email.corpo())), 401)
	futuro := strconv.FormatInt(time.Now().Add(10*time.Minute).Unix(), 10)
	expect(t, enviarWorker(t, h, email, futuro, entradaxml.Assinar([]byte(segredoEntradaXML), futuro, email.corpo())), 401)
	expect(t, enviarWorker(t, h, email, "abc", "zz"), 401)
	if totalNotasCompras(t, c) != 0 {
		t.Fatal("chamada recusada importou nota")
	}

	// e-mail certo: a NF-e entra, o PDF é ignorado
	r := enviarWorker(t, h, email, "", "")
	expect(t, r, 200)
	m := r.M()
	if m["estado"] != "importada" || m["importadas"] != float64(1) || m["remetente_mascarado"] != "ve***@for***.test" || strings.HasPrefix(fmt.Sprint(m["recebida_em"]), "0001-") {
		t.Fatalf("resultado: %s", r.Body)
	}
	if totalNotasCompras(t, c) != 1 {
		t.Fatal("a nota deveria estar em Notas de compras")
	}
	// o Worker reenvia o mesmo e-mail (mesmo Message-ID): mesma resposta, nada novo
	r2 := enviarWorker(t, h, email, "", "")
	expect(t, r2, 200)
	if r2.M()["id"] != m["id"] || totalNotasCompras(t, c) != 1 {
		t.Fatalf("reenvio criou algo: %s", r2.Body)
	}
	// a mesma nota num e-mail novo (e dentro de um .zip) importa uma vez só
	email.MensagemID = "<a2@fornecedor.test>"
	email.Anexos = map[string][]byte{"notas.zip": zipMapa(t, map[string][]byte{"dentro/nota.xml": nfe})}
	r3 := enviarWorker(t, h, email, "", "")
	expect(t, r3, 200)
	if r3.M()["duplicadas"] != float64(1) || r3.M()["importadas"] != float64(0) || totalNotasCompras(t, c) != 1 {
		t.Fatalf("mesma nota duas vezes: %s", r3.Body)
	}

	// NFS-e tomada e CT-e (sem parser: «não suportado»)
	nfse := xmlNFSeTeste("22333444000181", "Beta Consultoria Ltda", cnpjLoja, "Mercado Fiscal Ltda", 601, 9, 1, "100.00")
	email.MensagemID = "<a3@fornecedor.test>"
	email.Anexos = map[string][]byte{"servico.xml": nfse, "cte.xml": []byte(`<cteProc xmlns="http://www.portalfiscal.inf.br/cte"><CTe/></cteProc>`)}
	r4 := enviarWorker(t, h, email, "", "")
	expect(t, r4, 200)
	if r4.M()["estado"] != "parcial" || r4.M()["importadas"] != float64(1) || r4.M()["nao_suportados"] != float64(1) {
		t.Fatalf("NFS-e e CT-e: %s", r4.Body)
	}
	if totalNotasCompras(t, c) != 2 {
		t.Fatal("a NFS-e tomada deveria entrar em Notas de compras")
	}

	// anexos maliciosos: DTD com entidades (bomba), zip com caminho «..», zip com itens demais, zip que não é zip, arquivo que não abre
	bomba := []byte(`<?xml version="1.0"?><!DOCTYPE l [<!ENTITY a "aaaaaaaaaa"><!ENTITY b "&a;&a;&a;&a;&a;&a;&a;&a;&a;&a;">]><nfeProc>&b;&b;&b;</nfeProc>`)
	muitos := map[string][]byte{}
	for i := 0; i < 1100; i++ {
		muitos[fmt.Sprintf("n%d.xml", i)] = []byte("<a/>")
	}
	email.MensagemID = "<a4@fornecedor.test>"
	email.Anexos = map[string][]byte{
		"bomba.xml":    bomba,
		"caminho.zip":  zipMapa(t, map[string][]byte{"../../etc/passwd.xml": []byte("<a/>"), "/abs/x.xml": []byte("<a/>"), "script.sh": []byte("rm -rf /")}),
		"muitos.zip":   zipMapa(t, muitos),
		"falso.zip":    []byte("PK\x03\x04lixo"),
		"grande.xml":   append([]byte("<a>"), bytes.Repeat([]byte("x"), 6<<20)...),
		"vazio.xml":    {},
		"cabecalho.js": []byte("alert(1)"),
	}
	r5 := enviarWorker(t, h, email, "", "")
	expect(t, r5, 200)
	if r5.M()["estado"] != "erro" || r5.M()["importadas"] != float64(0) || totalNotasCompras(t, c) != 2 {
		t.Fatalf("anexos maliciosos: %s", r5.Body)
	}
	var maliciosos entradaxml.EntradaXMLMensagem
	r5.JSON(&maliciosos)
	for _, d := range maliciosos.Detalhes { // o nome da entrada do .zip é só rótulo: nada vira caminho em disco e nada entra
		if d.Status == "importada" || d.Status == "duplicada" {
			t.Fatalf("anexo malicioso não deveria importar: %+v", d)
		}
	}

	// código errado, código inexistente e código girado respondem igual
	desconhecido := emailFalso{Para: "xml-aaaaaaaaaaaaaaaa@entrada.nitrouserp.com", De: "x@y.test", MensagemID: "<z@y.test>"}
	rd := enviarWorker(t, h, desconhecido, "", "")
	expect(t, rd, 404)
	expect(t, enviarWorker(t, h, emailFalso{Para: "qualquer@entrada.nitrouserp.com", De: "x@y.test"}, "", ""), 404)
	antigo := end
	expect(t, c.do("POST", "/v1/fiscal/entrada-xml/endereco", nil), 200)
	novo := enderecoDe(t, c)
	if novo == antigo {
		t.Fatal("o código deveria ter girado")
	}
	email.MensagemID = "<a5@fornecedor.test>"
	email.Para, email.Anexos = antigo, map[string][]byte{"nota.xml": xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 8102, true)}
	rg := enviarWorker(t, h, email, "", "")
	expect(t, rg, 404)
	if !bytes.Equal(normalizaTitulo(rg.Body), normalizaTitulo(rd.Body)) || totalNotasCompras(t, c) != 2 {
		t.Fatalf("código girado difere do inexistente:\n%s\n%s", rg.Body, rd.Body)
	}
	email.Para = novo
	expect(t, enviarWorker(t, h, email, "", ""), 200)
	if totalNotasCompras(t, c) != 3 {
		t.Fatal("o código novo deveria funcionar")
	}

	// remetentes confiáveis: fora da lista a nota espera confirmação
	expect(t, c.do("PUT", "/v1/fiscal/entrada-xml/remetentes", map[string]any{"remetentes": []string{"@Fornecedor.test", "outro@loja.test"}}), 200)
	expect(t, c.do("PUT", "/v1/fiscal/entrada-xml/remetentes", map[string]any{"remetentes": []string{"sem-arroba"}}), 422)
	nova := xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 8103, true)
	dentro := enviarWorker(t, h, emailFalso{Para: novo, De: "Compras <compras@fornecedor.test>", MensagemID: "<b1@x>", Anexos: map[string][]byte{"n.xml": xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 8104, true)}}, "", "")
	expect(t, dentro, 200)
	if dentro.M()["estado"] != "importada" {
		t.Fatalf("remetente da lista: %s", dentro.Body)
	}
	fora := enviarWorker(t, h, emailFalso{Para: novo, De: "golpe@outro.test", MensagemID: "<b2@x>", Anexos: map[string][]byte{"n.xml": nova}}, "", "")
	expect(t, fora, 200)
	if fora.M()["estado"] != "aguardando_confirmacao" || totalNotasCompras(t, c) != 4 {
		t.Fatalf("fora da lista: %s", fora.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/entrada-xml/mensagens/"+fora.M()["id"].(string)+"/confirmar", nil), 200)
	if totalNotasCompras(t, c) != 5 {
		t.Fatal("a confirmação deveria importar a nota")
	}
	expect(t, c.do("POST", "/v1/fiscal/entrada-xml/mensagens/"+fora.M()["id"].(string)+"/confirmar", nil), 409)
	foraDescarta := enviarWorker(t, h, emailFalso{Para: novo, De: "golpe@outro.test", MensagemID: "<b3@x>", Anexos: map[string][]byte{"n.xml": xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 8105, true)}}, "", "")
	expect(t, foraDescarta, 200)
	expect(t, c.do("POST", "/v1/fiscal/entrada-xml/mensagens/"+foraDescarta.M()["id"].(string)+"/descartar", nil), 204)
	// remetente da lista, mas NF-e sem protocolo, ou DMARC reprovado: a mensagem inteira espera
	semProtocolo := enviarWorker(t, h, emailFalso{Para: novo, De: "compras@fornecedor.test", MensagemID: "<p1@x>", Anexos: map[string][]byte{"n.xml": xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 8106, false)}}, "", "")
	expect(t, semProtocolo, 200)
	dmarcFalha := enviarWorker(t, h, emailFalso{Para: novo, De: "compras@fornecedor.test", MensagemID: "<p2@x>", DMARC: "fail", Anexos: map[string][]byte{"n.xml": xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 8107, true)}}, "", "")
	expect(t, dmarcFalha, 200)
	if semProtocolo.M()["estado"] != "aguardando_confirmacao" || dmarcFalha.M()["estado"] != "aguardando_confirmacao" || totalNotasCompras(t, c) != 5 {
		t.Fatalf("sem protocolo ou DMARC fail deveria esperar: %s | %s", semProtocolo.Body, dmarcFalha.Body)
	}
	dmarcOk := enviarWorker(t, h, emailFalso{Para: novo, De: "compras@fornecedor.test", MensagemID: "<p3@x>", DMARC: "pass", Anexos: map[string][]byte{"n.xml": xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 8108, true)}}, "", "")
	expect(t, dmarcOk, 200)
	if dmarcOk.M()["estado"] != "importada" || totalNotasCompras(t, c) != 6 {
		t.Fatalf("DMARC pass da lista: %s", dmarcOk.Body)
	}
	// sem Message-ID: o mesmo corpo reenviado vale uma vez só (dedupe pelo sha256 do corpo)
	sem := emailFalso{Para: novo, De: "golpe@outro.test", Anexos: map[string][]byte{"n.xml": xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 8109, true)}}
	s1, s2 := enviarWorker(t, h, sem, "", ""), enviarWorker(t, h, sem, "", "")
	expect(t, s1, 200)
	expect(t, s2, 200)
	if s1.M()["id"] != s2.M()["id"] {
		t.Fatalf("sem Message-ID duplicou: %s | %s", s1.Body, s2.Body)
	}
	if totalNotasCompras(t, c) != 6 { // as 6 de antes: o que foi descartado ou espera conferência não entra
		t.Fatal("descartar não importa")
	}

	// histórico: remetente só mascarado
	var hist struct {
		Items []map[string]any
		Total int
	}
	rh := c.do("GET", "/v1/fiscal/entrada-xml/mensagens", nil)
	expect(t, rh, 200)
	rh.JSON(&hist)
	if hist.Total < 10 || strings.Contains(string(rh.Body), "vendas@fornecedor.test") || strings.Contains(string(rh.Body), "golpe@outro.test") {
		t.Fatalf("histórico: %s", rh.Body)
	}

	// o resultado chega ao sino
	entregaTudo(t, h)
	var achou bool
	for _, n := range notifs(t, c, "").Items {
		if n.Aviso == "entrada_xml" && n.Link == "/fiscal/notas-compras" {
			achou = true
		}
	}
	if !achou {
		t.Fatal("faltou o aviso no sino")
	}

	// MCP: leitura do endereço e do histórico
	s := h.sessaoMCPNome(t, c, "Agente XML", "mcp:read")
	for _, nome := range []string{"consultar_entrada_xml", "listar_entrada_xml_mensagens"} {
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %v", nome, err, res)
		}
	}
}

// normalizaTitulo tira o que muda de uma resposta de erro para outra (nada, hoje) e deixa só o corpo para comparar.
func normalizaTitulo(b []byte) []byte {
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return b
	}
	delete(m, "instance")
	delete(m, "request_id")
	out, _ := json.Marshal(m)
	return out
}

func TestEntradaXMLRotaDesligadaSemSegredo(t *testing.T) {
	h := setup(t)
	r := enviarWorker(t, h, emailFalso{Para: "xml-aaaaaaaaaaaaaaaa@entrada.nitrouserp.com"}, "", "")
	expect(t, r, 404)
	// a tela não oferece o que não funcionaria: ativo falso e nada de gerar endereço
	c, _ := h.empresa("Entrada XML Desligada")
	cfg := c.do("GET", "/v1/fiscal/entrada-xml", nil)
	expect(t, cfg, 200)
	if cfg.M()["ativo"] != false {
		t.Fatalf("sem segredo, ativo deveria ser falso: %s", cfg.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/entrada-xml/endereco", nil), 409)
}

// Quem só alcança outra loja não vê, confirma nem descarta o que chegou na loja do endereço, nem mexe no endereço dela.
func TestEntradaXMLRestricaoDeLoja(t *testing.T) {
	h := setupEntradaXML(t)
	x := novoCenarioLojas(t, h, "Entrada XML Lojas")
	expect(t, x.admin.do("POST", "/v1/fiscal/entrada-xml/endereco", nil), 200)
	m := enviarWorker(t, h, emailFalso{Para: enderecoDe(t, x.admin), De: "a@b.test", Assunto: "Nota", MensagemID: "<r@x>",
		Anexos: map[string][]byte{"n.xml": xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 8501, true)}}, "", "")
	expect(t, m, 200)
	id := m.M()["id"].(string)

	soB := usuarioComLojas(t, h, x.admin, "So B Entrada", []string{"fiscal.*"}, []string{x.lojaB})
	hist := soB.do("GET", "/v1/fiscal/entrada-xml/mensagens", nil)
	expect(t, hist, 200)
	if hist.M()["total"] != float64(0) {
		t.Fatalf("o histórico da outra loja apareceu: %s", hist.Body)
	}
	expect(t, soB.do("POST", "/v1/fiscal/entrada-xml/mensagens/"+id+"/confirmar", nil), 403)
	expect(t, soB.do("POST", "/v1/fiscal/entrada-xml/mensagens/"+id+"/descartar", nil), 403)
	expect(t, soB.do("POST", "/v1/fiscal/entrada-xml/endereco", nil), 403)
	expect(t, soB.do("PUT", "/v1/fiscal/entrada-xml/remetentes", map[string]any{"remetentes": []string{"@golpe.test"}}), 403)
	// as recusas não mudaram nada: a dona continua podendo decidir
	expect(t, x.admin.do("POST", "/v1/fiscal/entrada-xml/mensagens/"+id+"/descartar", nil), 204)
}

func TestEntradaXMLArquivoDeSegredoAbertoDemais(t *testing.T) {
	arq := filepath.Join(t.TempDir(), "s")
	if err := os.WriteFile(arq, []byte(segredoEntradaXML), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := config.LerSegredoArquivo(arq); err == nil {
		t.Fatal("arquivo com modo 0644 deveria ser recusado")
	}
	if err := os.Chmod(arq, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.LerSegredoArquivo(arq); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(arq, []byte("curto"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.LerSegredoArquivo(arq); err == nil {
		t.Fatal("segredo curto deveria ser recusado")
	}
}

// Rate limit por endereço: depois de 60 e-mails por hora no mesmo código, 429.
func TestEntradaXMLLimitePorEndereco(t *testing.T) {
	h := setupEntradaXML(t)
	c, _ := h.empresa("Entrada XML Limite")
	expect(t, c.do("POST", "/v1/fiscal/entrada-xml/endereco", nil), 200)
	end := enderecoDe(t, c)
	var ultimo int
	for i := 0; i < 62; i++ {
		ultimo = enviarWorker(t, h, emailFalso{Para: end, De: "a@b.test", MensagemID: fmt.Sprintf("<l%d@x>", i)}, "", "").Status
	}
	if ultimo != 429 {
		t.Fatalf("esperava 429 depois do teto, veio %d", ultimo)
	}
}

func TestIsolamentoEntradaXML(t *testing.T) {
	h := setupEntradaXML(t)
	a, emailA := h.empresa("Entrada XML Iso A")
	b, emailB := h.empresa("Entrada XML Iso B")
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	montarFiscal(t, a)
	expect(t, a.do("POST", "/v1/fiscal/entrada-xml/endereco", nil), 200)
	expect(t, a.do("PUT", "/v1/fiscal/entrada-xml/remetentes", map[string]any{"remetentes": []string{"so@a.test"}}), 200)
	m := enviarWorker(t, h, emailFalso{Para: enderecoDe(t, a), De: "x@fora.test", MensagemID: "<i1@x>", Anexos: map[string][]byte{"n.xml": xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 8201, true)}}, "", "")
	expect(t, m, 200)
	idMsg := m.M()["id"].(string)

	if enderecoDe(t, b) != "" {
		t.Fatal("a empresa B não deveria ver o endereço da A")
	}
	for _, tabela := range []string{"entrada_xml_enderecos", "entrada_xml_mensagens", "entrada_xml_anexos"} {
		txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return fmt.Errorf("a empresa B enxerga %d linha(s) de %s da empresa A", n, tabela)
			}
			return nil
		})
	}
	txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO entrada_xml_enderecos (id, tenant_id, loja_id, codigo) SELECT gen_random_uuid(), $1, id, 'bbbbbbbbbbbbbbbb' FROM lojas LIMIT 1`, tA); err == nil {
			return fmt.Errorf("a empresa B gravou um endereço com o tenant da A")
		}
		return nil
	})
	expect(t, b.do("POST", "/v1/fiscal/entrada-xml/mensagens/"+idMsg+"/confirmar", nil), 404)
	expect(t, b.do("POST", "/v1/fiscal/entrada-xml/mensagens/"+idMsg+"/descartar", nil), 409)
	var hist struct{ Total int }
	rh := b.do("GET", "/v1/fiscal/entrada-xml/mensagens", nil)
	expect(t, rh, 200)
	rh.JSON(&hist)
	if hist.Total != 0 || totalNotasCompras(t, b) != 0 {
		t.Fatal("a empresa B vê dados da A")
	}
	// a B gera o próprio endereço e a A continua com o dela
	expect(t, b.do("POST", "/v1/fiscal/entrada-xml/endereco", nil), 200)
	if enderecoDe(t, a) == enderecoDe(t, b) {
		t.Fatal("endereços iguais")
	}
	_ = uuid.Nil
}

// Antes de ler o corpo: sem carimbo, sem assinatura em hexadecimal ou sem Content-Length a chamada é recusada.
func TestEntradaXMLPreCorpo(t *testing.T) {
	h := setupEntradaXML(t)
	post := func(cab map[string]string, comTamanho bool) int {
		corpo := []byte(`{"para":"x"}`)
		var r *http.Request
		if comTamanho {
			r, _ = http.NewRequest(http.MethodPost, h.srv.URL+"/v1/entrada/xml", bytes.NewReader(corpo))
		} else {
			r, _ = http.NewRequest(http.MethodPost, h.srv.URL+"/v1/entrada/xml", io.NopCloser(bytes.NewReader(corpo)))
		}
		r.Header.Set("Content-Type", "application/json")
		for k, v := range cab {
			r.Header.Set(k, v)
		}
		return h.anon().send(r).Status
	}
	agora := strconv.FormatInt(time.Now().Unix(), 10)
	boa := entradaxml.Assinar([]byte(segredoEntradaXML), agora, []byte(`{"para":"x"}`))
	if post(nil, true) != 401 || post(map[string]string{entradaxml.CabecalhoCarimbo: agora}, true) != 401 ||
		post(map[string]string{entradaxml.CabecalhoCarimbo: agora, entradaxml.CabecalhoAssinatura: "nao-hex"}, true) != 401 {
		t.Fatal("sem carimbo ou assinatura válidos deveria dar 401")
	}
	if got := post(map[string]string{entradaxml.CabecalhoCarimbo: agora, entradaxml.CabecalhoAssinatura: boa}, false); got != 411 {
		t.Fatalf("sem Content-Length esperava 411, veio %d", got)
	}
}

// Teto do que espera conferência por endereço (mensagens e bytes): acima dele, 429.
func TestEntradaXMLTetoPendentes(t *testing.T) {
	h := setupEntradaXML(t)
	c, _ := h.empresa("Entrada XML Teto")
	expect(t, c.do("POST", "/v1/fiscal/entrada-xml/endereco", nil), 200)
	end := enderecoDe(t, c)
	h.app.EntradaXML.ComTetos(3, 1<<20)
	nota := func(i int) emailFalso {
		return emailFalso{Para: end, De: "a@b.test", MensagemID: fmt.Sprintf("<t%d@x>", i), Anexos: map[string][]byte{"n.xml": xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 8300+i, true)}}
	}
	for i := 0; i < 3; i++ {
		expect(t, enviarWorker(t, h, nota(i), "", ""), 200)
	}
	expect(t, enviarWorker(t, h, nota(3), "", ""), 429)
	// liberar uma vaga (descartar) reabre
	var hist struct{ Items []map[string]any }
	c.do("GET", "/v1/fiscal/entrada-xml/mensagens", nil).JSON(&hist)
	expect(t, c.do("POST", "/v1/fiscal/entrada-xml/mensagens/"+hist.Items[0]["id"].(string)+"/descartar", nil), 204)
	expect(t, enviarWorker(t, h, nota(4), "", ""), 200)
	// teto de bytes
	h.app.EntradaXML.ComTetos(50, 3000)
	grande := emailFalso{Para: end, De: "a@b.test", MensagemID: "<grande@x>", Anexos: map[string][]byte{"n.xml": append([]byte("<a>"), bytes.Repeat([]byte("x"), 5000)...)}}
	expect(t, enviarWorker(t, h, grande, "", ""), 429)
}

// Rotina de retenção: o que espera conferência há mais de 14 dias é descartado e os anexos saem; o recente fica.
func TestEntradaXMLRetencaoDePendentes(t *testing.T) {
	h := setupEntradaXML(t)
	c, _ := h.empresa("Entrada XML Retencao")
	expect(t, c.do("POST", "/v1/fiscal/entrada-xml/endereco", nil), 200)
	end := enderecoDe(t, c)
	velha := enviarWorker(t, h, emailFalso{Para: end, De: "a@b.test", MensagemID: "<v@x>", Anexos: map[string][]byte{"n.xml": xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 8401, true)}}, "", "")
	nova := enviarWorker(t, h, emailFalso{Para: end, De: "a@b.test", MensagemID: "<n@x>", Anexos: map[string][]byte{"n.xml": xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 8402, true)}}, "", "")
	expect(t, velha, 200)
	expect(t, nova, 200)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE entrada_xml_mensagens SET recebida_em = now() - interval '15 days' WHERE id = $1`, velha.M()["id"]); err != nil {
		t.Fatal(err)
	}
	n, err := h.app.EntradaXML.Purgar(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("purgou %d (%v), esperava 1", n, err)
	}
	if contar(t, h, `SELECT count(*) FROM entrada_xml_mensagens WHERE id = $1 AND estado = 'descartada'`, velha.M()["id"]) != 1 ||
		contar(t, h, `SELECT count(*) FROM entrada_xml_anexos WHERE mensagem_id = $1`, velha.M()["id"]) != 0 ||
		contar(t, h, `SELECT count(*) FROM entrada_xml_anexos WHERE mensagem_id = $1`, nova.M()["id"]) != 1 {
		t.Fatal("a velha deveria sair com os anexos e a nova ficar")
	}
}
