package app_test

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/platform/db/dbtest"
)

// Textos fixos da API (notas.msgCNPJDuplicado e notas.msgCertificadoOutro): não dizem qual loja nem de qual empresa é o outro cadastro.
const (
	msgDuplicado = "Este CNPJ está configurado em mais de uma loja com certificado: a consulta à SEFAZ fica desativada até que reste apenas uma."
	msgCertOutro = "O certificado A1 desta loja não é do CNPJ da loja."
)

func certB64(t *testing.T, cnpj, senha string) string {
	t.Helper()
	return base64.StdEncoding.EncodeToString(certificadoA1(t, cnpj, senha))
}

// Revisões X-05c: só a loja dona do CNPJ (A1 válido desse CNPJ) consulta, e só se for a única. Com duas donas (aqui, na mesma empresa)
// ninguém consulta, nem a rodada nem o botão: a SEFAZ nunca recebe o mesmo CNPJ com um NSU menor logo depois de outra loja.
func TestRevisaoX05cMesmoCNPJEmDuasLojas(t *testing.T) {
	reg := &registroDFe{}
	h, c, x := cenarioEmissao(t, "Revisao mesmo CNPJ", reg.fabrica(), false)
	outra := lojaDFe(t, h, x.b.loja, "Loja com o mesmo CNPJ", cnpjLoja, true)

	r := h.app.Fiscal.ConsultarComprasAgendado(context.Background())
	if r.Consultadas != 0 || r.Bloqueadas != 2 || r.ComErro != 0 || reg.total() != 0 {
		t.Fatalf("duas donas: nada vai à SEFAZ: %+v %v", r, reg.chamadas)
	}
	res := c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil)
	expect(t, res, 409)
	if !strings.Contains(string(res.Body), msgDuplicado) || reg.total() != 0 {
		t.Fatalf("botão manual: %s %v", res.Body, reg.chamadas)
	}
	var st map[string]any
	c.do("GET", "/v1/fiscal/notas-compras/consulta-automatica", nil).JSON(&st)
	if st["bloqueio"] != msgDuplicado {
		t.Fatalf("a tela devia explicar: %v", st)
	}
	if e := lerConsulta(t, h, outra, cnpjLoja); e.Em != nil || e.NSU != "" || !e.Proxima.Equal(time.Unix(0, 0)) {
		t.Fatalf("nada podia ser reservado na outra loja: %+v", e)
	}

	// sobrou uma dona (a outra perdeu o A1): ela consulta com o NSU dela
	if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM fiscal_certificados WHERE loja_id=$1`, outra); err != nil {
		t.Fatal(err)
	}
	r = h.app.Fiscal.ConsultarComprasAgendado(context.Background())
	if got := reg.de(cnpjLoja); r.Consultadas != 1 || len(got) != 2 || got[0] != cnpjLoja+":"+nsuZero {
		t.Fatalf("uma dona: %+v %v", r, got)
	}
}

// Mesmo CNPJ em duas empresas: ninguém consulta, nem pelo botão, e a mensagem é a mesma nas duas (não revela a outra empresa nem se
// o CNPJ é cliente). Quando a outra sai, a dona consulta normalmente e a que saiu não chega à SEFAZ.
func TestRevisaoX05cMesmoCNPJEntreEmpresas(t *testing.T) {
	reg := &registroDFe{}
	h, c1, _ := cenarioEmissao(t, "Revisao empresa 1", reg.fabrica(), false)
	c2, _ := h.empresa("Revisao empresa 2")
	montarFiscal(t, c2)
	senha := "senha-empresa-2"
	expect(t, c2.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": certB64(t, cnpjLoja, senha), "senha": senha}), 200)

	r := h.app.Fiscal.ConsultarComprasAgendado(context.Background())
	if r.Consultadas != 0 || r.Bloqueadas != 2 || reg.total() != 0 {
		t.Fatalf("rodada: %+v %v", r, reg.chamadas)
	}
	for _, c := range []*client{c1, c2} {
		res := c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil)
		expect(t, res, 409)
		if !strings.Contains(string(res.Body), msgDuplicado) || strings.Contains(string(res.Body), "Revisao empresa") || strings.Contains(string(res.Body), "há pouco") {
			t.Fatalf("mensagem: %s", res.Body)
		}
	}
	if reg.total() != 0 {
		t.Fatalf("consultou com o CNPJ duplicado: %v", reg.chamadas)
	}

	expect(t, c2.do("DELETE", "/v1/fiscal/certificado", nil), 204)
	if r = h.app.Fiscal.ConsultarComprasAgendado(context.Background()); r.Consultadas != 1 || len(reg.de(cnpjLoja)) != 2 {
		t.Fatalf("depois que a outra saiu: %+v %v", r, reg.chamadas)
	}
	// a que ficou sem certificado não chega à SEFAZ (a mensagem dela é a de sem certificado, não a de duplicidade)
	res := c2.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil)
	if res.Status == 200 || strings.Contains(string(res.Body), msgDuplicado) || len(reg.de(cnpjLoja)) != 2 {
		t.Fatalf("sem certificado: %d %s %v", res.Status, res.Body, reg.chamadas)
	}
}

// Re-revisão 1: com a fila pela metade (ultNSU 1 < maxNSU 2, próxima = agora) outra empresa com o mesmo CNPJ não pode ler do NSU
// zero dentro da hora. Agora ela só entra no jogo com A1 do CNPJ, e aí o CNPJ fica duplicado para as duas.
func TestRevisaoX05cFilaPelaMetadeOutraEmpresa(t *testing.T) {
	reg := &registroDFe{}
	h, c1, _ := cenarioEmissao(t, "RevX05c2 fila A", reg.fabrica(), false)
	c2, _ := h.empresa("RevX05c2 fila B")
	montarFiscal(t, c2)

	// B ainda sem certificado: não consulta
	expect(t, c1.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil), 200)
	if res := c2.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil); res.Status == 200 || len(reg.de(cnpjLoja)) != 1 {
		t.Fatalf("B sem A1 leu o CNPJ: %d %s %v", res.Status, res.Body, reg.chamadas)
	}
	senha := "senha-empresa-b"
	expect(t, c2.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": certB64(t, cnpjLoja, senha), "senha": senha}), 200)
	expect(t, c2.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil), 409)
	expect(t, c1.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil), 409)
	if r := h.app.Fiscal.ConsultarComprasAgendado(context.Background()); r.Consultadas != 0 {
		t.Fatalf("rodada: %+v", r)
	}
	if got := reg.de(cnpjLoja); len(got) != 1 {
		t.Fatalf("o CNPJ foi lido de novo com a fila pela metade: %v", got)
	}
}

// Re-revisão 2: uma empresa não prende o CNPJ de outra. Trocar o CNPJ da loja por um que o A1 guardado não cobre é recusado, e o
// A1 enviado tem de ser do CNPJ da loja; a dona do CNPJ segue consultando.
func TestRevisaoX05cOutraEmpresaNaoBloqueiaCNPJAlheio(t *testing.T) {
	reg := &registroDFe{}
	h, vitima, xv := cenarioEmissao(t, "RevX05c2 vitima", reg.fabrica(), false)
	atac, _ := h.empresa("RevX05c2 outra")
	const proprio = "11444777000161"
	carregarBase(t, atac)
	expect(t, atac.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"cnpj": proprio})), 200)
	senha := "senha-propria-1"
	expect(t, atac.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": certB64(t, proprio, senha), "senha": senha}), 200)

	// trocar o CNPJ da loja pelo da vítima, com o A1 do CNPJ próprio guardado: a troca passa (a matriz pode ter filiais de mesma raiz),
	// mas a consulta é recusada antes de qualquer reserva, então nada é gravado sob a chave do CNPJ alheio
	expect(t, atac.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"cnpj": cnpjLoja})), 200)
	res := atac.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil)
	expect(t, res, 409)
	if !strings.Contains(string(res.Body), msgCertOutro) || reg.total() != 0 {
		t.Fatalf("o botão devia recusar sem ir à SEFAZ: %s %v", res.Body, reg.chamadas)
	}
	// ordem inversa: CNPJ da vítima primeiro, depois um A1 que não é dele
	atac2, _ := h.empresa("RevX05c2 outra 2")
	carregarBase(t, atac2)
	expect(t, atac2.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"cnpj": cnpjLoja})), 200)
	expect(t, atac2.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": certB64(t, proprio, senha), "senha": senha}), 422)
	// A1 sem CNPJ provado nunca é dona; o botão recusa antes de reservar
	res = atac2.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil)
	if res.Status == 200 || reg.total() != 0 {
		t.Fatalf("sem A1 do CNPJ: %d %s %v", res.Status, res.Body, reg.chamadas)
	}
	if res = vitima.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil); res.Status != 200 {
		t.Fatalf("a dona do CNPJ ficou bloqueada: %d %s", res.Status, res.Body)
	}
	liberarConsulta(t, h, xv.b.loja, cnpjLoja)
	// a rodada segue a fila da dona do CNPJ (a outra empresa consulta só o CNPJ próprio)
	if r := h.app.Fiscal.ConsultarComprasAgendado(context.Background()); r.ComErro != 0 || r.Bloqueadas != 0 || len(reg.de(cnpjLoja)) != 2 || len(reg.de(proprio)) != 0 {
		t.Fatalf("rodada: %+v %v", r, reg.chamadas)
	}
}

// O A1 da loja é de outro CNPJ que o dela (cadastro antigo ou banco alterado): a consulta é recusada antes de qualquer reserva.
func TestRevisaoX05cCertificadoDeOutroCNPJ(t *testing.T) {
	reg := &registroDFe{falha: map[string]error{}}
	h, c, x := cenarioEmissao(t, "Revisao A1 outro", reg.fabrica(), false)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE fiscal_certificados SET documento='11444777000161' WHERE loja_id=$1`, x.b.loja); err != nil {
		t.Fatal(err)
	}
	res := c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil)
	expect(t, res, 409)
	if !strings.Contains(string(res.Body), msgCertOutro) {
		t.Fatalf("mensagem: %s", res.Body)
	}
	if r := h.app.Fiscal.ConsultarComprasAgendado(context.Background()); r.Elegiveis != 0 || reg.total() != 0 {
		t.Fatalf("rodada: %+v %v", r, reg.chamadas)
	}
	if e := lerConsulta(t, h, x.b.loja, cnpjLoja); e.NSU != "" || !e.Proxima.Equal(time.Unix(0, 0)) || e.Em != nil {
		t.Fatalf("nada podia ser reservado: %+v", e)
	}
	var st map[string]any
	c.do("GET", "/v1/fiscal/notas-compras/consulta-automatica", nil).JSON(&st)
	if !strings.Contains(st["bloqueio"].(string), msgCertOutro) {
		t.Fatalf("a tela devia explicar: %v", st)
	}
}

