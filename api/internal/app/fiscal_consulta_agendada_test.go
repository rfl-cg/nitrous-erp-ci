package app_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/authctx"
)

const nsuZero = "000000000000000"

// registroDFe guarda as consultas que a SEFAZ falsa recebeu ("cnpj:nsu") e responde por NSU: o zero traz um resumo
// (ultNSU 1 de maxNSU 2), o 1 fecha a fila (2 de 2, sem documentos) e depois disso não há nada novo (137).
type registroDFe struct {
	mu       sync.Mutex
	chamadas []string
	falha    map[string]error // por CNPJ
	cstat    map[string]int   // por CNPJ: responde com este cStat (rejeição), sem documentos
	atraso   time.Duration
}

func (r *registroDFe) distribuir(ctx context.Context, cnpj, nsu string) (fiscal.Distribuicao, error) {
	r.mu.Lock()
	r.chamadas = append(r.chamadas, cnpj+":"+nsu)
	err := r.falha[cnpj]
	cs := r.cstat[cnpj]
	r.mu.Unlock()
	time.Sleep(r.atraso) // espera:ok o atraso é a latência do servidor falso da SEFAZ, escolhida pelo teste
	if err != nil {
		return fiscal.Distribuicao{}, err
	}
	if cs != 0 {
		return fiscal.Distribuicao{CStat: cs, Motivo: "resposta de teste"}, nil
	}
	switch nsu {
	case nsuZero:
		k := chaveTeste("22333444000181", 55, 1, 7001)
		return fiscal.Distribuicao{CStat: 138, UltNSU: "000000000000001", MaxNSU: "000000000000002", Documentos: []fiscal.DocumentoDFe{{NSU: "000000000000001", Schema: "resNFe_v1.01.xsd", XML: []byte(fmt.Sprintf(`<resNFe><chNFe>%s</chNFe><CNPJ>22333444000181</CNPJ><xNome>Fornecedor teste</xNome><dhEmi>2026-11-01T12:00:00-03:00</dhEmi><vNF>20.00</vNF></resNFe>`, k))}}}, nil
	case "000000000000001":
		return fiscal.Distribuicao{CStat: 138, UltNSU: "000000000000002", MaxNSU: "000000000000002"}, nil
	}
	return fiscal.Distribuicao{CStat: 137, Motivo: "Nenhum documento localizado", UltNSU: nsu, MaxNSU: nsu}, nil
}

func (r *registroDFe) de(cnpj string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, c := range r.chamadas {
		if strings.HasPrefix(c, cnpj+":") {
			out = append(out, c)
		}
	}
	return out
}

func (r *registroDFe) total() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.chamadas)
}

func (r *registroDFe) fabrica() notas.FabricaEmissor {
	f := &destinatarioFalso{distribuirFn: r.distribuir}
	return func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }
}

// lojaDFe cria uma loja a mais na empresa do cenário, já com os dados fiscais e, se pedido, um certificado A1 do CNPJ.
func lojaDFe(t *testing.T, h *harness, lojaDoCenario, nome, cnpj string, comCertificado bool) uuid.UUID {
	t.Helper()
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM lojas WHERE id=$1`, lojaDoCenario).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	loja := uuid.Must(uuid.NewV7())
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: tenant, LojaID: loja, Perms: []string{"*"}})
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO lojas(id,tenant_id,nome,cnpj) VALUES($1,$2,$3,$4)`, loja, tenant, nome, cnpj); err != nil {
		t.Fatal(err)
	}
	if _, err := h.app.Fiscal.ObterConfig(ctx, loja); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE fiscal_lojas SET uf='SP' WHERE loja_id=$1`, loja); err != nil {
		t.Fatal(err)
	}
	if comCertificado {
		senha := "senha-da-loja-77"
		if _, err := h.app.Fiscal.EnviarCertificado(ctx, loja, notas.CertificadoInput{Arquivo: certificadoA1(t, cnpj, senha), Senha: senha}); err != nil {
			t.Fatal(err)
		}
	}
	return loja
}

type estadoConsulta struct {
	NSU       string
	Proxima   time.Time
	Auto      bool
	Resultado string
	Em        *time.Time
}

func lerConsulta(t *testing.T, h *harness, loja any, cnpj string) estadoConsulta {
	t.Helper()
	var e estadoConsulta
	err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(distribuicao_estado->$2->>'nsu',''), coalesce((distribuicao_estado->$2->>'proxima_consulta')::timestamptz,'epoch'), consulta_automatica, consulta_auto_resultado, consulta_auto_em
		FROM fiscal_lojas WHERE loja_id=$1`, loja, "2:"+cnpj).Scan(&e.NSU, &e.Proxima, &e.Auto, &e.Resultado, &e.Em)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func liberarConsulta(t *testing.T, h *harness, loja any, cnpj string) {
	t.Helper()
	_, err := h.db.Sys.Exec(context.Background(), `UPDATE fiscal_lojas SET distribuicao_estado=jsonb_set(distribuicao_estado,ARRAY[$2::text,'proxima_consulta'],to_jsonb(now()-interval '1 minute')) WHERE loja_id=$1`, loja, "2:"+cnpj)
	if err != nil {
		t.Fatal(err)
	}
}

