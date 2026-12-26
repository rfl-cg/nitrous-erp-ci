package app_test

// X-53: o contador de NF-e e NFC-e é por (loja, modelo, série, ambiente). No teste real da LUXUS em Produção (29/11/2026) o contador
// era um só por ambiente: o «desistir» de um rascunho da série 1 empurrou o número da série 10, e alternar o ambiente da NF-e subiu
// o contador de Homologação sem que ninguém emitisse nada.

import (
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
	"nitrous/api/migrations"
)

// salvarSerie grava a configuração com série, ambiente e último da NF-e (original = o que a tela carregou para essa escolha).
func salvarSerieNFe(c *client, serie, ambiente int, ultimo any, original any) resp {
	nfe := map[string]any{"ambiente": ambiente, "serie": serie, "ultimo": ultimo, "icms_fora_base_piscofins": false, "danfe_simplificado": false, "info_complementar": "x"}
	extra := map[string]any{"nfe": nfe}
	if original != nil {
		extra["nfe_ultimo_original"] = original
	}
	return c.do("PUT", "/v1/fiscal/config", configBody(extra))
}

func ultimosNFe(t *testing.T, c *client) (cfgUltimo, producao, homologacao float64, lista []any) {
	t.Helper()
	r := c.do("GET", "/v1/fiscal/config", nil)
	expect(t, r, 200)
	m := r.M()
	num := m["numeracao"].(map[string]any)
	return m["nfe"].(map[string]any)["ultimo"].(float64), num["nfe_producao"].(float64), num["nfe_homologacao"].(float64), m["numeracoes"].([]any)
}

func TestFiscalNumeracaoCadaSerieTemOSeuContador(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Numeracao por serie", comFalsa(&sefazFalsa{}), false)
	a := novaNFe(t, c, x, nil)
	b := novaNFe(t, c, x, nil)
	if a["serie"].(float64) != 1 || b["numero"].(float64) != 2 {
		t.Fatalf("série 1: %v %v", a, b)
	}
	// Série nova começa do último configurado dela (0), sem herdar o 2 da série 1.
	expect(t, salvarSerieNFe(c, 10, 2, 0, 0), 200)
	if u, _, hom, _ := ultimosNFe(t, c); u != 0 || hom != 0 {
		t.Fatalf("série 10 deveria começar em 0: %v %v", u, hom)
	}
	n10 := novaNFe(t, c, x, nil)
	if n10["serie"].(float64) != 10 || n10["numero"].(float64) != 1 {
		t.Fatalf("primeira nota da série 10: %v", n10)
	}
	// «Último número» configurado para a série nova: a próxima nota segue dele.
	expect(t, salvarSerieNFe(c, 20, 2, 7, 0), 200)
	if n := novaNFe(t, c, x, nil); n["serie"].(float64) != 20 || n["numero"].(float64) != 8 {
		t.Fatalf("série 20 com último 7: %v", n)
	}
	// Voltar à série 1 retoma de onde parou (o tela traz o último dela como original).
	expect(t, salvarSerieNFe(c, 1, 2, 2, 2), 200)
	if u, _, _, lista := ultimosNFe(t, c); u != 2 || len(lista) < 3 {
		t.Fatalf("série 1 deveria retomar em 2: %v %v", u, lista)
	}
	if n := novaNFe(t, c, x, nil); n["serie"].(float64) != 1 || n["numero"].(float64) != 3 {
		t.Fatalf("série 1 retomada: %v", n)
	}
	// A série 10 guardou o dela.
	expect(t, salvarSerieNFe(c, 10, 2, 1, 1), 200)
	if u, _, _, _ := ultimosNFe(t, c); u != 1 {
		t.Fatalf("série 10 deveria guardar 1: %v", u)
	}
}

