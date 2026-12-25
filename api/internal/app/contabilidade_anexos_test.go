package app_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// CT-09: anexo na pendência dos dois lados (motor de anexos comum) e o aviso no sino da empresa com o que o contador faz.
func TestContabilidadePendenciaAnexoESino(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Contab Anexo")
	tenant := ctTenant(t, h, "Contab Anexo")
	ym, _ := mesCT()
	ct, _, _ := aceitarConvite(t, h, ctConvite(t, h, c, "Contador Anexo", emailContador("anexo"), todosEscopos), senhaContador, true)
	ce := abrirEmpresa(t, ct, tenant)

	sino := func() []string {
		t.Helper()
		rows, err := h.db.Sys.Query(context.Background(), `SELECT texto FROM notificacoes WHERE tenant_id = $1 AND aviso = 'pendencia_contador' ORDER BY ocorrida_em, id`, tenant)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}

	r := ce.do("POST", "/v1/contador/pendencias", map[string]any{"competencia": ym, "tipo": "documento", "titulo": "Enviar o contrato"})
	expect(t, r, 200)
	pid := r.M()["id"].(string)
	if len(r.M()["anexos"].([]any)) != 0 {
		t.Fatalf("sem anexos: %s", r.Body)
	}
	if s := sino(); len(s) != 1 || !strings.Contains(s[0], "abriu uma pendência") {
		t.Fatalf("sino da abertura: %v", s)
	}
	base := "/v1/contador/pendencias/" + pid + "/anexos"
	doContador := ce.upload(base, "modelo.pdf", []byte("%PDF-1.4 do contador"))
	expect(t, doContador, 201)
	if s := sino(); len(s) != 2 || !strings.Contains(s[1], "modelo.pdf") {
		t.Fatalf("sino do anexo: %v", s)
	}

	// a empresa anexa pela rota comum; isso não toca o sino dela
	genericas := "/v1/anexos?entidade=contab_pendencia&entidade_id=" + pid
	daEmpresa := c.upload(genericas, "contrato.pdf", []byte("%PDF-1.4 da empresa"))
	expect(t, daEmpresa, 201)
	if s := sino(); len(s) != 2 {
		t.Fatalf("o anexo da empresa não avisa a própria empresa: %v", s)
	}

	// os dois lados veem os dois arquivos e baixam
	var lista []struct {
		Anexos []struct{ ID, Nome string }
	}
	c.do("GET", "/v1/contabilidade/pendencias", nil).JSON(&lista)
	if len(lista) != 1 || len(lista[0].Anexos) != 2 || lista[0].Anexos[0].Nome != "modelo.pdf" || lista[0].Anexos[1].Nome != "contrato.pdf" {
		t.Fatalf("anexos da pendência: %+v", lista)
	}
	for _, a := range lista[0].Anexos {
		baixado := ce.do("GET", base+"/"+a.ID, nil)
		expect(t, baixado, 200)
		if !bytes.HasPrefix(baixado.Body, []byte("%PDF-1.4")) {
			t.Fatalf("download do contador: %q", baixado.Body)
		}
		expect(t, c.do("GET", "/v1/anexos/"+a.ID, nil), 200)
		// ninguém exclui: o anexo é parte da conversa
		expect(t, c.do("DELETE", "/v1/anexos/"+a.ID, nil), 409)
	}

	// o contador não baixa anexo que não é daquela pendência (o id de outro registro), nem usa as rotas da empresa
	cli := novoCliente(t, c, "Cliente do Anexo", nil)
	outro := c.upload("/v1/anexos?entidade=cliente&entidade_id="+cli, "rg.pdf", []byte("%PDF-1.4 pessoal"))
	expect(t, outro, 201)
	expect(t, ce.do("GET", base+"/"+outro.M()["id"].(string), nil), 404)
	expect(t, ce.do("GET", "/v1/anexos/"+outro.M()["id"].(string), nil), 403)
	expect(t, c.do("GET", base+"/"+lista[0].Anexos[0].ID, nil), 403)

	// outra empresa não enxerga a pendência nem o arquivo
	b, _ := h.empresa("Contab Anexo B")
	expect(t, b.do("GET", genericas, nil), 404)
	expect(t, b.upload(genericas, "x.pdf", []byte("%PDF-1.4 x")), 404)
	expect(t, b.do("GET", "/v1/anexos/"+lista[0].Anexos[0].ID, nil), 404)

	// só documento (PDF e imagem), dos dois lados, conferido pelo conteúdo; o download sai pela regra comum de anexo
	for _, nome := range []string{"pagina.pdf", "pagina.html"} {
		expect(t, ce.upload(base, nome, []byte("<!DOCTYPE html><script>alert(1)</script>")), 422)
		expect(t, c.upload(genericas, nome, []byte("<!DOCTYPE html><script>alert(1)</script>")), 422)
	}
	expect(t, ce.upload(base, "programa.exe", []byte("MZ\x90\x00\x03\x00\x00\x00")), 422)
	saida := ce.do("GET", base+"/"+lista[0].Anexos[0].ID, nil)
	if saida.Header.Get("Content-Security-Policy") == "" || saida.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("cabeçalhos do download do contador: %v", saida.Header)
	}

	// depois da baixa (também avisada no sino) ninguém anexa mais
	expect(t, ce.do("POST", "/v1/contador/pendencias/"+pid+"/resolver", map[string]any{}), 200)
	if s := sino(); len(s) != 3 || !strings.Contains(s[2], "deu baixa") {
		t.Fatalf("sino da baixa: %v", s)
	}
	expect(t, ce.upload(base, "tarde.pdf", []byte("%PDF-1.4")), 409)
	expect(t, c.upload(genericas, "tarde.pdf", []byte("%PDF-1.4")), 409)
}
