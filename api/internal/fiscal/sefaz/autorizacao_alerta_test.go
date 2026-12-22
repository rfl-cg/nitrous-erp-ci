package sefaz

import (
	"context"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
)

// X-29 (NT 2026.002): o cStat 120 («autorizado o uso, com alerta») é autorização como o 100 e o 150: monta o nfeProc, guarda o
// protocolo e traz os alertas (cMsg/xMsg) do infProt.
func TestAutorizacaoComAlertaCStat120(t *testing.T) {
	cli, _ := clienteOficial(t, 55, ConfigNFCe{})
	xml, chave, err := cli.AssinarNota(notaTeste())
	if err != nil {
		t.Fatal(err)
	}
	casos := []struct {
		nome, cstat, msgs string
		autorizada        bool
		alertas           []string
	}{
		{"100 autorizada sem alerta", "100", "", true, nil},
		{"150 autorizada fora do prazo", "150", "", true, nil},
		{"120 autorizada com alerta", "120", `<cMsg>3008</cMsg><xMsg>Destinatario com restricao na UF</xMsg><cMsg>3009</cMsg><xMsg>Segundo aviso</xMsg>`, true, []string{"Destinatario com restricao na UF", "Segundo aviso"}},
		{"539 rejeitada", "539", "", false, nil},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				prot := `<infProt><cStat>` + c.cstat + `</cStat><xMotivo>Motivo ` + c.cstat + `</xMotivo><chNFe>` + chave + `</chNFe><nProt>135260000000001</nProt>` + c.msgs + `</infProt>`
				corpo := `<retEnviNFe xmlns="` + namespace + `"><protNFe>` + prot + `</protNFe></retEnviNFe>`
				if strings.Contains(string(lerCorpo(r)), "consSitNFe") {
					corpo = `<retConsSitNFe xmlns="` + namespace + `"><cStat>` + c.cstat + `</cStat><xMotivo>Motivo ` + c.cstat + `</xMotivo><chNFe>` + chave + `</chNFe><protNFe>` + prot + `</protNFe></retConsSitNFe>`
				}
				fmt.Fprint(w, `<soap12:Envelope xmlns:soap12="http://www.w3.org/2003/05/soap-envelope"><soap12:Body>`+corpo+`</soap12:Body></soap12:Envelope>`)
			}))
			t.Cleanup(srv.Close)
			roots := x509.NewCertPool()
			roots.AddCert(srv.Certificate())
			urls := map[string]string{}
			for s := range servicos {
				urls[s] = srv.URL
			}
			novo, err := Novo(Config{UF: "SP", Modelo: 55, Ambiente: fiscal.Homologacao, Certificado: certificadoTeste(t), DiretorioSchemas: esquemasOficiais(t), Raizes: roots, URLs: urls})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(novo.Close)
			r, err := novo.AutorizarXML(context.Background(), notaTeste(), xml, chave)
			if err != nil {
				t.Fatal(err)
			}
			if r.Autorizada() != c.autorizada {
				t.Fatalf("Autorizada() = %v, esperado %v (cStat %s)", r.Autorizada(), c.autorizada, c.cstat)
			}
			if c.autorizada && !strings.Contains(string(r.XMLAutorizado), "<cStat>"+c.cstat+"</cStat>") {
				t.Fatalf("nfeProc não montado para o cStat %s", c.cstat)
			}
			if !c.autorizada && len(r.XMLAutorizado) != 0 {
				t.Fatal("nota rejeitada não pode gerar nfeProc")
			}
			// A consulta pela chave (conciliação, recibo) lê o mesmo protocolo.
			q, err := novo.Consultar(context.Background(), chave)
			if err != nil {
				t.Fatal(err)
			}
			if q.Autorizada() != c.autorizada || strings.Join(q.Alertas, "|") != strings.Join(c.alertas, "|") {
				t.Fatalf("consulta: autorizada=%v alertas=%q", q.Autorizada(), q.Alertas)
			}
			if strings.Join(r.Alertas, "|") != strings.Join(c.alertas, "|") {
				t.Fatalf("alertas = %q, esperado %q", r.Alertas, c.alertas)
			}
			if len(c.alertas) > 0 && !strings.Contains(r.MotivoAutorizada(), "Segundo aviso") {
				t.Fatalf("o motivo guardado não traz os alertas: %q", r.MotivoAutorizada())
			}
		})
	}
}

func lerCorpo(r *http.Request) []byte {
	b, _ := io.ReadAll(r.Body)
	return b
}
