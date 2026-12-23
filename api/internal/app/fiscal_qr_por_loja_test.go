package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/beevik/etree"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/migrations"
)

func TestFiscalQRPorLoja(t *testing.T) {
	falsa := novoRoteiro()
	var configEmissor sefaz.Config
	fabrica := func(sc sefaz.Config) (fiscal.Emissor, error) {
		configEmissor = sc
		return falsa, nil
	}
	h, c, x := cenarioEmissao(t, "Mercado QR por loja", fabrica, false)

	assertConfig := func(hom, prod, trava float64) {
		t.Helper()
		r := c.do("GET", "/v1/fiscal/config", nil)
		expect(t, r, 200)
		cfg := r.M()
		nfce := cfg["nfce"].(map[string]any)
		if nfce["qr_versao_homologacao"] != hom || nfce["qr_versao_producao"] != prod || cfg["qr_versao_travada"] != trava {
			t.Fatalf("versões incorretas: %s", r.Body)
		}
	}

	assertConfig(2, 2, 0)
	cfg := configBody(nil)
	nfce := cfg["nfce"].(map[string]any)
	nfce["qr_versao_homologacao"] = 4
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 422)
	nfce["qr_versao_homologacao"] = 3
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	assertConfig(3, 2, 0)

	nfce["qr_versao_homologacao"] = 2
	r := c.do("PUT", "/v1/fiscal/config", cfg)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "body.csc_homologacao") {
		t.Fatalf("a volta para v2 sem CSC deve falhar no campo CSC: %s", r.Body)
	}
	assertConfig(3, 2, 0)
	delete(nfce, "qr_versao_homologacao")

	emitir := func(ambiente fiscal.Ambiente, v3 bool, token int, csc string) {
		t.Helper()
		corpo := notaBody(x, "Venda balcão", nil, "2", "20")
		corpo["pagamentos"] = []map[string]any{{"meio": "01", "valor": "40.00"}}
		r := c.do("POST", "/v1/fiscal/nfce", corpo)
		expect(t, r, 201)
		r = c.do("POST", "/v1/fiscal/nfce/"+r.M()["id"].(string)+"/emitir", nil)
		expect(t, r, 200)
		// A fábrica recebe a configuração real que o cliente SEFAZ usa para construir o QR e a URL.
		if configEmissor.Ambiente != ambiente || configEmissor.NFCe.QRVersao3 != v3 {
			t.Fatalf("ambiente/versão da emissão: %v/%v", configEmissor.Ambiente, configEmissor.NFCe.QRVersao3)
		}
		if configEmissor.NFCe.CSC != csc || configEmissor.NFCe.IDToken != token {
			t.Fatal("o emissor deve abrir somente o CSC e o ID do token do ambiente da nota na versão 2")
		}
		emissor, err := sefaz.Novo(configEmissor)
		if err != nil {
			t.Fatal(err)
		}
		defer emissor.Close()
		xml, chave, err := emissor.AssinarNota(<-falsa.notasVistas)
		if err != nil {
			t.Fatal(err)
		}
		doc := etree.NewDocument()
		if err := doc.ReadFromBytes(xml); err != nil {
			t.Fatal(err)
		}
		qrURL, consulta, err := sefaz.URLsConsultaNFCe(configEmissor.UF, ambiente)
		if err != nil {
			t.Fatal(err)
		}
		versao := 2
		if v3 {
			versao = 3
		}
		suplemento := doc.Root().SelectElement("infNFeSupl")
		qr := suplemento.SelectElement("qrCode").Text()
		if !strings.HasPrefix(qr, fmt.Sprintf("%s?p=%s|%d|%d", qrURL, chave, versao, ambiente)) ||
			suplemento.SelectElement("urlChave").Text() != consulta {
			t.Fatalf("suplemento NFC-e inesperado: %s", qr)
		}
	}
	emitir(fiscal.Homologacao, true, 0, "")
	nfce["ambiente"] = 1
	const cscProducao = "98765432109876543210987654321098"
	cfg["csc_homologacao"], cfg["csc_producao"] = cscAdocao, cscProducao
	delete(nfce, "id_token")
	nfce["id_token_homologacao"], nfce["id_token_producao"] = "000011", "000021"
	gravado := c.do("PUT", "/v1/fiscal/config", cfg)
	expect(t, gravado, 200)
	salvo := gravado.M()
	if salvo["csc_definido_homologacao"] != true || salvo["csc_definido_producao"] != true ||
		strings.Contains(string(gravado.Body), cscAdocao) || strings.Contains(string(gravado.Body), cscProducao) {
		t.Fatal("a configuração deve indicar os CSCs guardados sem devolver os segredos")
	}
	emitir(fiscal.Producao, false, 21, cscProducao)

	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Fabrica: fabrica, NFCeQRVersaoTravada: 3})
	assertConfig(3, 2, 3)
	emitir(fiscal.Producao, true, 0, "")
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Fabrica: fabrica, NFCeQRVersaoTravada: 2})
	assertConfig(3, 2, 2)
	nfce["ambiente"] = 2
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	emitir(fiscal.Homologacao, false, 11, cscAdocao)

	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Fabrica: fabrica})
	delete(cfg, "csc_homologacao")
	delete(cfg, "csc_producao")
	cfg["limpar_csc_homologacao"] = true
	apagado := c.do("PUT", "/v1/fiscal/config", cfg)
	expect(t, apagado, 200)
	if m := apagado.M(); m["csc_definido_homologacao"] != false || m["csc_definido_producao"] != true {
		t.Fatalf("a remoção deve afetar só o CSC de Homologação: %s", apagado.Body)
	}
	delete(cfg, "limpar_csc_homologacao")
	nfce["qr_versao_homologacao"] = 2
	r = c.do("PUT", "/v1/fiscal/config", cfg)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "body.csc_homologacao") {
		t.Fatalf("o CSC de Produção não satisfaz a v2 em Homologação: %s", r.Body)
	}
}

