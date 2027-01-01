package app_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/fiscal/notas"
)

// FIS-04: alerta do sino da consulta agendada e ciência automática. A SEFAZ é sempre a falsa (registroDFe/destinatarioFalso).

func avisosSinoDe(t *testing.T, c *client, tipo string) int {
	t.Helper()
	n := 0
	for _, a := range notifs(t, c, "?per_page=100").Items {
		if a.Aviso == tipo {
			n++
		}
	}
	return n
}

func falhasDaLoja(t *testing.T, h *harness, loja any) (falhas int, avisada bool) {
	t.Helper()
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT consulta_auto_falhas, consulta_auto_avisada_em IS NOT NULL FROM fiscal_lojas WHERE loja_id=$1`, loja).Scan(&falhas, &avisada); err != nil {
		t.Fatal(err)
	}
	return
}

func TestFiscalConsultaAlertaDaTerceiraFalhaEVolta(t *testing.T) {
	reg := &registroDFe{falha: map[string]error{cnpjLoja: errors.New("Rejeição 656: Consumo Indevido")}}
	h, c, x := cenarioEmissao(t, "Consulta alerta sino", reg.fabrica(), false)
	ctx := context.Background()
	rodada := func() notas.RodadaConsulta {
		liberarConsulta(t, h, x.b.loja, cnpjLoja)
		return h.app.Fiscal.ConsultarComprasAgendado(ctx)
	}
	// o primeiro registro precisa existir para liberarConsulta achar a chave
	if r := h.app.Fiscal.ConsultarComprasAgendado(ctx); r.ComErro != 1 {
		t.Fatalf("a falha da loja conta na rodada: %+v", r)
	}
	if got := avisosSinoDe(t, c, "consulta_notas_falhando"); got != 0 {
		t.Fatalf("1 falha não avisa: %d", got)
	}
	rodada()
	if f, av := falhasDaLoja(t, h, x.b.loja); f != 2 || av || avisosSinoDe(t, c, "consulta_notas_falhando") != 0 {
		t.Fatalf("2 falhas não avisam: %d %v", f, av)
	}
	rodada()
	if f, av := falhasDaLoja(t, h, x.b.loja); f != 3 || !av {
		t.Fatalf("a 3ª falha avisa: %d %v", f, av)
	}
	p := notifs(t, c, "?per_page=100")
	var achou bool
	for _, a := range p.Items {
		if a.Aviso == "consulta_notas_falhando" {
			achou = true
			if a.Importancia != "atencao" || a.Categoria != "fiscal" || a.Link != "/fiscal/notas-compras" || a.LojaID == nil || *a.LojaID != x.b.loja {
				t.Fatalf("aviso: %+v", a)
			}
			if !strings.Contains(a.Texto, "656") || !strings.Contains(a.Texto, "3 vezes") {
				t.Fatalf("o texto diz o motivo: %q", a.Texto)
			}
		}
	}
	if !achou {
		t.Fatalf("a 3ª falha não avisou: %+v", p.Items)
	}
	rodada() // 4ª: não repete
	if got := avisosSinoDe(t, c, "consulta_notas_falhando"); got != 1 {
		t.Fatalf("a 4ª falha repetiu o aviso: %d", got)
	}
	// o sucesso zera e avisa a volta, uma vez só
	reg.mu.Lock()
	delete(reg.falha, cnpjLoja)
	reg.mu.Unlock()
	if r := rodada(); r.ComErro != 0 {
		t.Fatalf("rodada: %+v", r)
	}
	if f, av := falhasDaLoja(t, h, x.b.loja); f != 0 || av {
		t.Fatalf("o sucesso zera: %d %v", f, av)
	}
	if avisosSinoDe(t, c, "consulta_notas_voltou") != 1 {
		t.Fatal("faltou o aviso de volta ao normal")
	}
	rodada()
	if avisosSinoDe(t, c, "consulta_notas_voltou") != 1 {
		t.Fatal("o aviso de volta repetiu")
	}
	// falhando de novo: um novo ciclo de aviso
	reg.mu.Lock()
	reg.falha[cnpjLoja] = errors.New("Rejeição 656: Consumo Indevido")
	reg.mu.Unlock()
	rodada()
	rodada()
	rodada()
	if got := avisosSinoDe(t, c, "consulta_notas_falhando"); got != 2 {
		t.Fatalf("novo ciclo de falhas deveria avisar de novo: %d", got)
	}
}

func TestFiscalConsultaAlertaSoParaQuemTemAcessoEPermissao(t *testing.T) {
	reg := &registroDFe{falha: map[string]error{cnpjLoja: errors.New("conexão recusada pela SEFAZ")}}
	h, admin, x := cenarioEmissao(t, "Consulta alerta destino", reg.fabrica(), false)
	outraLoja := lojaDFe(t, h, x.b.loja, "Outra loja", "11444777000161", false)
	comAcesso := usuarioComLojas(t, h, admin, "Fiscal da loja", []string{"fiscal.notas.ver"}, []string{x.b.loja})
	semAcesso := usuarioComLojas(t, h, admin, "Fiscal de outra", []string{"fiscal.notas.ver"}, []string{outraLoja.String()})
	semPermissao := usuarioComLojas(t, h, admin, "Sem permissao", []string{"fiscal.compras.ver"}, []string{x.b.loja})
	ctx := context.Background()
	h.app.Fiscal.ConsultarComprasAgendado(ctx)
	for range 2 {
		liberarConsulta(t, h, x.b.loja, cnpjLoja)
		h.app.Fiscal.ConsultarComprasAgendado(ctx)
	}
	if avisosSinoDe(t, admin, "consulta_notas_falhando") != 1 || avisosSinoDe(t, comAcesso, "consulta_notas_falhando") != 1 {
		t.Fatal("quem acessa a loja e tem fiscal.notas.ver recebe")
	}
	if avisosSinoDe(t, semAcesso, "consulta_notas_falhando") != 0 {
		t.Fatal("loja sem acesso recebeu o aviso")
	}
	if avisosSinoDe(t, semPermissao, "consulta_notas_falhando") != 0 {
		t.Fatal("sem fiscal.notas.ver recebeu o aviso")
	}
}

// resumosEmCompras grava n notas de compras que chegaram só em resumo (sem nfeProc) na loja.
func resumosEmCompras(t *testing.T, h *harness, loja string, de, n int) []string {
	t.Helper()
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM lojas WHERE id=$1`, loja).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	var chaves []string
	for i := range n {
		k := chaveTeste("22333444000181", 55, 1, de+i)
		chaves = append(chaves, k)
		if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO notas_compras(id,tenant_id,loja_id,tipo,chave,numero,serie,emissao,fornecedor_nome,valor_total,xml,busca)
			VALUES($1,$2,$3,'nfe',$4,$5,'1','2026-11-01','Fornecedor teste',20,$6,'')`, uuid.Must(uuid.NewV7()), tenant, loja, k, fmt.Sprint(de+i),
			fmt.Sprintf(`<resNFe><chNFe>%s</chNFe></resNFe>`, k)); err != nil {
			t.Fatal(err)
		}
	}
	return chaves
}

func manifestadas(t *testing.T, h *harness, loja string) int {
	t.Helper()
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM notas_compras WHERE loja_id=$1 AND manifestacao='ciencia' AND manifestacao_enviada`, loja).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFiscalConsultaCienciaAutomaticaDesligadaNuncaManifesta(t *testing.T) {
	reg := &registroDFe{}
	h, _, x := cenarioEmissao(t, "Ciencia auto desligada", reg.fabrica(), false)
	resumosEmCompras(t, h, x.b.loja, 9000, 3)
	r := h.app.Fiscal.ConsultarComprasAgendado(context.Background())
	if r.Cienciadas != 0 || manifestadas(t, h, x.b.loja) != 0 {
		t.Fatalf("ciência automática desligada manifestou: %+v", r)
	}
	var ligada bool
	h.db.Sys.QueryRow(context.Background(), `SELECT ciencia_automatica FROM fiscal_lojas WHERE loja_id=$1`, x.b.loja).Scan(&ligada)
	if ligada {
		t.Fatal("o padrão é desligado")
	}
}