func TestFiscalNumeracaoTrocarAmbienteNaoMexeNoOutro(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Numeracao ambiente", comFalsa(&sefazFalsa{}), false)
	novaNFe(t, c, x, nil)
	novaNFe(t, c, x, nil) // homologação: último 2
	// A tela trouxe 0 para Produção; salvar sem editar não leva o 2 para lá.
	expect(t, salvarSerieNFe(c, 1, 1, 0, 0), 200)
	if u, prod, hom, _ := ultimosNFe(t, c); u != 0 || prod != 0 || hom != 2 {
		t.Fatalf("alternar o ambiente: ultimo=%v prod=%v hom=%v", u, prod, hom)
	}
	// E de volta: Homologação continua em 2, sem subir nem baixar.
	expect(t, salvarSerieNFe(c, 1, 2, 2, 2), 200)
	if u, prod, hom, _ := ultimosNFe(t, c); u != 2 || prod != 0 || hom != 2 {
		t.Fatalf("voltar ao ambiente: ultimo=%v prod=%v hom=%v", u, prod, hom)
	}
	// Mesmo um formulário que reenvia o último do outro ambiente (sem o original) não baixa nem sobe o que já existe.
	expect(t, salvarSerieNFe(c, 1, 1, 0, nil), 200)
	if _, prod, hom, _ := ultimosNFe(t, c); prod != 0 || hom != 2 {
		t.Fatalf("sem original: prod=%v hom=%v", prod, hom)
	}
}

func TestFiscalNumeracaoAjusteDoUltimoNumero(t *testing.T) {
	_, c, x := cenarioEmissao(t, "Numeracao ajuste", comFalsa(&sefazFalsa{}), false)
	expect(t, salvarSerieNFe(c, 10, 2, 5, 0), 200) // sobe
	if u, _, _, _ := ultimosNFe(t, c); u != 5 {
		t.Fatalf("subir: %v", u)
	}
	expect(t, salvarSerieNFe(c, 10, 2, 0, 5), 200) // sem nota acima: baixa (o caso da Homologação da LUXUS, que ficou em 2 sem nota)
	if u, _, _, _ := ultimosNFe(t, c); u != 0 {
		t.Fatalf("baixar sem nota: %v", u)
	}
	n := novaNFe(t, c, x, nil)
	if n["serie"].(float64) != 10 || n["numero"].(float64) != 1 {
		t.Fatalf("depois de baixar: %v", n)
	}
	// Com a nota nº 1 na série, não dá para ir a 0, mas dá para 1 (igual à nota) e subir.
	r := salvarSerieNFe(c, 10, 2, 0, 1)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "O último número não pode ser menor que 1") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	expect(t, salvarSerieNFe(c, 10, 2, 3, 1), 200)
	expect(t, salvarSerieNFe(c, 10, 2, 1, 3), 200)
	if u, _, _, _ := ultimosNFe(t, c); u != 1 {
		t.Fatalf("baixar até a nota: %v", u)
	}
}

// O «desistir» (539 + 217) renumera a nota dentro da série dela; o contador de outra série não é tocado.
func TestFiscalNumeracaoDesistirAvancaSoASerieDaNota(t *testing.T) {
	f := novoRoteiro()
	_, c, x := cenarioEmissao(t, "Numeracao desistir", comRoteiro(f), false)
	f.autorizarFn = func(fiscal.Nota) (fiscal.Retorno, error) {
		return fiscal.Retorno{CStat: 539, XMotivo: "Rejeição: Duplicidade de NF-e, com diferença na Chave de Acesso"}, nil
	}
	f.consultarFn = func(k string) (fiscal.Retorno, error) { return fiscal.Retorno{CStat: 217, Chave: k}, nil }
	nota := novaNFe(t, c, x, nil) // série 1, nº 1
	id := nota["id"].(string)
	// A loja passa para a série 10 antes de resolver o rascunho preso da série 1.
	expect(t, salvarSerieNFe(c, 10, 2, 0, 0), 200)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	conferirNumeroEmUso(t, r.M(), 1)
	if r.M()["serie"].(float64) != 1 || r.M()["numero"].(float64) != 2 {
		t.Fatalf("a nota deveria ganhar o nº 2 da própria série: %v", r.M())
	}
	if u, _, hom, _ := ultimosNFe(t, c); u != 0 || hom != 0 {
		t.Fatalf("a série 10 não pode avançar com o desistir da série 1: ultimo=%v hom=%v", u, hom)
	}
	f.autorizarFn = nil
	if n := novaNFe(t, c, x, nil); n["serie"].(float64) != 10 || n["numero"].(float64) != 1 {
		t.Fatalf("primeira nota da série 10 deveria ser nº 1 sem forçar número: %v", n)
	}
	// Voltando à série 1 o contador dela está em 2, e o 1 (consumido) não volta.
	expect(t, salvarSerieNFe(c, 1, 2, 2, 2), 200)
	if n := novaNFe(t, c, x, nil); n["serie"].(float64) != 1 || n["numero"].(float64) != 3 {
		t.Fatalf("série 1 depois do desistir: %v", n)
	}
}