func TestFiscalConfigCSCAoTrocarAmbiente(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado CSC por ambiente")
	cfg := configBody(map[string]any{"csc_homologacao": cscAdocao})
	nfce := cfg["nfce"].(map[string]any)
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)

	delete(cfg, "csc_homologacao")
	delete(nfce, "id_token")
	nfce["ambiente"] = 1
	rejeita := func(campo string) {
		t.Helper()
		r := c.do("PUT", "/v1/fiscal/config", cfg)
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "body."+campo) {
			t.Fatalf("erro esperado no campo %s: %s", campo, r.Body)
		}
	}
	rejeita("csc_producao")
	cfg["csc_producao"] = cscAdocao
	rejeita("csc_producao")
	nfce["id_token_producao"] = "000000"
	rejeita("csc_producao")
	nfce["id_token_producao"] = "000021"
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	delete(cfg, "csc_producao")

	nfce["id_token_producao"] = ""
	rejeita("csc_producao")
	delete(nfce, "id_token_producao")
	cfg["limpar_csc_homologacao"] = true
	rejeita("csc_homologacao")
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{NFCeQRVersaoTravada: 3})
	rejeita("csc_homologacao")

	nfce["qr_versao_homologacao"] = 3
	nfce["qr_versao_producao"] = 3
	r := c.do("PUT", "/v1/fiscal/config", cfg)
	expect(t, r, 200)
	if m := r.M(); m["csc_definido_homologacao"] != false || m["csc_definido_producao"] != true {
		t.Fatalf("somente o CSC de Homologação deve ser apagado: %s", r.Body)
	}
}

func TestFiscalConfigCSCTokenLegadoEmEdicao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado token legado")
	cfg := configBody(map[string]any{"csc_homologacao": cscAdocao})
	nfce := cfg["nfce"].(map[string]any)
	nfce["id_token_producao"] = "000021"
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	delete(cfg, "csc_homologacao")

	nfce["id_token_homologacao"] = "000001"
	nfce["id_token"] = "000012"
	confere := func(token string) {
		t.Helper()
		r := c.do("PUT", "/v1/fiscal/config", cfg)
		expect(t, r, 200)
		n := r.M()["nfce"].(map[string]any)
		if n["id_token"] != token || n["id_token_homologacao"] != token || n["id_token_producao"] != "000021" {
			t.Fatalf("tokens devolvidos: %v", n)
		}
	}
	confere("000012")
	nfce["id_token_homologacao"] = "000013"
	nfce["id_token"] = "000014"
	confere("000013")
}

func TestFiscalMigracao0182PreservaCredenciais(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado migração CSC")
	x := montarFiscal(t, c)
	ctx := context.Background()
	corpo, err := migrations.FS.ReadFile("0182_nfce_csc_por_ambiente.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, down, ok := strings.Cut(string(corpo), "-- +goose Down")
	if !ok {
		t.Fatal("migration sem Down")
	}
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, down); err != nil {
		t.Fatal(err)
	}
	// O banco guarda bytes cifrados. A migração os copia sem abrir o segredo.
	cifrado := []byte("bytes-de-teste")
	if _, err := tx.Exec(ctx, `UPDATE fiscal_lojas SET nfce_id_token = '000012', nfce_csc_cifrado = $2 WHERE loja_id = $1`, x.b.loja, cifrado); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, up); err != nil {
		t.Fatal(err)
	}
	var preservado bool
	if err := tx.QueryRow(ctx, `SELECT nfce_id_token_homologacao = '000012' AND nfce_id_token_producao = '000012'
		AND nfce_csc_cifrado_homologacao = $2 AND nfce_csc_cifrado_producao = $2
		FROM fiscal_lojas WHERE loja_id = $1`, x.b.loja, cifrado).Scan(&preservado); err != nil || !preservado {
		t.Fatalf("credenciais legadas nos dois ambientes: %v (%v)", preservado, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE fiscal_lojas SET nfce_ambiente = 1, nfce_id_token_producao = '000022' WHERE loja_id = $1`, x.b.loja); err != nil {
		t.Fatal(err)
	}
	var legado string
	if err := tx.QueryRow(ctx, `SELECT nfce_id_token FROM fiscal_lojas WHERE loja_id = $1`, x.b.loja).Scan(&legado); err != nil || legado != "000022" {
		t.Fatalf("a versão anterior deve ler a credencial ativa: %q (%v)", legado, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE fiscal_lojas SET nfce_csc_cifrado = NULL WHERE loja_id = $1`, x.b.loja); err != nil {
		t.Fatal(err)
	}
	var isolado bool
	if err := tx.QueryRow(ctx, `SELECT nfce_csc_cifrado_homologacao = $2 AND nfce_csc_cifrado_producao IS NULL
		FROM fiscal_lojas WHERE loja_id = $1`, x.b.loja, cifrado).Scan(&isolado); err != nil || !isolado {
		t.Fatalf("o binário anterior deve alterar só o ambiente em uso: %v (%v)", isolado, err)
	}
}
