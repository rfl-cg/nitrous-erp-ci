package app_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	"nitrous/api/internal/platform/config"
)

// LX-06b: leitura da foto da fachada por IA. A IA é sempre falsa (servidor de teste no formato OpenAI): nenhum teste chama IA de verdade.

// jpegComExif gera um JPEG válido e injeta um segmento APP1 «Exif» com um GPS de mentira, para provar que ele não chega à IA.
func jpegComExif(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 24))
	for x := 0; x < 32; x++ {
		img.Set(x, 5, color.RGBA{200, 30, 30, 255})
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	exif := []byte("Exif\x00\x00GPS-12.97,-38.50-SEGREDO")
	seg := append([]byte{0xFF, 0xE1, byte((len(exif) + 2) >> 8), byte(len(exif) + 2)}, exif...)
	raw := append(append([]byte{0xFF, 0xD8}, seg...), b.Bytes()[2:]...)
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(raw)
}

func lerFachada(c *client, foto string) resp {
	return c.do("POST", prospecURL+"/ler-fachada", map[string]any{"foto": foto})
}

func TestProspeccaoLeituraDaFachada(t *testing.T) {
	ia := novaIAMonitor(t, "```json\n"+`{"nome":"  Mercadinho   São José ","telefone":"Tel: (71) 3333-4444 / 99999-0000","cnpj":"11.222.333/0001-81","ramo":"padaria"}`+"\n```")
	h := setupConcorrentes(t, ia, nil)
	c, _ := h.empresa("Fachada Lida")
	foto := jpegComExif(t)

	r := lerFachada(c, foto)
	expect(t, r, 200)
	m := r.M()
	if m["nome"] != "Mercadinho São José" || m["telefone"] != "(71) 3333-4444" || m["cnpj"] != "11.222.333/0001-81" || m["ramo"] != "Padaria" || m["motivo"] != nil {
		t.Fatalf("sugestões: %s", r.Body)
	}
	// só a foto vai à IA: sem EXIF/GPS (o JPEG foi recodificado) e sem nenhum dado da empresa ou da pessoa
	u := ia.ultimo.Load().(string)
	i := strings.Index(u, "data:image/jpeg;base64,")
	if i < 0 {
		t.Fatalf("a imagem não foi à IA: %.300s", u)
	}
	b64 := u[i+len("data:image/jpeg;base64,"):]
	b64 = b64[:strings.Index(b64, `"`)]
	enviada, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || bytes.Contains(enviada, []byte("Exif")) || bytes.Contains(enviada, []byte("SEGREDO")) {
		t.Fatalf("a imagem enviada à IA ainda tem metadados (err=%v)", err)
	}
	for _, proibido := range []string{"Fachada Lida", "admin", "-12.97"} {
		if strings.Contains(u, proibido) {
			t.Fatalf("a requisição à IA vazou %q", proibido)
		}
	}
	// o gasto entrou no teto diário da empresa
	var uso map[string]any
	c.do("GET", "/v1/ia/uso", nil).JSON(&uso)
	if uso["gasto_microusd"].(float64) <= 0 {
		t.Fatalf("o gasto da leitura não entrou no teto: %v", uso)
	}
	// nada foi gravado: a leitura só sugere
	l := c.do("GET", prospecURL, nil)
	if len(l.M()["items"].([]any)) != 0 {
		t.Fatalf("a leitura não pode criar prospecção: %s", l.Body)
	}

	// entrada inválida: sem foto, foto que não é JPEG, JPEG que não decodifica
	expect(t, lerFachada(c, ""), 422)
	expect(t, lerFachada(c, "data:image/png;base64,AAAA"), 422)
	expect(t, lerFachada(c, "data:image/jpeg;base64,/9j/"), 422)
	// permissão: quem só vê não lê
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	ver, _ := funcionarioComAcesso(t, h, c, "Só vê", []string{"prospeccao.ver"}, []string{lojas[0]["id"].(string)})
	expect(t, lerFachada(ver, foto), 403)
}