func TestFiscalConsultaAgendadaSoLojasElegiveis(t *testing.T) {
	reg := &registroDFe{}
	h, _, x := cenarioEmissao(t, "Consulta agendada elegiveis", reg.fabrica(), false)
	desligada := lojaDFe(t, h, x.b.loja, "Loja sem automática", "11444777000161", true)
	semCert := lojaDFe(t, h, x.b.loja, "Loja sem certificado", "34028316000103", false)
	vencida := lojaDFe(t, h, x.b.loja, "Loja com A1 vencido", "07526557000100", true)
	inativa := lojaDFe(t, h, x.b.loja, "Loja inativa", "00360305000104", true)
	semCNPJ := lojaDFe(t, h, x.b.loja, "Loja sem CNPJ", "60701190000104", true)
	desalinhada := lojaDFe(t, h, x.b.loja, "Loja com A1 de outro CNPJ", "04252011000110", true)
	ctx := context.Background()
	h.db.Sys.Exec(ctx, `UPDATE fiscal_lojas SET consulta_automatica=false WHERE loja_id=$1`, desligada)
	h.db.Sys.Exec(ctx, `UPDATE fiscal_certificados SET valido_ate=now()-interval '1 day' WHERE loja_id=$1`, vencida)
	h.db.Sys.Exec(ctx, `UPDATE lojas SET ativo=false WHERE id=$1`, inativa)
	h.db.Sys.Exec(ctx, `UPDATE lojas SET cnpj=NULL WHERE id=$1`, semCNPJ)
	h.db.Sys.Exec(ctx, `UPDATE fiscal_certificados SET documento='11444777000161' WHERE loja_id=$1`, desalinhada)

	r := h.app.Fiscal.ConsultarComprasAgendado(ctx)
	if r.Elegiveis != 1 || r.Consultadas != 1 || r.ComErro != 0 || r.Documentos != 1 {
		t.Fatalf("rodada: %+v", r)
	}
	if got := reg.de(cnpjLoja); len(got) != 2 {
		t.Fatalf("a loja elegível deveria ter 2 consultas (resumo e fim da fila): %v", got)
	}
	if reg.total() != 2 {
		t.Fatalf("consultou loja não elegível: %v", reg.chamadas)
	}
	for _, l := range []uuid.UUID{desligada, semCert, vencida, inativa, semCNPJ, desalinhada} {
		if e := lerConsulta(t, h, l, "x"); e.Em != nil || e.Resultado != "" {
			t.Fatalf("loja %s foi registrada sem consulta: %+v", l, e)
		}
	}
}