// A migration 0247 copia o contador de cada ambiente para a série configurada, sem mudar o próximo número de nenhuma loja, e traz as
// outras séries já usadas com o maior número delas. Roda o trecho de carga da migration numa tabela temporária, dentro de uma transação.
func TestFiscalMigracaoNumeracaoPorSeriePreservaProximoNumero(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Numeracao migracao", comFalsa(&sefazFalsa{}), false)
	nota := novaNFe(t, c, x, nil) // série 1, nº 1, homologação
	ctx := context.Background()
	var loja string
	if err := h.db.Sys.QueryRow(ctx, `SELECT loja_id::text FROM notas_fiscais WHERE id=$1`, nota["id"]).Scan(&loja); err != nil {
		t.Fatal(err)
	}
	sql, err := migrations.FS.ReadFile("0247_fiscal_numeracao_por_serie.sql")
	if err != nil {
		t.Fatal(err)
	}
	src := string(sql)
	i, j := strings.Index(src, "-- A série configurada"), strings.Index(src, "SELECT app_fk_tenant()")
	if i < 0 || j < i {
		t.Fatal("trecho de carga da migration não encontrado")
	}
	carga := strings.ReplaceAll(src[i:j], "fiscal_numeracoes", "mig_num")
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	// Estado de produção da LUXUS depois do teste: NF-e série 10 último 2 (e 2 em homologação por causa do alternar), NFC-e série 20 último 1.
	for _, q := range []string{
		`CREATE TEMP TABLE mig_num (LIKE fiscal_numeracoes INCLUDING ALL)`,
	} {
		if _, err := tx.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE fiscal_lojas SET nfe_serie=10, nfe_ultimo=2, nfe_ultimo_homologacao=2, nfce_serie=20, nfce_ultimo=1, nfce_ultimo_homologacao=0 WHERE loja_id=$1`, loja); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, carga); err != nil {
		t.Fatalf("carga: %v", err)
	}
	get := func(modelo, serie, amb int) (int64, bool) {
		var u int64
		err := tx.QueryRow(ctx, `SELECT ultimo FROM mig_num WHERE loja_id=$1 AND modelo=$2 AND serie=$3 AND ambiente=$4`, loja, modelo, serie, amb).Scan(&u)
		return u, err == nil
	}
	for _, e := range []struct {
		modelo, serie, amb int
		ultimo             int64
	}{{55, 10, 1, 2}, {55, 10, 2, 2}, {65, 20, 1, 1}, {65, 20, 2, 0}, {55, 1, 2, 1}} {
		if u, ok := get(e.modelo, e.serie, e.amb); !ok || u != e.ultimo {
			t.Errorf("modelo %d série %d ambiente %d: último %d (existe %v), esperado %d", e.modelo, e.serie, e.amb, u, ok, e.ultimo)
		}
	}
	if _, ok := get(65, 2, 2); ok {
		t.Error("a NFC-e série 2 nunca foi usada: não deveria ter linha")
	}
}

func TestIsolamentoFiscalNumeracoes(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Numeracao isola A", comFalsa(&sefazFalsa{}), false)
	novaNFe(t, c, x, nil)
	b, _ := h.empresa("Numeracao isola B")
	montarFiscal(t, b)
	ctx := context.Background()
	var tenantB, lojaA string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Numeracao isola B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT l.id::text FROM lojas l JOIN tenants t ON t.id = l.tenant_id WHERE t.nome = 'Numeracao isola A'`).Scan(&lojaA)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO fiscal_numeracoes (tenant_id, loja_id, modelo, serie, ambiente, ultimo) VALUES ($1, $2, 55, 77, 2, 1)`, tenantB, lojaA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	// B só enxerga os contadores dela: o da A (série 1) não aparece.
	_, _, _, lista := ultimosNFe(t, b)
	for _, e := range lista {
		if e.(map[string]any)["serie"].(float64) == 77 {
			t.Fatalf("B viu contador da A: %v", lista)
		}
	}
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM fiscal_numeracoes`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS falhou em fiscal_numeracoes: %d linhas sem tenant (%v)", n, err)
	}
}
