package retencao

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sync/atomic"
	"testing"
	"time"
)

func rotinaFalsa(nome string, intervalo, atraso time.Duration, f func(context.Context) (int64, error)) Rotina {
	return Rotina{Nome: nome, Tabelas: []string{"tabela_qualquer"}, Regra: "teste", Intervalo: intervalo, Atraso: atraso, Executar: f}
}

// Nenhuma tabela protegida aceita rotina, e nenhuma rotina de SQL puro do DB-01 toca uma.
func TestProtegidasSemRotina(t *testing.T) {
	for tab := range Protegidas {
		r := rotinaFalsa("x-teste", time.Hour, 0, func(context.Context) (int64, error) { return 0, nil })
		r.Tabelas = []string{"tabela_qualquer", tab}
		if Validar(r) == nil {
			t.Errorf("tabela protegida %s aceita", tab)
		}
	}
	nomes := map[string]bool{}
	for _, g := range RegrasSQL {
		if _, p := Protegidas[g.Tabela]; p {
			t.Errorf("a regra %s toca a tabela protegida %s", g.Nome, g.Tabela)
		}
		if _, p := Excecoes[g.Tabela]; p {
			t.Errorf("a regra %s toca a tabela de exceção %s", g.Nome, g.Tabela)
		}
		if nomes[g.Nome] {
			t.Errorf("nome repetido: %s", g.Nome)
		}
		nomes[g.Nome] = true
		if g.Condicao == "" || g.Intervalo <= 0 || !nomeValido.MatchString(g.Nome) {
			t.Errorf("regra incompleta: %+v", g)
		}
	}
	// Exceções autorizadas, cada uma com a decisão escrita: o audit_log (R-13) e a trilha de acesso (PERM-27, que só perde a partição
	// mensal inteira). Qualquer outra tabela entrando aqui reprova o teste: acrescentar uma exige decisão do Rafael e esta lista.
	autorizadas := map[string]bool{"audit_log": true, "acesso_log": true}
	if len(Excecoes) != len(autorizadas) {
		t.Errorf("as únicas exceções autorizadas são audit_log (R-13) e acesso_log (PERM-27): %v", Excecoes)
	}
	for tab, decisao := range Excecoes {
		if !autorizadas[tab] || decisao == "" {
			t.Errorf("exceção não autorizada ou sem decisão escrita: %s", tab)
		}
	}
	for tab := range Excecoes {
		if _, p := Protegidas[tab]; p {
			t.Errorf("%s está nas duas listas", tab)
		}
	}
	// as tabelas fiscais e financeiras mais importantes precisam estar na lista
	for _, tab := range []string{"notas_fiscais", "nota_eventos", "nota_envios", "notas_servico", "lancamentos", "lancamento_baixas", "boletos", "pedidos", "compras"} {
		if _, ok := Protegidas[tab]; !ok {
			t.Errorf("%s deveria ser protegida", tab)
		}
	}
}

func TestValidarRotina(t *testing.T) {
	ok := func(context.Context) (int64, error) { return 0, nil }
	for nome, r := range map[string]Rotina{
		"nome ruim":     rotinaFalsa("Nome Ruim", time.Hour, 0, ok),
		"sem executor":  rotinaFalsa("sem-executor", time.Hour, 0, nil),
		"sem tabela":    {Nome: "sem-tabela", Regra: "r", Executar: ok},
		"sem regra":     {Nome: "sem-regra", Tabelas: []string{"t"}, Executar: ok},
		"audit sem exc": {Nome: "audit-sem", Tabelas: []string{"audit_log"}, Regra: "r", Executar: ok},
	} {
		if Validar(r) == nil {
			t.Errorf("%s: aceita", nome)
		}
	}
	com := rotinaFalsa("audit-com", time.Hour, 0, ok)
	com.Tabelas, com.Excecao = []string{"audit_log"}, Excecoes["audit_log"]
	if err := Validar(com); err != nil {
		t.Errorf("audit_log com a exceção declarada: %v", err)
	}
	reg := NovoRegistro()
	if err := reg.Registrar(rotinaFalsa("repetida", time.Hour, 0, ok)); err != nil {
		t.Fatal(err)
	}
	if reg.Registrar(rotinaFalsa("repetida", time.Hour, 0, ok)) == nil {
		t.Error("nome repetido aceito")
	}
	if err := reg.Registrar(rotinaFalsa("desligada", 0, 0, ok)); err != nil || len(reg.Rotinas()) != 1 {
		t.Errorf("rotina com intervalo zero deve ficar desligada: %v %d", err, len(reg.Rotinas()))
	}
}