func TestFiscalConsultaAgendadaRespeitaNSUECooldown(t *testing.T) {
	reg := &registroDFe{}
	h, c, x := cenarioEmissao(t, "Consulta agendada nsu", reg.fabrica(), false)
	ctx := context.Background()

	r := h.app.Fiscal.ConsultarComprasAgendado(ctx)
	if r.Consultadas != 1 || r.Documentos != 1 {
		t.Fatalf("1ª rodada: %+v", r)
	}
	// continua enquanto ultNSU < maxNSU, sem esperar: a 2ª resposta já fecha a fila
	if got := reg.de(cnpjLoja); len(got) != 2 || got[0] != cnpjLoja+":"+nsuZero || got[1] != cnpjLoja+":000000000000001" {
		t.Fatalf("consultas: %v", got)
	}
	e := lerConsulta(t, h, x.b.loja, cnpjLoja)
	if e.NSU != "000000000000002" || e.Resultado != "1 documento novo" || e.Em == nil || !e.Proxima.After(time.Now().Add(55*time.Minute)) {
		t.Fatalf("estado: %+v", e)
	}
	var lista struct{ Total int }
	c.do("GET", "/v1/fiscal/notas-compras", nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("o resumo não entrou nas notas de compras: %+v", lista)
	}

	// dentro de 1 h ninguém consulta: nem a rodada, nem o botão manual (o intervalo é o mesmo)
	r = h.app.Fiscal.ConsultarComprasAgendado(ctx)
	if r.Consultadas != 0 || r.Esperando != 1 || reg.total() != 2 {
		t.Fatalf("2ª rodada consultou no intervalo: %+v %v", r, reg.chamadas)
	}
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil), 409)

	// passada 1 h, continua do ultNSU guardado e, sem documentos (137), espera outra hora
	liberarConsulta(t, h, x.b.loja, cnpjLoja)
	r = h.app.Fiscal.ConsultarComprasAgendado(ctx)
	if r.Consultadas != 1 || r.Documentos != 0 {
		t.Fatalf("3ª rodada: %+v", r)
	}
	if got := reg.de(cnpjLoja); len(got) != 3 || got[2] != cnpjLoja+":000000000000002" {
		t.Fatalf("a 3ª consulta devia partir do ultNSU guardado: %v", got)
	}
	e = lerConsulta(t, h, x.b.loja, cnpjLoja)
	if e.NSU != "000000000000002" || e.Resultado != "Nenhum documento novo" || !e.Proxima.After(time.Now().Add(55*time.Minute)) {
		t.Fatalf("estado após o 137: %+v", e)
	}
	// uma consulta por rodada e por loja, sem laço contra a SEFAZ depois do 137
	r = h.app.Fiscal.ConsultarComprasAgendado(ctx)
	if r.Consultadas != 0 || reg.total() != 3 {
		t.Fatalf("4ª rodada: %+v %v", r, reg.chamadas)
	}
}

func TestFiscalConsultaAgendadaUmaInstanciaPorVez(t *testing.T) {
	reg := &registroDFe{atraso: 30 * time.Millisecond}
	h, _, x := cenarioEmissao(t, "Consulta agendada concorrente", reg.fabrica(), false)
	ctx := context.Background()

	var wg sync.WaitGroup
	var mu sync.Mutex
	soma := notas.RodadaConsulta{}
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := h.app.Fiscal.ConsultarComprasAgendado(ctx)
			mu.Lock()
			soma.Consultadas += r.Consultadas
			soma.ComErro += r.ComErro
			mu.Unlock()
		}()
	}
	wg.Wait()
	if soma.Consultadas != 1 || soma.ComErro != 0 {
		t.Fatalf("rodadas simultâneas: %+v", soma)
	}
	if got := reg.de(cnpjLoja); len(got) != 2 {
		t.Fatalf("a mesma loja foi consultada mais de uma vez: %v", got)
	}

	// Outra instância (outra sessão do Postgres) com a trava da loja: a rodada pula a loja, e consulta quando a trava cai.
	// 5011 é o número de travaDFe no pacote notas; a trava é do (ambiente, CNPJ): "2:" + CNPJ.
	liberarConsulta(t, h, x.b.loja, cnpjLoja)
	conn, err := h.db.Sys.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err = conn.Exec(ctx, `SELECT pg_advisory_lock(5011, hashtext($1))`, "2:"+cnpjLoja); err != nil {
		t.Fatal(err)
	}
	antes := reg.total()
	r := h.app.Fiscal.ConsultarComprasAgendado(ctx)
	if r.Ocupadas != 1 || r.Consultadas != 0 || reg.total() != antes {
		t.Fatalf("loja travada por outra instância: %+v", r)
	}
	if _, err = conn.Exec(ctx, `SELECT pg_advisory_unlock(5011, hashtext($1))`, "2:"+cnpjLoja); err != nil {
		t.Fatal(err)
	}
	r = h.app.Fiscal.ConsultarComprasAgendado(ctx)
	if r.Consultadas != 1 || reg.total() != antes+1 {
		t.Fatalf("depois da trava: %+v", r)
	}
}