// Revisão X-05c: parada da API no meio da fila (ultNSU < maxNSU). A consulta seguinte nem chega à SEFAZ:
// a rodada para antes, sem contar consulta a mais nem gravar "Erro: context canceled" na loja ou na auditoria.
func TestRevisaoX05cParadaNoMeioDaFila(t *testing.T) {
	reg := &registroDFe{atraso: 300 * time.Millisecond}
	h, _, x := cenarioEmissao(t, "Revisao parada", reg.fabrica(), false)
	ctx, cancel := context.WithCancel(context.Background())
	rodada := make(chan notas.RodadaConsulta, 1)
	go func() { rodada <- h.app.Fiscal.ConsultarComprasAgendado(ctx) }()
	// a API para com a 1ª consulta já na SEFAZ e a fila ainda com documentos
	dbtest.Esperar(t, func() bool { return reg.total() != 0 }, 10*time.Second, func() string { return "a 1ª consulta não chegou à SEFAZ" }, 5*time.Millisecond)
	cancel()
	r := <-rodada
	e := lerConsulta(t, h, x.b.loja, cnpjLoja)
	var dados string
	h.db.Sys.QueryRow(context.Background(), `SELECT dados::text FROM audit_log WHERE acao='consulta_dfe_automatica' AND entidade_id=$1`, x.b.loja).Scan(&dados)
	t.Logf("rodada: %+v; SEFAZ: %v; estado: NSU=%s próxima=%s resultado=%q; auditoria: %s", r, reg.de(cnpjLoja), e.NSU, e.Proxima.Format(time.RFC3339), e.Resultado, dados)
	if got := reg.de(cnpjLoja); len(got) != 1 {
		t.Fatalf("só a consulta em andamento devia chegar à SEFAZ: %v", got)
	}
	if r.Consultadas != 1 || r.ComErro != 0 {
		t.Fatalf("rodada: %+v", r)
	}
	if strings.Contains(e.Resultado, "Erro") || strings.Contains(dados, "canceled") || strings.Contains(dados, "erro") {
		t.Fatalf("a parada virou erro: resultado=%q auditoria=%s", e.Resultado, dados)
	}
	// o que respondeu antes da parada ficou guardado e a fila continua do ultNSU 1 na próxima rodada
	if e.NSU != "000000000000001" || e.Proxima.After(time.Now()) {
		t.Fatalf("estado depois da parada: %+v", e)
	}
	h.app.Fiscal.ConsultarComprasAgendado(context.Background())
	if got := reg.de(cnpjLoja); len(got) != 2 || got[1] != cnpjLoja+":000000000000001" {
		t.Fatalf("a rodada seguinte devia continuar do ultNSU 1: %v", got)
	}
}