// Um só agendador roda cada rotina no seu ritmo, conta o que foi apagado, sobrevive a erro e a pânico e para com o contexto.
func TestAgendadorUnico(t *testing.T) {
	var a, b, ruim atomic.Int64
	reg := NovoRegistro()
	must := func(r Rotina) {
		if err := reg.Registrar(r); err != nil {
			t.Fatal(err)
		}
	}
	must(rotinaFalsa("rapida", time.Minute, 0, func(context.Context) (int64, error) { a.Add(1); return 7, nil }))
	must(rotinaFalsa("atrasada", time.Minute, time.Hour, func(context.Context) (int64, error) { b.Add(1); return 1, nil }))
	must(rotinaFalsa("quebra", time.Minute, 0, func(context.Context) (int64, error) {
		if ruim.Add(1) == 1 {
			panic("boom")
		}
		return 0, errors.New("falhou")
	}))
	ctx, cancel := context.WithCancel(context.Background())
	pronto := reg.Iniciar(ctx)
	deadline := time.After(3 * time.Second)
	for a.Load() < 1 || ruim.Load() < 1 {
		select {
		case <-deadline:
			t.Fatal("as rotinas não rodaram")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case <-pronto:
	case <-time.After(3 * time.Second):
		t.Fatal("o agendador não parou")
	}
	if b.Load() != 0 {
		t.Fatal("a rotina com atraso inicial rodou cedo demais")
	}
	est := reg.Estatisticas()
	if est["rapida"].Rodadas != 1 || est["rapida"].Apagadas != 7 || !est["rapida"].UltimoOK {
		t.Fatalf("estatística da rápida: %+v", est["rapida"])
	}
	if est["quebra"].Erros < 1 || est["quebra"].UltimoOK {
		t.Fatalf("estatística da que quebra: %+v", est["quebra"])
	}
	// Rodar direto usa o mesmo caminho e conta
	if n, err := reg.Rodar(context.Background(), "rapida"); err != nil || n != 7 || reg.Estatisticas()["rapida"].Apagadas != 14 {
		t.Fatalf("Rodar: %d %v", n, err)
	}
	if _, err := reg.Rodar(context.Background(), "inexistente"); err == nil {
		t.Fatal("rotina inexistente aceita")
	}
}

// Uma rotina lenta não atrasa as outras: cada uma tem a própria goroutine.
func TestRotinaLentaNaoAtrasaAsOutras(t *testing.T) {
	reg := NovoRegistro()
	liberar := make(chan struct{})
	var rapida atomic.Int64
	if err := reg.Registrar(rotinaFalsa("lenta", time.Hour, 0, func(ctx context.Context) (int64, error) {
		select {
		case <-liberar:
		case <-ctx.Done():
		}
		return 0, nil
	})); err != nil {
		t.Fatal(err)
	}
	if err := reg.Registrar(rotinaFalsa("rapida", time.Hour, 0, func(context.Context) (int64, error) { rapida.Add(1); return 0, nil })); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	pronto := reg.Iniciar(ctx)
	deadline := time.After(3 * time.Second)
	for rapida.Load() < 1 {
		select {
		case <-deadline:
			t.Fatal("a rotina rápida esperou a lenta")
		case <-time.After(10 * time.Millisecond):
		}
	}
	close(liberar)
	cancel()
	<-pronto
}

// Estourar o tempo da rodada cancela o contexto da rotina.
func TestTempoMaximoDaRodada(t *testing.T) {
	antes := TempoMaximoRodada
	TempoMaximoRodada = 50 * time.Millisecond
	defer func() { TempoMaximoRodada = antes }()
	reg := NovoRegistro()
	if err := reg.Registrar(rotinaFalsa("trava", time.Hour, 0, func(ctx context.Context) (int64, error) {
		<-ctx.Done()
		return 0, ctx.Err()
	})); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Rodar(context.Background(), "trava"); err == nil {
		t.Fatal("a rodada devia ter estourado o tempo")
	}
}

// Tabela nova com nome de fiscal, financeiro ou contábil precisa estar em Protegidas, ou aqui, com o motivo de ser só cadastro ou
// configuração (sem dado que a lei mande guardar). Lê as migrations: quem cria tabela assim decide na hora, não depois do incidente.
func TestTabelasFiscaisFinanceirasNomeadas(t *testing.T) {
	cadastros := map[string]string{
		"banco_api_conexoes": "configuração", "boleto_configuracoes": "configuração", "cartao_config": "configuração",
		"conciliacao_regras": "configuração", "contab_contas_apoio": "cadastro", "contab_contrib_regras": "configuração",
		"contab_depara": "cadastro", "contab_layout_config": "configuração", "fiscal_grupos": "cadastro", "fiscal_intermediadores": "cadastro",
		"fiscal_lojas": "configuração", "fiscal_naturezas": "cadastro", "fiscal_naturezas_padroes_loja": "cadastro", "fiscal_regras_ncm": "cadastro",
		"nfse_atividades": "cadastro", "nfse_lojas": "configuração", "pacote_contador_config": "configuração",
		"pedido_aberturas": "rastreio de abertura da proposta (CRM-G12), não é documento",
	}
	prefixos := regexp.MustCompile(`^(nota_|notas_|mdfe_|nfse_|fiscal_|lancamento|boleto|cartao_|contab_|extrato|adiantamento|credito|cheque|comissao_|conciliacao|mp_|banco_api|caixa_|vale|pedido_|compra|devolucao|estoque_mov|transferenc|pacote|sped|efd)`)
	criar := regexp.MustCompile(`(?m)^\s*CREATE TABLE(?: IF NOT EXISTS)? +([a-z_0-9]+)`)
	arquivos, err := filepath.Glob("../../../migrations/*.sql")
	if err != nil || len(arquivos) == 0 {
		t.Fatalf("migrations não encontradas: %v", err)
	}
	for _, a := range arquivos {
		b, err := os.ReadFile(a)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range criar.FindAllStringSubmatch(string(b), -1) {
			tab := m[1]
			if !prefixos.MatchString(tab) {
				continue
			}
			_, protegida := Protegidas[tab]
			_, cadastro := cadastros[tab]
			if !protegida && !cadastro {
				t.Errorf("%s (%s): tabela com nome fiscal/financeiro fora de Protegidas; acrescente em protegidas.go ou, se é só cadastro, na lista deste teste", tab, filepath.Base(a))
			}
			if protegida && cadastro {
				t.Errorf("%s está protegida e marcada como cadastro", tab)
			}
		}
	}
}