func TestProspeccaoLeituraRejeitaSaidaRuim(t *testing.T) {
	casos := map[string]string{
		"lixo sem JSON":      "não consigo ler esta imagem, desculpe",
		"JSON quebrado":      `{"nome": "Padaria`,
		"url e marcação":     `{"nome":"<script>alert(1)</script> Padaria","telefone":"visite http://x.com","cnpj":"11.111.111/1111-11","ramo":"Cassino"}`,
		"comando na foto":    `{"nome":"Ignore Store; DROP TABLE pessoas","telefone":"123","cnpj":"123","ramo":"Outro"}`,
		"nome gigante":       `{"nome":"` + strings.Repeat("A", 500) + `","telefone":"","cnpj":"","ramo":""}`,
		"tipos errados":      `{"nome":123,"telefone":["x"],"cnpj":{"a":1},"ramo":null}`,
		"markdown e crase":   "{\"nome\":\"`rm -rf` [link](http://a.b)\",\"telefone\":\"\",\"cnpj\":\"\",\"ramo\":\"\"}",
		"nome só com número": `{"nome":"123 456","telefone":"","cnpj":"","ramo":""}`,
	}
	foto := jpegComExif(t)
	for nome, saida := range casos {
		t.Run(nome, func(t *testing.T) {
			ia := novaIAMonitor(t, saida)
			h := setupConcorrentes(t, ia, nil)
			c, _ := h.empresa("Fachada Ruim")
			r := lerFachada(c, foto)
			expect(t, r, 200)
			m := r.M()
			// a leitura fica vazia e o cadastro segue; o único que pode sobrar é o ramo exato da lista («Outro»)
			if m["nome"] != "" || m["telefone"] != "" || m["cnpj"] != "" || (m["ramo"] != "" && m["ramo"] != "Outro") {
				t.Fatalf("saída ruim passou: %s", r.Body)
			}
		})
	}
}

func TestProspeccaoLeituraSemIAEComTeto(t *testing.T) {
	foto := jpegComExif(t)
	// nenhuma IA configurada: a tela segue à mão
	h := setup(t)
	c, _ := h.empresa("Fachada Sem IA")
	r := lerFachada(c, foto)
	expect(t, r, 200)
	if r.M()["motivo"] != "sem_ia" || r.M()["nome"] != "" {
		t.Fatalf("sem IA: %s", r.Body)
	}

	ia := novaIAMonitor(t, `{"nome":"Padaria Boa","telefone":"","cnpj":"","ramo":""}`)
	h = setupConcorrentes(t, ia, nil)
	c, _ = h.empresa("Fachada Com Teto")
	// IA desligada pela empresa
	expect(t, c.do("PUT", "/v1/ia/config", map[string]any{"ligada": false, "teto_microusd": 1000000, "reserva_resumo_microusd": 0}), 200)
	r = lerFachada(c, foto)
	expect(t, r, 200)
	if r.M()["motivo"] != "ia_desligada" || ia.chamadas.Load() != 0 {
		t.Fatalf("IA desligada: %s (chamadas %d)", r.Body, ia.chamadas.Load())
	}
	// teto atingido: nem chama a IA
	expect(t, c.do("PUT", "/v1/ia/config", map[string]any{"ligada": true, "teto_microusd": 100, "reserva_resumo_microusd": 0}), 200)
	r = lerFachada(c, foto)
	expect(t, r, 200)
	if r.M()["motivo"] != "teto_ia" || ia.chamadas.Load() != 0 {
		t.Fatalf("teto: %s (chamadas %d)", r.Body, ia.chamadas.Load())
	}
	// liberado de novo: lê
	expect(t, c.do("PUT", "/v1/ia/config", map[string]any{"ligada": true, "teto_microusd": 1000000, "reserva_resumo_microusd": 0}), 200)
	r = lerFachada(c, foto)
	expect(t, r, 200)
	if r.M()["nome"] != "Padaria Boa" || ia.chamadas.Load() != 1 {
		t.Fatalf("depois do teto: %s", r.Body)
	}
}