func TestFiscalConsultaAgendadaOpcaoPorLoja(t *testing.T) {
	reg := &registroDFe{}
	h, c, x := cenarioEmissao(t, "Consulta agendada opcao", reg.fabrica(), false)
	ctx := context.Background()
	var cfg map[string]any
	c.do("GET", "/v1/fiscal/config", nil).JSON(&cfg)
	if cfg["consulta_automatica"] != true {
		t.Fatalf("o padrão é ligado: %v", cfg["consulta_automatica"])
	}
	var st map[string]any
	c.do("GET", "/v1/fiscal/notas-compras/consulta-automatica", nil).JSON(&st)
	if st["ativa"] != true || st["ultima_em"] != nil || st["resultado"] != "" {
		t.Fatalf("estado inicial: %v", st)
	}

	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"consulta_automatica": false})), 200)
	if r := h.app.Fiscal.ConsultarComprasAgendado(ctx); r.Elegiveis != 0 || r.Consultadas != 0 || reg.total() != 0 {
		t.Fatalf("consultou com a opção desligada: %+v %v", r, reg.chamadas)
	}
	// salvar sem o campo (cliente antigo) mantém o que estava
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	c.do("GET", "/v1/fiscal/notas-compras/consulta-automatica", nil).JSON(&st)
	if st["ativa"] != false {
		t.Fatalf("salvar sem o campo religou: %v", st)
	}
	// a consulta manual continua valendo com a opção desligada
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil), 200)
	liberarConsulta(t, h, x.b.loja, cnpjLoja)
	reg.mu.Lock()
	reg.chamadas = nil
	reg.mu.Unlock()

	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"consulta_automatica": true})), 200)
	if r := h.app.Fiscal.ConsultarComprasAgendado(ctx); r.Consultadas != 1 || reg.total() == 0 {
		t.Fatalf("ligada de novo: %+v", r)
	}
	var eventos int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entidade='fiscal_loja' AND entidade_id=$1 AND acao='configuracao_salva' AND dados->>'consulta_automatica' IS NOT NULL`, x.b.loja).Scan(&eventos)
	if eventos != 2 {
		t.Fatalf("a mudança da opção deveria ir à auditoria (desligou e ligou): %d", eventos)
	}
}

func TestFiscalConsultaAgendadaErroDeUmaLojaNaoParaAsOutras(t *testing.T) {
	reg := &registroDFe{falha: map[string]error{}}
	h, c, x := cenarioEmissao(t, "Consulta agendada erro", reg.fabrica(), false)
	cnpjB := "11444777000161"
	lojaB := lojaDFe(t, h, x.b.loja, "Loja B", cnpjB, true)
	reg.falha[cnpjB] = errors.New("conexão recusada pela SEFAZ")
	ctx := context.Background()

	r := h.app.Fiscal.ConsultarComprasAgendado(ctx)
	if r.Elegiveis != 2 || r.Consultadas != 2 || r.ComErro != 1 || r.Documentos != 1 {
		t.Fatalf("rodada: %+v", r)
	}
	a := lerConsulta(t, h, x.b.loja, cnpjLoja)
	if a.NSU != "000000000000002" || a.Resultado != "1 documento novo" {
		t.Fatalf("a loja sem erro devia avançar: %+v", a)
	}
	b := lerConsulta(t, h, lojaB, cnpjB)
	if !strings.HasPrefix(b.Resultado, "Erro: ") || !strings.Contains(b.Resultado, "conexão recusada") || b.Em == nil {
		t.Fatalf("erro da loja B: %+v", b)
	}
	// depois da resposta com falha, a SEFAZ também exige 1 h: a próxima rodada não insiste
	if !b.Proxima.After(time.Now().Add(55 * time.Minute)) {
		t.Fatalf("a loja com erro devia esperar 1 h: %+v", b)
	}
	if r = h.app.Fiscal.ConsultarComprasAgendado(ctx); r.Consultadas != 0 || r.Esperando != 2 {
		t.Fatalf("insistiu: %+v", r)
	}
	// uma linha de auditoria por loja e por rodada, com os números e sem segredo
	var n int
	var dadosB string
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE acao='consulta_dfe_automatica' AND ator_tipo='sistema' AND canal='agendador'`).Scan(&n)
	h.db.Sys.QueryRow(ctx, `SELECT dados::text FROM audit_log WHERE acao='consulta_dfe_automatica' AND entidade_id=$1`, lojaB).Scan(&dadosB)
	if n != 2 || !strings.Contains(dadosB, "conexão recusada") || strings.Contains(strings.ToLower(dadosB), "senha") {
		t.Fatalf("auditoria: %d %s", n, dadosB)
	}
	// a tela mostra o resultado da loja atual
	var st struct {
		Ativa     bool
		UltimaEm  *time.Time `json:"ultima_em"`
		Resultado string
		ProximaEm *time.Time `json:"proxima_em"`
	}
	c.do("GET", "/v1/fiscal/notas-compras/consulta-automatica", nil).JSON(&st)
	if !st.Ativa || st.UltimaEm == nil || st.Resultado != "1 documento novo" || st.ProximaEm == nil {
		t.Fatalf("status: %+v", st)
	}
}