// A API parou antes de a rodada começar a consultar: nada vai à SEFAZ e nada é registrado, nem como erro.
func TestRevisaoX05cParadaAntesDeConsultar(t *testing.T) {
	reg := &registroDFe{}
	h, _, x := cenarioEmissao(t, "Revisao parada antes", reg.fabrica(), false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := h.app.Fiscal.ConsultarComprasAgendado(ctx)
	if e := lerConsulta(t, h, x.b.loja, cnpjLoja); r.Consultadas != 0 || r.ComErro != 0 || reg.total() != 0 || e.Em != nil || e.Resultado != "" {
		t.Fatalf("rodada cancelada: %+v %v %+v", r, reg.chamadas, e)
	}
}

// Corrida (revisão curta): a troca do CNPJ da loja (SalvarConfig trava fiscal_lojas e depois altera lojas.cnpj) em paralelo com a consulta.
// Sem a trava inicial em consultarCompras, a checagem do A1 lia o CNPJ antigo e a consulta ia à SEFAZ com o novo (A1 de outra raiz).
func TestRevisaoX05cTrocaDeCNPJEmParaleloComConsulta(t *testing.T) {
	reg := &registroDFe{}
	h, c, x := cenarioEmissao(t, "Revisao corrida CNPJ", reg.fabrica(), false)
	ctx := context.Background()
	const outro = "11444777000161" // raiz diferente da do A1

	// troca o CNPJ numa transação aberta (com a trava de fiscal_lojas), dispara a consulta e só então confirma
	trocar := func(disparar func() <-chan struct{}) {
		t.Helper()
		tx, err := h.db.Sys.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err = tx.Exec(ctx, `SELECT 1 FROM fiscal_lojas WHERE loja_id=$1 FOR UPDATE`, x.b.loja); err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, `UPDATE lojas SET cnpj=$2 WHERE id=$1`, x.b.loja, outro); err != nil {
			t.Fatal(err)
		}
		fim := disparar()
		select {
		case <-fim:
			t.Fatal("a consulta não esperou a troca de CNPJ em andamento")
		case <-time.After(500 * time.Millisecond):
		}
		if err = tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		select {
		case <-fim:
		case <-time.After(20 * time.Second):
			t.Fatal("a consulta não terminou depois da troca")
		}
	}
	semReserva := func() {
		t.Helper()
		var n int
		if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM fiscal_lojas WHERE distribuicao_estado <> '{}'::jsonb`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("algo foi gravado no cursor: %d %v", n, err)
		}
		if reg.total() != 0 {
			t.Fatalf("a SEFAZ recebeu consulta: %v", reg.chamadas)
		}
	}

	// botão manual
	var res resp
	trocar(func() <-chan struct{} {
		ch := make(chan struct{})
		go func() { res = c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil); close(ch) }()
		return ch
	})
	expect(t, res, 409)
	if !strings.Contains(string(res.Body), msgCertOutro) {
		t.Fatalf("mensagem: %s", res.Body)
	}
	semReserva()

	// rodada do agendador (a lista foi montada com o CNPJ antigo; a consulta relê sob a trava)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE lojas SET cnpj=$2 WHERE id=$1`, x.b.loja, cnpjLoja); err != nil {
		t.Fatal(err)
	}
	trocar(func() <-chan struct{} {
		ch := make(chan struct{})
		go func() { h.app.Fiscal.ConsultarComprasAgendado(ctx); close(ch) }()
		return ch
	})
	semReserva()
}