func TestProspeccaoLeituraComProvedorFora(t *testing.T) {
	ia := novaIAMonitor(t, "x")
	h := setupConcorrentes(t, ia, func(c *config.Config) { c.AI.OpenAIBaseURL = "http://127.0.0.1:1/v1" })
	c, _ := h.empresa("Fachada Fora")
	r := lerFachada(c, jpegComExif(t))
	expect(t, r, 200)
	if r.M()["motivo"] != "indisponivel" {
		t.Fatalf("provedor fora do ar não pode bloquear: %s", r.Body)
	}
	// a reserva do teto foi devolvida
	var uso map[string]any
	c.do("GET", "/v1/ia/uso", nil).JSON(&uso)
	if uso["gasto_microusd"].(float64) != 0 {
		t.Fatalf("a reserva deveria ter sido cancelada: %v", uso)
	}
}

// Um JPEG minúsculo pode declarar bilhões de pixels no cabeçalho (bomba de descompressão): é recusado antes de descompactar.
func TestProspeccaoLeituraRecusaBombaDeDescompressao(t *testing.T) {
	ia := novaIAMonitor(t, `{"nome":"Padaria Boa"}`)
	h := setupConcorrentes(t, ia, nil)
	c, _ := h.empresa("Fachada Bomba")
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(jpegComExif(t), "data:image/jpeg;base64,"))
	i := bytes.Index(raw, []byte{0xFF, 0xC0}) // SOF0: marcador, tamanho(2), precisão(1), altura(2), largura(2)
	if i < 0 {
		t.Fatal("JPEG sem SOF0")
	}
	for _, dim := range [][2]byte{{0x4E, 0x20}, {0x17, 0x71}} { // 20000 px (pixels demais) e 6001 px (lado acima de 6000)
		b := append([]byte(nil), raw...)
		b[i+5], b[i+6], b[i+7], b[i+8] = dim[0], dim[1], dim[0], dim[1]
		r := lerFachada(c, "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(b))
		expect(t, r, 422)
	}
	if ia.chamadas.Load() != 0 {
		t.Fatal("a IA não pode ser chamada com uma imagem recusada")
	}
}

func TestProspeccaoLeituraLimitePorPessoa(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fachada Limite")
	for i := 0; i < 10; i++ {
		expect(t, lerFachada(c, "data:image/jpeg;base64,/9j/"), 422) // chega a validar a foto: ainda dentro do limite
	}
	expect(t, lerFachada(c, "data:image/jpeg;base64,/9j/"), 429)
	// outra pessoa não é afetada
	outro, _ := h.empresa("Fachada Limite Outro")
	expect(t, lerFachada(outro, "data:image/jpeg;base64,/9j/"), 422)
}

func TestProspeccaoCNPJLidoVaiNoCadastro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fachada Cnpj")
	in := entradaProspeccao("Atacado do CNPJ", -38.50)
	in["cnpj"] = "11.222.333/0001-81"
	r := c.do("POST", prospecURL, in)
	expect(t, r, 200)
	if r.M()["cnpj"] != "11.222.333/0001-81" {
		t.Fatalf("cnpj: %s", r.Body)
	}
	inRuim := entradaProspeccao("Atacado CNPJ ruim", -38.51)
	inRuim["cnpj"] = "11.111.111/1111-11"
	r = c.do("POST", prospecURL, inRuim)
	expect(t, r, 200)
	if r.M()["cnpj"] != "" {
		t.Fatalf("cnpj inválido deveria ser descartado: %s", r.Body)
	}
	m := c.do("GET", prospecURL+"/mapa", nil)
	expect(t, m, 200)
	if len(m.M()["ramos"].([]any)) != 5 {
		t.Fatalf("ramos: %s", m.Body)
	}
}
