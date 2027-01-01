package app_test

import (
	"context"
	"encoding/base64"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// CD-25: quadro «Ideias e novas funções» do console do dono. O GitHub é o servidor falso das issues; nada sai para a rede.

var (
	pngDeIdeia = base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n0000000000"))
	oggDeIdeia = base64.StdEncoding.EncodeToString([]byte("OggS\x00\x02audio de teste"))
)

type ideiaT struct {
	ID        string `json:"id"`
	Titulo    string `json:"titulo"`
	Coluna    string `json:"coluna"`
	Origem    string `json:"origem"`
	Esforco   string `json:"esforco"`
	Valor     string `json:"valor"`
	Empresas  int    `json:"empresas"`
	Issue     int    `json:"issue"`
	Versao    int    `json:"versao"`
	TemImagem bool   `json:"tem_imagem"`
	TemAudio  bool   `json:"tem_audio"`
}

type quadroT struct {
	Configurado  bool       `json:"configurado"`
	Disponivel   bool       `json:"disponivel"`
	AtualizadoEm *time.Time `json:"atualizado_em"`
	Itens        []ideiaT   `json:"itens"`
}

func (q quadroT) um(t *testing.T, titulo string) ideiaT {
	t.Helper()
	var achadas []ideiaT
	for _, i := range q.Itens {
		if i.Titulo == titulo {
			achadas = append(achadas, i)
		}
	}
	if len(achadas) != 1 {
		t.Fatalf("esperava uma ideia %q, há %d: %+v", titulo, len(achadas), q.Itens)
	}
	return achadas[0]
}

func setupIdeias(t *testing.T, comToken bool) cenarioIssues {
	t.Helper()
	c := setupIssues(t, comToken, nil)
	limpar := func() { execSys(t, c.h, `TRUNCATE plataforma_ideias CASCADE`) }
	limpar()
	t.Cleanup(limpar) // tabelas sem tenant: valem para os outros testes
	return c
}

func (c cenarioIssues) quadro(t *testing.T) quadroT {
	t.Helper()
	r := c.dono.do("GET", "/v1/plataforma/ideias", nil)
	expect(t, r, 200)
	var q quadroT
	r.JSON(&q)
	return q
}

func (c cenarioIssues) novaIdeia(t *testing.T, titulo, textoIdeia string) ideiaT {
	t.Helper()
	r := c.dono.do("POST", "/v1/plataforma/ideias", map[string]any{"pedido": uuid.NewString(), "titulo": titulo, "texto": textoIdeia, "motivo": "pedido ouvido em atendimento"})
	expect(t, r, 201)
	var i ideiaT
	r.JSON(&i)
	return i
}

func moverCorpo(versao int, para string) map[string]any {
	return map[string]any{"versao": versao, "para": para, "motivo": "decisão registrada na reunião"}
}

func TestPlataformaIdeiasSoDono(t *testing.T) {
	c := setupIdeias(t, true)
	outro, _ := c.h.empresa("Empresa Comum Ideias")
	id := uuid.NewString()
	for _, r := range []struct {
		metodo, rota string
		corpo        any
	}{
		{"GET", "/v1/plataforma/ideias", nil},
		{"GET", "/v1/plataforma/ideias/" + id, nil},
		{"POST", "/v1/plataforma/ideias", map[string]any{"pedido": id, "titulo": "Etiqueta com QR code", "motivo": "pedido ouvido em atendimento"}},
		{"PUT", "/v1/plataforma/ideias/" + id, map[string]any{"versao": 1, "titulo": "Outro título", "empresas": []string{}, "motivo": "pedido ouvido em atendimento"}},
		{"POST", "/v1/plataforma/ideias/" + id + "/mover", moverCorpo(1, "aprovada")},
	} {
		expect(t, c.h.anon().do(r.metodo, r.rota, r.corpo), 401)
		expect(t, outro.do(r.metodo, r.rota, r.corpo), 404)
	}
	if posts, _ := c.gh.quantas(); posts != 0 {
		t.Fatalf("quem não é o dono abriu issue: %d", posts)
	}
	var n int
	if err := c.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_ideias`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("quem não é o dono gravou ideia: %d %v", n, err)
	}
}

func TestPlataformaIdeiasAnexosEPedidoRepetido(t *testing.T) {
	c := setupIdeias(t, false) // sem token, as ideias próprias continuam funcionando
	pedido := uuid.NewString()
	corpo := map[string]any{"pedido": pedido, "titulo": "Meta de vendas por vendedor", "texto": "Acompanhar a meta no painel",
		"imagem_base64": pngDeIdeia, "audio_base64": oggDeIdeia, "motivo": "pedido ouvido em atendimento"}
	r := c.dono.do("POST", "/v1/plataforma/ideias", corpo)
	expect(t, r, 201)
	expect(t, c.dono.do("POST", "/v1/plataforma/ideias", corpo), 201)
	q := c.quadro(t)
	if q.Configurado {
		t.Fatal("sem token o quadro informa que o GitHub não está configurado")
	}
	i := q.um(t, "Meta de vendas por vendedor")
	if i.ID != pedido || !i.TemImagem || !i.TemAudio || i.Coluna != "sugerida" || i.Versao != 1 {
		t.Fatalf("ideia: %+v", i)
	}
	var det struct {
		Imagem string `json:"imagem"`
		Audio  string `json:"audio"`
	}
	c.dono.do("GET", "/v1/plataforma/ideias/"+pedido, nil).JSON(&det)
	for nome, mime := range map[string]string{det.Imagem: "image/png", det.Audio: "audio/ogg"} {
		a := c.dono.do("GET", "/v1/plataforma/melhorias/anexos/"+nome, nil)
		expect(t, a, 200)
		if a.Header.Get("Content-Type") != mime {
			t.Fatalf("%s: %s", nome, a.Header.Get("Content-Type"))
		}
	}
	// aprovar sem token é recusado, com o nome da variável
	ap := c.dono.do("POST", "/v1/plataforma/ideias/"+pedido+"/mover", moverCorpo(1, "aprovada"))
	expect(t, ap, 409)
	if !strings.Contains(string(ap.Body), "NITROUS_GITHUB_ISSUES_TOKEN") {
		t.Fatalf("a recusa nomeia a variável: %s", ap.Body)
	}
	// anexo falso: o conteúdo manda, não o nome
	for campo, falso := range map[string]string{
		"imagem_base64": base64.StdEncoding.EncodeToString([]byte("<html><script>alert(1)</script>")),
		"audio_base64":  base64.StdEncoding.EncodeToString([]byte("isto é um texto, não um áudio")),
	} {
		r := c.dono.do("POST", "/v1/plataforma/ideias", map[string]any{"pedido": uuid.NewString(), "titulo": "Anexo falso", campo: falso, "motivo": "pedido ouvido em atendimento"})
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), campo) {
			t.Fatalf("o erro aponta o campo: %s", r.Body)
		}
	}
	// vídeo no invólucro do áudio e áudio grande demais também são recusados
	for _, grande := range []string{
		base64.StdEncoding.EncodeToString([]byte("\x00\x00\x00\x18ftypqt  0000000000")),
		base64.StdEncoding.EncodeToString(append([]byte("OggS"), make([]byte, 3<<20)...)),
	} {
		expect(t, c.dono.do("POST", "/v1/plataforma/ideias", map[string]any{"pedido": uuid.NewString(), "titulo": "Anexo recusado", "audio_base64": grande, "motivo": "pedido ouvido em atendimento"}), 422)
	}
	expect(t, c.dono.do("POST", "/v1/plataforma/ideias", map[string]any{"pedido": uuid.NewString(), "titulo": "Sem motivo", "motivo": "curto"}), 422)
	if n := len(c.quadro(t).Itens); n != 1 {
		t.Fatalf("recusa não grava: %d ideias", n)
	}
}

func TestPlataformaIdeiasAprovarAbreUmaIssueSoSemDadosDeEmpresa(t *testing.T) {
	c := setupIdeias(t, true)
	c.h.empresa("Emporio Serra Azul")
	var pag struct{ Itens []struct{ ID string } }
	c.dono.do("GET", "/v1/plataforma/empresas?q=Serra%20Azul", nil).JSON(&pag)
	if len(pag.Itens) != 1 {
		t.Fatalf("empresa: %+v", pag)
	}
	i := c.novaIdeia(t, "Etiqueta com QR code para Emporio Serra Azul", "A emporio serra azul pediu. Contato joana@nitrous.test e CPF 123.456.789-09.")
	r := c.dono.do("PUT", "/v1/plataforma/ideias/"+i.ID, map[string]any{"versao": i.Versao, "titulo": i.Titulo, "texto": "A emporio serra azul pediu. Contato joana@nitrous.test e CPF 123.456.789-09.",
		"esforco": "medio", "valor": "alto", "empresas": []string{pag.Itens[0].ID, pag.Itens[0].ID}, "motivo": "registrar quem pediu"})
	expect(t, r, 200)
	var editada ideiaT
	r.JSON(&editada)
	if editada.Empresas != 1 || editada.Esforco != "medio" || editada.Valor != "alto" || editada.Versao != 2 {
		t.Fatalf("editada: %+v", editada)
	}
	// duas janelas: a versão antiga é recusada
	velha := c.dono.do("PUT", "/v1/plataforma/ideias/"+i.ID, map[string]any{"versao": 1, "titulo": "Título antigo", "empresas": []string{}, "motivo": "gravar por cima"})
	expect(t, velha, 409)
	if !strings.Contains(string(velha.Body), "versao_desatualizada") {
		t.Fatal(string(velha.Body))
	}
	expect(t, c.dono.do("POST", "/v1/plataforma/ideias/"+i.ID+"/mover", moverCorpo(1, "em_analise")), 409)
	expect(t, c.dono.do("PUT", "/v1/plataforma/ideias/"+i.ID, map[string]any{"versao": 2, "titulo": i.Titulo, "empresas": []string{uuid.NewString()}, "motivo": "empresa que não existe"}), 422)

	// duas aprovações ao mesmo tempo e uma terceira depois: uma issue só
	c.gh.mudar(func() { c.gh.demora = 300 * time.Millisecond })
	var wg sync.WaitGroup
	status := make([]int, 2)
	for k := range status {
		wg.Go(func() {
			status[k] = c.dono.do("POST", "/v1/plataforma/ideias/"+i.ID+"/mover", moverCorpo(2, "aprovada")).Status
		})
	}
	wg.Wait()
	c.gh.mudar(func() { c.gh.demora = 0 })
	if status[0] != 200 && status[1] != 200 {
		t.Fatalf("nenhuma aprovação passou: %v", status)
	}
	rep := c.dono.do("POST", "/v1/plataforma/ideias/"+i.ID+"/mover", moverCorpo(2, "aprovada"))
	expect(t, rep, 200)
	posts, textos := c.gh.quantas()
	if posts != 1 {
		t.Fatalf("issues criadas: %d", posts)
	}
	for _, proibido := range []string{"Serra Azul", "serra azul", "joana@nitrous.test", "123.456.789-09", "registrar quem pediu", "decisão registrada"} {
		if strings.Contains(textos, proibido) {
			t.Fatalf("a issue leva %q: %s", proibido, textos)
		}
	}
	if !strings.Contains(textos, "[empresa]") || !strings.Contains(textos, `"ideia"`) {
		t.Fatalf("issue: %s", textos)
	}
	// o quadro não importa a própria issue como outra ideia
	q := c.quadro(t)
	if len(q.Itens) != 1 || q.Itens[0].Coluna != "aprovada" || q.Itens[0].Issue != 101 {
		t.Fatalf("quadro: %+v", q.Itens)
	}
	var auditorias int
	if err := c.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'ideia.aprovar' AND motivo <> ''`).Scan(&auditorias); err != nil || auditorias != 1 {
		t.Fatalf("auditoria da aprovação: %d %v", auditorias, err)
	}
}