func TestFiscalConsultaAgendadaSimuladaEPermissoes(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Consulta agendada simulada", nil, true)
	// a rodada de teste só existe com o emissor simulado
	var st map[string]any
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/consulta-automatica/rodar", nil), 200)
	c.do("GET", "/v1/fiscal/notas-compras/consulta-automatica", nil).JSON(&st)
	if st["ultima_em"] == nil || st["resultado"] != "1 documento novo" {
		t.Fatalf("depois da rodada: %v", st)
	}
	var lista struct{ Total int }
	c.do("GET", "/v1/fiscal/notas-compras", nil).JSON(&lista)
	if lista.Total != 1 {
		t.Fatalf("o simulado entrega um resumo: %+v", lista)
	}
	// por loja: a empresa do cenário tem outra loja simulada que a rodada de teste da primeira não toca
	outra := lojaDFe(t, h, x.b.loja, "Loja simulada B", "11444777000161", false)
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/consulta-automatica/rodar", nil), 200)
	if e := lerConsulta(t, h, outra, "x"); e.Em != nil {
		t.Fatalf("a rodada de teste tocou outra loja: %+v", e)
	}
	// fora do simulado o endpoint não existe
	h.app.Fiscal.ConfigurarEmissao(notas.ConfigEmissao{Simulado: false, Fabrica: (&registroDFe{}).fabrica()})
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/consulta-automatica/rodar", nil), 404)

	// MCP: leitura da situação
	sess := h.sessaoMCP(t, c)
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "consulta_automatica_compras", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("mcp: %+v %v", res, err)
	}
}