func TestFiscalConsultaCienciaAutomaticaSoResumoLimiteEIdempotencia(t *testing.T) {
	reg := &registroDFe{}
	h, c, x := cenarioEmissao(t, "Ciencia auto ligada", reg.fabrica(), false)
	ctx := context.Background()
	// a opção entra e sai pela configuração da loja (HTTP e MCP usam o mesmo corpo)
	var cfg map[string]any
	c.do("GET", "/v1/fiscal/config", nil).JSON(&cfg)
	if cfg["ciencia_automatica"] != false {
		t.Fatalf("a leitura traz a opção desligada: %v", cfg["ciencia_automatica"])
	}
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"ciencia_automatica": true})), 200)
	c.do("GET", "/v1/fiscal/config", nil).JSON(&cfg)
	if cfg["ciencia_automatica"] != true {
		t.Fatalf("a opção não foi gravada: %v", cfg["ciencia_automatica"])
	}
	resumosEmCompras(t, h, x.b.loja, 9100, 25)
	// uma nota com o XML completo e uma já manifestada não entram
	var tenant uuid.UUID
	h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lojas WHERE id=$1`, x.b.loja).Scan(&tenant)
	kProc, kJa := chaveTeste("22333444000181", 55, 1, 9300), chaveTeste("22333444000181", 55, 1, 9301)
	for _, n := range []struct{ k, xml, man string }{{kProc, `<nfeProc><NFe/></nfeProc>`, ""}, {kJa, `<resNFe/>`, "confirmacao"}} {
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO notas_compras(id,tenant_id,loja_id,tipo,chave,numero,serie,emissao,valor_total,xml,busca,manifestacao)
			VALUES($1,$2,$3,'nfe',$4,'1','1','2026-11-01',20,$5,'',NULLIF($6,''))`, uuid.Must(uuid.NewV7()), tenant, x.b.loja, n.k, n.xml, n.man); err != nil {
			t.Fatal(err)
		}
	}
	r := h.app.Fiscal.ConsultarComprasAgendado(ctx)
	// a consulta ainda traz o resumo da própria rodada (chave 7001): 20 no máximo por rodada
	if r.Cienciadas != 20 || manifestadas(t, h, x.b.loja) != 20 {
		t.Fatalf("o teto é 20 por rodada: %+v (%d)", r, manifestadas(t, h, x.b.loja))
	}
	r = h.app.Fiscal.ConsultarComprasAgendado(ctx)
	if r.Cienciadas != 6 || manifestadas(t, h, x.b.loja) != 26 {
		t.Fatalf("a rodada seguinte manifesta o resto (25 + o resumo da consulta - 20): %+v (%d)", r, manifestadas(t, h, x.b.loja))
	}
	if r = h.app.Fiscal.ConsultarComprasAgendado(ctx); r.Cienciadas != 0 {
		t.Fatalf("idempotente: nada novo para manifestar: %+v", r)
	}
	var man, enviadaProc int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FILTER (WHERE chave=$2 AND manifestacao IS NULL), count(*) FILTER (WHERE chave=$3 AND manifestacao='confirmacao') FROM notas_compras WHERE loja_id=$1`, x.b.loja, kProc, kJa).Scan(&man, &enviadaProc)
	if man != 1 || enviadaProc != 1 {
		t.Fatalf("a nota com XML completo e a já manifestada não mudam: %d %d", man, enviadaProc)
	}
	// só ciência: nenhum outro tipo de evento
	var outras int
	h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM notas_compras WHERE loja_id=$1 AND manifestacao IN ('desconhecimento','nao_realizada')`, x.b.loja).Scan(&outras)
	if outras != 0 {
		t.Fatalf("a ciência automática nunca desconhece: %d", outras)
	}
}

func TestIsolamentoConsultaAlerta(t *testing.T) {
	reg := &registroDFe{falha: map[string]error{cnpjLoja: errors.New("conexão recusada pela SEFAZ")}}
	h, _, xa := cenarioEmissao(t, "Consulta alerta A", reg.fabrica(), false)
	b, emailB := h.empresa("Consulta alerta B")
	xb := montarFiscal(t, b)
	h.app.Fiscal.ConsultarComprasAgendado(context.Background())
	if f, _ := falhasDaLoja(t, h, xa.b.loja); f != 1 {
		t.Fatalf("a falha da A não foi contada: %d", f)
	}
	if f, _ := falhasDaLoja(t, h, xb.b.loja); f != 0 {
		t.Fatalf("a falha da A vazou para a B: %d", f)
	}
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM fiscal_lojas WHERE consulta_auto_falhas > 0 OR ciencia_automatica`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS sem tenant: %d %v", n, err)
	}
	txEmpresa(t, h, tenantDe(t, h, emailB), false, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM fiscal_lojas WHERE consulta_auto_falhas > 0`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("a B enxergou %d falha(s) da A", n)
		}
		return nil
	})
}