func TestPlataformaIdeiasColunasVemDaIssueEGitHubFora(t *testing.T) {
	c := setupIdeias(t, true)
	agora := time.Now().UTC().Format(time.RFC3339)
	c.gh.mudar(func() {
		c.gh.issues = []map[string]any{
			issueFalsa(9, "Busca pelo som do nome", "open", "", agora, "", "ideia"),
			issueFalsa(8, "Descartada antes", "closed", "completed", agora, agora, "ideia"),
			issueFalsa(7, "Falha sem etiqueta de ideia", "open", "", agora, "", "bug"),
		}
	})
	q := c.quadro(t)
	if q = c.quadro(t); len(q.Itens) != 2 {
		t.Fatalf("importa só as «ideia», uma vez: %+v", q.Itens)
	}
	importada := q.um(t, "Busca pelo som do nome")
	if importada.Origem != "github" || importada.Coluna != "sugerida" || importada.Issue != 9 || q.um(t, "Descartada antes").Coluna != "descartada" {
		t.Fatalf("importadas: %+v", q.Itens)
	}
	// aprovar uma issue que já existe não abre outra
	expect(t, c.dono.do("POST", "/v1/plataforma/ideias/"+importada.ID+"/mover", moverCorpo(importada.Versao, "aprovada")), 200)
	if posts, _ := c.gh.quantas(); posts != 0 {
		t.Fatalf("issue repetida: %d", posts)
	}

	etiquetar := func(numero int, etiqueta string) {
		c.gh.mudar(func() {
			for _, i := range c.gh.issues {
				if i["number"] == numero {
					i["labels"] = []map[string]string{{"name": "ideia"}, {"name": etiqueta}}
				}
			}
		})
	}
	// abrir outra issue descarta o cache da lista: a leitura seguinte já vê a etiqueta
	outra := c.novaIdeia(t, "Aviso de aniversário do cliente", "")
	expect(t, c.dono.do("POST", "/v1/plataforma/ideias/"+outra.ID+"/mover", moverCorpo(1, "aprovada")), 200)
	etiquetar(9, "em-construcao")
	q = c.quadro(t)
	building := q.um(t, "Busca pelo som do nome")
	if building.Coluna != "em_construcao" {
		t.Fatalf("a etiqueta decide a coluna: %+v", building)
	}
	expect(t, c.dono.do("POST", "/v1/plataforma/ideias/"+building.ID+"/mover", moverCorpo(building.Versao, "descartada")), 409)

	terceira := c.novaIdeia(t, "Romaneio com rota no mapa", "")
	expect(t, c.dono.do("POST", "/v1/plataforma/ideias/"+terceira.ID+"/mover", moverCorpo(1, "aprovada")), 200)
	etiquetar(9, "em-producao")
	if got := c.quadro(t).um(t, "Busca pelo som do nome").Coluna; got != "no_ar" {
		t.Fatalf("publicada: %s", got)
	}

	// com o GitHub fora, o quadro continua com a última leitura e diz quando foi
	quarta := c.novaIdeia(t, "Pix Automático na mensalidade", "")
	expect(t, c.dono.do("POST", "/v1/plataforma/ideias/"+quarta.ID+"/mover", moverCorpo(1, "aprovada")), 200)
	c.gh.mudar(func() { c.gh.fora = true })
	q = c.quadro(t)
	if q.Disponivel || q.AtualizadoEm == nil || q.um(t, "Busca pelo som do nome").Coluna != "no_ar" {
		t.Fatalf("GitHub fora: %+v", q)
	}
	det := c.dono.do("GET", "/v1/plataforma/ideias/"+q.um(t, "Busca pelo som do nome").ID, nil)
	expect(t, det, 200)
	if det.M()["respostas_disponiveis"] != false {
		t.Fatalf("sem comentários legíveis: %s", det.Body)
	}
}

