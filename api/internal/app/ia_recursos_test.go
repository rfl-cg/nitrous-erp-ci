package app_test

import (
	"net/http/httptest"
	"testing"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/app"
	"nitrous/api/internal/platform/config"
)

// IA-V2: os recursos novos do Assistente nascem desligados, ligam por empresa (só pessoa com config.ia) e aparecem em /ia/uso.
func TestIAV2Recursos(t *testing.T) {
	h := setup(t)
	cfg := config.Config{Env: "test", JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir(), ConsultasFake: true, AI: ai.Config{Fake: true}}
	srv := httptest.NewServer(app.New(cfg, h.db).Router)
	defer srv.Close()
	h.srv = srv

	c, _ := h.empresa("Recursos IA A")
	outra, _ := h.empresa("Recursos IA B")
	var r struct {
		Ligados     []string `json:"ligados"`
		Disponiveis []string `json:"disponiveis"`
	}
	c.do("GET", "/v1/ia/recursos", nil).JSON(&r)
	if len(r.Ligados) != 0 || len(r.Disponiveis) == 0 {
		t.Fatalf("padrão deveria ser tudo desligado: %+v", r)
	}
	expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"nao_existe"}}), 422)
	expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"enxuto"}}), 200)
	c.do("GET", "/v1/ia/recursos", nil).JSON(&r)
	if len(r.Ligados) != 1 || r.Ligados[0] != "enxuto" {
		t.Fatalf("ligados: %+v", r)
	}
	// ligar não mexe no teto da empresa
	var conf map[string]any
	c.do("GET", "/v1/ia/config", nil).JSON(&conf)
	if conf["teto_microusd"].(float64) != 1_000_000 || conf["ligada"] != true {
		t.Fatalf("config mudou: %v", conf)
	}
	var uso struct {
		Recursos []string `json:"recursos"`
	}
	c.do("GET", "/v1/ia/uso", nil).JSON(&uso)
	if len(uso.Recursos) != 1 {
		t.Fatalf("uso: %+v", uso)
	}
	// isolamento: a outra empresa segue desligada; e salvar o teto depois não apaga os recursos
	outra.do("GET", "/v1/ia/recursos", nil).JSON(&r)
	if len(r.Ligados) != 0 {
		t.Fatalf("vazou para outra empresa: %+v", r)
	}
	expect(t, c.do("PUT", "/v1/ia/config", conf), 200)
	c.do("GET", "/v1/ia/recursos", nil).JSON(&r)
	if len(r.Ligados) != 1 {
		t.Fatalf("salvar o teto apagou os recursos: %+v", r)
	}
	expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{}}), 200)
	c.do("GET", "/v1/ia/recursos", nil).JSON(&r)
	if len(r.Ligados) != 0 {
		t.Fatalf("desligar: %+v", r)
	}
}