func TestIsolamentoConsultaAgendada(t *testing.T) {
	reg := &registroDFe{}
	h, a, xa := cenarioEmissao(t, "Consulta agendada A", reg.fabrica(), false)
	b, _ := h.empresa("Consulta agendada B")
	xb := montarFiscal(t, b)
	ctx := context.Background()
	if r := h.app.Fiscal.ConsultarComprasAgendado(ctx); r.Consultadas != 1 {
		t.Fatalf("só a A tem A1: %+v", r)
	}
	var st map[string]any
	b.do("GET", "/v1/fiscal/notas-compras/consulta-automatica", nil).JSON(&st)
	if st["ultima_em"] != nil || st["resultado"] != "" {
		t.Fatalf("B viu a consulta da A: %v", st)
	}
	a.do("GET", "/v1/fiscal/notas-compras/consulta-automatica", nil).JSON(&st)
	if st["ultima_em"] == nil {
		t.Fatalf("A não viu a própria consulta: %v", st)
	}
	// B não liga nem desliga a opção da loja da A
	expect(t, b.do("PUT", "/v1/fiscal/config?loja_id="+xa.b.loja, configBody(map[string]any{"consulta_automatica": false})), 404)
	if e := lerConsulta(t, h, xa.b.loja, cnpjLoja); !e.Auto {
		t.Fatal("B desligou a opção da A")
	}
	// B desligar a sua não mexe na da A
	expect(t, b.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"consulta_automatica": false})), 200)
	if e := lerConsulta(t, h, xa.b.loja, cnpjLoja); !e.Auto {
		t.Fatal("a opção da B vazou para a A")
	}
	if e := lerConsulta(t, h, xb.b.loja, cnpjLoja); e.Auto {
		t.Fatal("a opção da B não foi gravada")
	}
	// o papel da aplicação, sob o tenant da B, não enxerga a coluna da A; sem tenant, nenhuma linha
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM fiscal_lojas WHERE consulta_auto_em IS NOT NULL`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS sem tenant: %d %v", n, err)
	}
	tx, err := h.db.App.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT tenant_id::text FROM lojas WHERE id=$1`, xb.b.loja).Scan(&tenantB)
	if _, err = tx.Exec(ctx, `SELECT set_config('app.tenant_id',$1,true)`, tenantB); err != nil {
		t.Fatal(err)
	}
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM fiscal_lojas WHERE consulta_auto_em IS NOT NULL`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("B enxergou consulta da A: %d %v", n, err)
	}
}

// Sentry #139/#140: rejeição da SEFAZ é recusa (aviso por loja, não derruba o check-in); cStat 656 é limite de consumo (só aparece no
// resultado da loja); indisponibilidade só derruba o check-in quando já estava indisponível na rodada anterior, lida do resultado
// gravado no banco (não há estado no Service: vale entre reinícios e réplicas); erro real continua falhando.
func TestFiscalConsultaAgendadaRecusaEIndisponibilidade(t *testing.T) {
	reg := &registroDFe{cstat: map[string]int{cnpjLoja: 215}}
	h, _, x := cenarioEmissao(t, "Consulta agendada recusa", reg.fabrica(), false)
	ctx := context.Background()

	r := h.app.Fiscal.ConsultarComprasAgendado(ctx)
	if r.Consultadas != 1 || r.ComErro != 1 || r.Recusadas != 1 || r.Limitadas != 0 || r.Indisponiveis != 0 || r.ErroCheckIn() != nil {
		t.Fatalf("recusa da SEFAZ: %+v", r)
	}
	if e := lerConsulta(t, h, x.b.loja, cnpjLoja); !strings.HasPrefix(e.Resultado, "Erro: SEFAZ 215") {
		t.Fatalf("o usuário precisa ver a recusa: %+v", e)
	}

	// 656: limite de consumo, não é recusa nem indisponibilidade; o resultado mostra o motivo.
	liberarConsulta(t, h, x.b.loja, cnpjLoja)
	reg.mu.Lock()
	reg.cstat[cnpjLoja] = 656
	reg.mu.Unlock()
	r = h.app.Fiscal.ConsultarComprasAgendado(ctx)
	if r.Limitadas != 1 || r.Recusadas != 0 || r.Indisponiveis != 0 || r.ErroCheckIn() != nil {
		t.Fatalf("656: %+v", r)
	}
	if e := lerConsulta(t, h, x.b.loja, cnpjLoja); !strings.HasPrefix(e.Resultado, "Erro: SEFAZ 656") {
		t.Fatalf("o usuário precisa ver o limite: %+v", e)
	}

	// SEFAZ fora do ar: a 1ª rodada passa; a 2ª, com o resultado da anterior gravado, falha o check-in; uma rodada boa limpa.
	liberarConsulta(t, h, x.b.loja, cnpjLoja)
	reg.mu.Lock()
	reg.cstat, reg.falha = nil, map[string]error{cnpjLoja: errors.New("tempo esgotado")}
	reg.mu.Unlock()
	r = h.app.Fiscal.ConsultarComprasAgendado(ctx)
	if r.Indisponiveis != 1 || r.IndispRepetidas != 0 || r.ErroCheckIn() != nil {
		t.Fatalf("1ª rodada indisponível: %+v", r)
	}
	if e := lerConsulta(t, h, x.b.loja, cnpjLoja); !strings.HasPrefix(e.Resultado, "Erro: SEFAZ indisponível.") {
		t.Fatalf("o resultado gravado precisa carregar o prefixo estável: %+v", e)
	}
	liberarConsulta(t, h, x.b.loja, cnpjLoja)
	r = h.app.Fiscal.ConsultarComprasAgendado(ctx)
	if r.Indisponiveis != 1 || r.IndispRepetidas != 1 || r.ErroCheckIn() == nil {
		t.Fatalf("2ª rodada indisponível devia falhar o check-in: %+v", r)
	}
	liberarConsulta(t, h, x.b.loja, cnpjLoja)
	reg.mu.Lock()
	reg.falha = nil
	reg.mu.Unlock()
	if r = h.app.Fiscal.ConsultarComprasAgendado(ctx); r.ComErro != 0 || r.ErroCheckIn() != nil {
		t.Fatalf("rodada boa: %+v", r)
	}
	if e := lerConsulta(t, h, x.b.loja, cnpjLoja); strings.HasPrefix(e.Resultado, "Erro") {
		t.Fatalf("o resultado devia limpar o erro: %+v", e)
	}
}
