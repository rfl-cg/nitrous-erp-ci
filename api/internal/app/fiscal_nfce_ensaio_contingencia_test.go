package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
)

// Junção X-06 + X-09 na NFC-e: o ensaio do XML/assinatura antes de reservar e a substituta ainda sem XML.

// emissorOfflineRoteiro é o emissor da contingência com o ensaio da assinatura e o documento offline controláveis.
type emissorOfflineRoteiro struct {
	sefazEnvioPerdido
	assinarErro   error
	ensaios       int
	offlineFalhas int // as próximas N chamadas de PrepararOffline falham
	offline       int
}

func (f *emissorOfflineRoteiro) AssinarNota(n fiscal.Nota) ([]byte, string, error) {
	f.ensaios++
	if f.assinarErro != nil {
		return nil, "", f.assinarErro
	}
	b, k, err := sefaz.GerarXML(n)
	return append([]byte("<!--ensaio-->"), b...), k, err
}

func (f *emissorOfflineRoteiro) PrepararOffline(ctx context.Context, n fiscal.Nota) (fiscal.DocumentoContingencia, error) {
	f.offline++
	if f.offlineFalhas > 0 {
		f.offlineFalhas--
		return fiscal.DocumentoContingencia{}, errors.New("certificado indisponível para o documento offline")
	}
	return f.sefazEnvioPerdido.PrepararOffline(ctx, n)
}

func estadoContingencia(t *testing.T, h *harness) (notas, substitutas, incertas, transmitindo int) {
	t.Helper()
	err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*), count(contingencia_substituta_id), count(*) FILTER (WHERE emissao_incerta), count(*) FILTER (WHERE transmitindo_desde IS NOT NULL) FROM notas_fiscais WHERE modelo=65`).Scan(&notas, &substitutas, &incertas, &transmitindo)
	if err != nil {
		t.Fatal(err)
	}
	return
}

// Junção X-06 + X-09: o que SÓ o ensaio do XML/assinatura recusa (a nota é regular para as regras locais) volta como 422 antes de
// reservar, também na NFC-e cujo envio se perderia. Sem o ensaio, a reserva sairia, o envio cairia e a nota viraria contingência.
func TestFiscalNFCeEnsaioDoXMLBarraAntesDaContingencia(t *testing.T) {
	f := &emissorOfflineRoteiro{}
	h, c, x := cenarioEmissao(t, "NFCe Ensaio Contingencia", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408", "csc": "12345678901234567890123456789012"})), 200)
	bom := grupoICMS(t, c, "Regular", map[string]any{"situacao": "102", "origem": 0})
	r := c.do("POST", "/v1/fiscal/nfce", corpoNFCe(x, bom, "100.00"))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	f.assinarErro = errors.New("certificado fora da validade")
	for i := 0; i < 2; i++ { // a segunda tentativa prova que a primeira não reservou nada
		r = c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "certificado fora da validade") {
			t.Fatalf("o erro do ensaio precisa aparecer: %s", r.Body)
		}
		if n, s, inc, tr := estadoContingencia(t, h); n != 1 || s != 0 || inc != 0 || tr != 0 {
			t.Fatalf("nota presa ou substituta criada: notas=%d substitutas=%d incertas=%d transmitindo=%d", n, s, inc, tr)
		}
	}
	if f.autorizar.Load() != 0 || f.consultar.Load() != 0 || f.offline != 0 {
		t.Fatalf("nada deveria sair: autorizar=%d consultar=%d offline=%d", f.autorizar.Load(), f.consultar.Load(), f.offline)
	}
	if n := c.do("GET", "/v1/fiscal/nfce/"+id, nil).M(); n["status"] != "rascunho" || n["editavel"] != true || n["emissao_incerta"] != false {
		t.Fatalf("a nota não pode ficar presa: %v", n)
	}

	f.assinarErro = nil
	r = c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["forma_emissao"] != float64(9) || r.M()["id"] == id {
		t.Fatalf("esperava a substituta em contingência: %s", r.Body)
	}
}

// Junção X-06 + X-09, ramo "contingência ainda sem XML": a substituta cujo documento offline falhou é emitida de novo. O ensaio roda de
// novo (e recusa com 422 antes de reservar), mas o XML guardado é o do PrepararOffline, nunca o do ensaio.
func TestFiscalNFCeSubstitutaSemXMLRefazOffline(t *testing.T) {
	f := &emissorOfflineRoteiro{offlineFalhas: 1}
	h, c, x := cenarioEmissao(t, "NFCe Substituta Sem XML", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408", "csc": "12345678901234567890123456789012"})), 200)
	bom := grupoICMS(t, c, "Regular", map[string]any{"situacao": "102", "origem": 0})
	r := c.do("POST", "/v1/fiscal/nfce", corpoNFCe(x, bom, "100.00"))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	// o envio normal se perde, a consulta diz 217 e a substituta nasce, mas o documento offline falha
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil), 409)
	if n, s, _, _ := estadoContingencia(t, h); n != 2 || s != 1 {
		t.Fatalf("esperava a original e a substituta: notas=%d substitutas=%d", n, s)
	}
	var sub string
	var xml *string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT s.id::text, s.xml_enviado FROM notas_fiscais n JOIN notas_fiscais s ON s.id=n.contingencia_substituta_id WHERE n.id=$1`, id).Scan(&sub, &xml); err != nil {
		t.Fatal(err)
	}
	if xml != nil {
		t.Fatalf("a substituta ainda não tem documento offline: %q", *xml)
	}
	if f.offline != 1 {
		t.Fatalf("PrepararOffline deveria ter sido chamado uma vez: %d", f.offline)
	}

	// o ensaio vale também aqui: o que a assinatura recusa volta como 422 e nada é guardado
	f.assinarErro = errors.New("certificado fora da validade")
	r = c.do("POST", "/v1/fiscal/nfce/"+sub+"/emitir", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "certificado fora da validade") || f.offline != 1 {
		t.Fatalf("o ensaio deveria barrar antes do documento offline: offline=%d %s", f.offline, r.Body)
	}
	f.assinarErro = nil

	ensaios := f.ensaios
	r = c.do("POST", "/v1/fiscal/nfce/"+sub+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["forma_emissao"] != float64(9) || r.M()["id"] != sub {
		t.Fatalf("a substituta deveria ser emitida em contingência: %s", r.Body)
	}
	if f.offline != 2 || f.ensaios <= ensaios {
		t.Fatalf("esperava o ensaio e o documento offline refeito: offline=%d ensaios=%d->%d", f.offline, ensaios, f.ensaios)
	}
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT xml_enviado FROM notas_fiscais WHERE id=$1`, sub).Scan(&xml); err != nil || xml == nil {
		t.Fatalf("a substituta deveria guardar o documento offline: %v", err)
	}
	if strings.Contains(*xml, "<!--ensaio-->") || !strings.Contains(*xml, "<tpEmis>9</tpEmis>") {
		t.Fatalf("o XML guardado deve ser o do PrepararOffline, não o do ensaio: %.200s", *xml)
	}
}
