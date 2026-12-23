package mcpserver

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/vendas"
)

// ROB-147: o que o pedido não traz sai do registro gravado.

// preenchida devolve um registro com todos os campos fora do valor zero.
func preenchida[T any]() *T {
	var r T
	v := reflect.ValueOf(&r).Elem()
	for i := range v.NumField() {
		f := v.Field(i)
		switch f.Interface().(type) {
		case bool:
			f.SetBool(true)
		case string:
			f.SetString("gravado")
		case int:
			f.SetInt(7)
		case uuid.UUID:
			f.Set(reflect.ValueOf(uuid.New()))
		case *uuid.UUID:
			id := uuid.New()
			f.Set(reflect.ValueOf(&id))
		case []uuid.UUID:
			f.Set(reflect.ValueOf([]uuid.UUID{uuid.New()}))
		case time.Time:
			f.Set(reflect.ValueOf(time.Now()))
		default:
			panic("tipo sem valor de teste: " + f.Type().String())
		}
	}
	return &r
}

// mantido confere, campo a campo da entrada do service, que o valor é o do registro. Campo novo no service que a ferramenta
// não leve falha aqui.
func mantido(t *testing.T, entrada, registro any, doPedido ...string) {
	t.Helper()
	e, r := reflect.ValueOf(entrada), reflect.ValueOf(registro).Elem()
	for _, f := range reflect.VisibleFields(e.Type()) {
		if f.Anonymous || f.Name == "Versao" || f.Name == "SoSeNaoEmUso" || slices.Contains(doPedido, f.Name) {
			continue
		}
		v := e.FieldByIndex(f.Index)
		if v.Kind() == reflect.Pointer && r.FieldByName(f.Name).Kind() != reflect.Pointer && !v.IsNil() {
			v = v.Elem()
		}
		if !reflect.DeepEqual(v.Interface(), r.FieldByName(f.Name).Interface()) {
			t.Errorf("%T.%s = %v, quer o gravado %v", entrada, f.Name, v, r.FieldByName(f.Name))
		}
	}
}

func TestSituacaoMantemOQueNaoVeio(t *testing.T) {
	p := preenchida[vendas.SituacaoPedido]()
	ep, err := entradaSituacaoPedido(SalvarSituacaoPedidoIn{Nome: "Novo", Cor: "azul"}, p)
	if err != nil {
		t.Fatal(err)
	}
	mantido(t, ep, p, "Nome", "Cor")
	if !ep.SoSeNaoEmUso || ep.Versao == nil || !ep.Versao.Equal(p.AtualizadoEm) || ep.Nome != "Novo" || ep.Cor != "azul" {
		t.Errorf("pedido: %+v", ep)
	}
	c := preenchida[estoque.SituacaoCompra]()
	ec := entradaSituacaoCompra(SalvarSituacaoCompraIn{Nome: "Novo", Cor: "azul", Lancamento: "nao"}, c)
	mantido(t, ec, c, "Nome", "Cor", "Lancamento")
	f := preenchida[financeiro.FinSituacao]()
	ef := entradaSituacaoFinanceiro(SalvarSituacaoFinanceiroIn{Nome: "Novo", Cor: "azul"}, f)
	mantido(t, ef, f, "Nome", "Cor")
	if ec.Versao == nil || ef.Versao == nil {
		t.Error("sem versao no pedido vale a lida")
	}
}

// O que o pedido traz vale, mesmo falso ou vazio; a versão do agente também.
func TestSituacaoTrocaOQueVeio(t *testing.T) {
	p := preenchida[vendas.SituacaoPedido]()
	msg := uuid.New()
	var in SalvarSituacaoPedidoIn
	if err := json.Unmarshal([]byte(`{"nome":"N","cor":"azul","versao":"2026-01-02T03:04:05Z","padrao":false,"permite_edicao":false,
		"reserva_estoque":false,"mensagem_id":"`+msg.String()+`","sugere_venda_id":"nenhuma","grupos_bloqueados":[],"nota_produto":"nao"}`), &in); err != nil {
		t.Fatal(err)
	}
	e, err := entradaSituacaoPedido(in, p)
	if err != nil {
		t.Fatal(err)
	}
	if e.Padrao || *e.PermiteEdicao || e.ReservaEstoque || e.SugereVendaID != nil || *e.MensagemID != msg || e.GruposBloqueados == nil ||
		len(e.GruposBloqueados) != 0 || e.NotaProduto != "nao" || e.Versao.Year() != 2026 || e.Versao.Month() != 1 {
		t.Errorf("o enviado deveria valer: %+v", e)
	}
	if !e.LancaEstoque || !*e.ExibirLink {
		t.Errorf("o não enviado continua: %+v", e)
	}
	vazio := ""
	if _, err := entradaSituacaoPedido(SalvarSituacaoPedidoIn{MensagemID: &vazio}, p); err == nil {
		t.Error("referência vazia não é id nem «nenhuma»")
	}
}

// Situação nova segue com os padrões do service (nil = ligado) e sem versão.
func TestSituacaoNovaUsaOPadraoDoService(t *testing.T) {
	e, err := entradaSituacaoPedido(SalvarSituacaoPedidoIn{Nome: "N", Cor: "azul"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if e.PermiteEdicao != nil || e.ExibirListagem != nil || e.ExibirLink != nil || e.ReservaEstoque || e.Versao != nil {
		t.Errorf("situação nova: %+v", e)
	}
}

// A tela de aprovação (MCP-68) mostra só o que muda: o mantido não aparece, e tirar a mensagem aparece.
func TestSituacaoAprovacaoNaoAnunciaPerdaDoMantido(t *testing.T) {
	b := construir(depsComTudo())
	p := preenchida[vendas.SituacaoPedido]()
	estado, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, nome := range []string{"salvar_situacao_pedido", "salvar_situacao_compra", "salvar_situacao_financeiro"} {
		g := gravacoes[nome].Gravacao
		g.Campos = camposDoRegistro(b.escritas[nome].entrada, g.Envelope)
		// «etapa» é obrigatória no pedido da situação de pedido; as outras duas não a têm
		d := aprovacaomcp.Detalhes([]byte(`{"id":"x","etapa":"gravado","nome":"Novo","cor":"gravado","padrao":null}`), estado, &g)
		if nome != "salvar_situacao_pedido" {
			d = slices.DeleteFunc(d, func(x aprovacaomcp.McpDetalhe) bool { return x.Campo == "Etapa" })
		}
		if len(d) != 1 || d[0].Campo != "Nome" {
			t.Errorf("%s: %+v", nome, d)
		}
	}
	g := gravacoes["salvar_situacao_pedido"].Gravacao
	g.Campos = camposDoRegistro(b.escritas["salvar_situacao_pedido"].entrada, g.Envelope)
	d := aprovacaomcp.Detalhes([]byte(`{"etapa":"gravado","nome":"gravado","cor":"gravado","mensagem_id":"nenhuma","reserva_estoque":false}`), estado, &g)
	if len(d) != 2 {
		t.Errorf("tirar a mensagem e desligar a reserva aparecem: %+v", d)
	}
	d = aprovacaomcp.Detalhes([]byte(`{"etapa":"gravado","nome":"gravado","cor":"gravado","grupos_bloqueados":[]}`), estado, &g)
	if len(d) != 1 || d[0].Campo != "Grupos bloqueados" || d[0].Antes == "—" {
		t.Errorf("liberar todos os grupos aparece: %+v", d)
	}
}