func TestPlataformaIdeiasRespostaPerdidaNaoDuplica(t *testing.T) {
	c := setupIdeias(t, true)
	i := c.novaIdeia(t, "Assinatura de recebimento na tela", "Assinar na entrega")
	c.gh.mudar(func() { c.gh.perde = 1 })
	falha := c.dono.do("POST", "/v1/plataforma/ideias/"+i.ID+"/mover", moverCorpo(1, "aprovada"))
	expect(t, falha, 409)
	// a issue existe no GitHub, mas o quadro não a importa como segunda ideia
	q := c.quadro(t)
	if len(q.Itens) != 1 || q.Itens[0].Coluna != "sugerida" || q.Itens[0].Issue != 0 {
		t.Fatalf("depois da resposta perdida: %+v", q.Itens)
	}
	svc := c.h.app.Plataforma
	svc.Now = func() time.Time { return time.Now().Add(3 * time.Minute) }
	t.Cleanup(func() { svc.Now = time.Now })
	expect(t, c.dono.do("POST", "/v1/plataforma/ideias/"+i.ID+"/mover", moverCorpo(1, "aprovada")), 200)
	if posts, _ := c.gh.quantas(); posts != 1 {
		t.Fatalf("issue duplicada: %d", posts)
	}
	q = c.quadro(t)
	if len(q.Itens) != 1 || q.Itens[0].Coluna != "aprovada" || q.Itens[0].Issue != 101 {
		t.Fatalf("depois de confirmar: %+v", q.Itens)
	}
}
