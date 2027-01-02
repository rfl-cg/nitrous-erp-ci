package itens

import (
	"encoding/json"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/audit"
)

// TEST-112: o sigilo do custo no cadastro do item. Na ficha (ocultarCustos), quem não tem relatorios.custos.ver nem
// itens.produtos.editar não vê custo, despesas, custo médio, preço de fornecedor, margem nem preço sugerido (que é custo × margem).
// No histórico de alterações (semCustoNoHistorico) o corte é mais estrito: só relatorios.custos.ver vê o de/para de custo.
// Segurança: um campo novo de custo sem tratamento é vazamento.

const (
	segredoCusto   = "7777.77"
	segredoDespesa = "3333.33"
	segredoOutras  = "1111.11"
	segredoFinal   = "9999.99"
	segredoMedio   = "5555.55"
	segredoForn    = "2222.22"
	segredoLucro   = "88.88"
	segredoSug     = "66.66"
	segredoValSug  = "4444.44"
)

var tabelaA = uuid.MustParse("00000000-0000-4000-8000-0000000000aa")
var tabelaB = uuid.MustParse("00000000-0000-4000-8000-0000000000bb")

func itemComTodosOsCustos() Item {
	medio := segredoMedio
	forn1, forn2 := segredoForn, "1.50"
	prazo := 7
	origem := 0
	return Item{
		ID: uuid.MustParse("00000000-0000-4000-8000-000000000001"), Tipo: Produto, Nome: "Cerveja lata 350 ml", Codigo: "CERV-1",
		Ativo: true, MovimentaEstoque: true, PossuiVariacoes: true, ComissaoPct: "5.00",
		Custo: segredoCusto, DespesasAcessorias: segredoDespesa, OutrasDespesas: segredoOutras, CustoFinal: segredoFinal, CustoMedio: &medio,
		ValorVenda: "12.90", NCM: "22030000", Origem: &origem,
		Precos: []Preco{
			{TabelaID: tabelaA, TabelaNome: "Varejo", Padrao: true, LucroPct: segredoLucro, LucroSugerido: segredoSug, ValorSugerido: segredoValSug, Valor: "12.90"},
			{TabelaID: tabelaB, TabelaNome: "Atacado", LucroPct: "10.00", LucroSugerido: "8.00", ValorSugerido: "11.00", Valor: "10.50"},
		},
		Fornecedores: []FornecedorItem{
			{FornecedorID: uuid.MustParse("00000000-0000-4000-8000-0000000000f1"), Nome: "Distribuidora Teste", CodigoNoFornecedor: "X1", PrazoDias: &prazo, Preco: &forn1},
			{FornecedorID: uuid.MustParse("00000000-0000-4000-8000-0000000000f2"), Nome: "Outra Distribuidora", Preco: &forn2},
		},
		Variacoes: []Variacao{{ID: uuid.MustParse("00000000-0000-4000-8000-0000000000c1"), Variacao: "Lata 350 ml", Valor: ptrTxt("13.50")}, {Variacao: "Long neck"}},
		Lojas:     []EstoqueLoja{{LojaID: uuid.MustParse("00000000-0000-4000-8000-0000000000d1"), LojaNome: "Matriz", Minimo: "5", Atual: "40"}},
		CriadoEm:  time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
	}
}

var todosOsSegredos = []string{segredoCusto, segredoDespesa, segredoOutras, segredoFinal, segredoMedio, segredoForn, segredoLucro, segredoSug, segredoValSug}

func TestOcultarCustosEscondeTudoQueECusto(t *testing.T) {
	it := itemComTodosOsCustos()
	it.ocultarCustos()

	if it.Custo != "" || it.CustoFinal != "" || it.DespesasAcessorias != "" || it.OutrasDespesas != "" || it.CustoMedio != nil {
		t.Errorf("custo da ficha vazou: %q %q %q %q %v", it.Custo, it.CustoFinal, it.DespesasAcessorias, it.OutrasDespesas, it.CustoMedio)
	}
	for i, f := range it.Fornecedores {
		if f.Preco != nil {
			t.Errorf("preço do fornecedor %d vazou: %s", i, *f.Preco)
		}
	}
	for i, p := range it.Precos {
		if p.LucroPct != "" || p.LucroSugerido != "" || p.ValorSugerido != "" {
			t.Errorf("preço %d (%s) vazou margem ou sugestão: %q %q %q", i, p.TabelaNome, p.LucroPct, p.LucroSugerido, p.ValorSugerido)
		}
	}
	// o que a API devolve (JSON) também não carrega nenhum dos valores de custo, em nenhum lugar
	raw, err := json.Marshal(it)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range todosOsSegredos {
		if strings.Contains(string(raw), s) {
			t.Errorf("o JSON da ficha ainda tem %s: %s", s, raw)
		}
	}
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	for _, chave := range []string{"custo", "custo_final", "custo_medio", "despesas_acessorias", "outras_despesas"} {
		if _, ok := m[chave]; ok {
			t.Errorf("a chave %q ainda aparece no JSON (omitempty deveria tirá-la)", chave)
		}
	}
}

func TestOcultarCustosNaoMexeNoResto(t *testing.T) {
	got := itemComTodosOsCustos()
	got.ocultarCustos()

	quer := itemComTodosOsCustos()
	quer.Custo, quer.CustoFinal, quer.DespesasAcessorias, quer.OutrasDespesas, quer.CustoMedio = "", "", "", "", nil
	for i := range quer.Fornecedores {
		quer.Fornecedores[i].Preco = nil
	}
	for i := range quer.Precos {
		quer.Precos[i].LucroPct, quer.Precos[i].LucroSugerido, quer.Precos[i].ValorSugerido = "", "", ""
	}
	if !reflect.DeepEqual(got, quer) {
		t.Errorf("ocultarCustos mexeu em mais do que o custo:\n got  %+v\n quer %+v", got, quer)
	}
	// o preço de venda (da ficha, das tabelas e da variação) continua, e o nome do fornecedor também
	if got.ValorVenda != "12.90" || got.Precos[0].Valor != "12.90" || got.Precos[1].Valor != "10.50" || *got.Variacoes[0].Valor != "13.50" {
		t.Errorf("preço de venda mudou: %+v", got)
	}
	if got.Fornecedores[0].Nome != "Distribuidora Teste" || got.Fornecedores[0].PrazoDias == nil || *got.Fornecedores[0].PrazoDias != 7 {
		t.Errorf("dados do fornecedor mudaram: %+v", got.Fornecedores[0])
	}
}

func TestOcultarCustosEmItemVazioENaoRepete(t *testing.T) {
	var it Item
	it.ocultarCustos() // sem preços, sem fornecedores, sem custo médio: não entra em pânico
	if !reflect.DeepEqual(it, Item{}) {
		t.Errorf("item vazio mudou: %+v", it)
	}
	a := itemComTodosOsCustos()
	a.ocultarCustos()
	b := itemComTodosOsCustos()
	b.ocultarCustos()
	b.ocultarCustos()
	if !reflect.DeepEqual(a, b) {
		t.Error("ocultar duas vezes dá resultado diferente")
	}
}

// preenche põe um texto em cada campo de texto (string e *string) da árvore de Item, seguindo structs e fatias de struct,
// e anota o caminho «Tipo.Campo» de cada um.
func preencher(v reflect.Value, caminhos map[string]bool) {
	switch v.Kind() {
	case reflect.Struct:
		tp := v.Type()
		for i := 0; i < v.NumField(); i++ {
			f := tp.Field(i)
			if !f.IsExported() {
				continue
			}
			fv := v.Field(i)
			caminho := tp.Name() + "." + f.Name
			switch {
			case fv.Kind() == reflect.String:
				fv.SetString("x")
				caminhos[caminho] = true
			case fv.Kind() == reflect.Pointer && fv.Type().Elem().Kind() == reflect.String:
				s := "x"
				fv.Set(reflect.ValueOf(&s).Convert(fv.Type()))
				caminhos[caminho] = true
			case fv.Kind() == reflect.Slice && fv.Type().Elem().Kind() == reflect.Struct:
				fv.Set(reflect.MakeSlice(fv.Type(), 1, 1))
				preencher(fv.Index(0), caminhos)
			case fv.Kind() == reflect.Struct && fv.Type().PkgPath() != "time":
				preencher(fv, caminhos)
			}
		}
	}
}

// restantes devolve os caminhos de texto que continuam preenchidos.
func restantes(v reflect.Value, out map[string]bool) {
	if v.Kind() != reflect.Struct {
		return
	}
	tp := v.Type()
	for i := 0; i < v.NumField(); i++ {
		f := tp.Field(i)
		if !f.IsExported() {
			continue
		}
		fv := v.Field(i)
		caminho := tp.Name() + "." + f.Name
		switch {
		case fv.Kind() == reflect.String:
			if fv.String() != "" {
				out[caminho] = true
			}
		case fv.Kind() == reflect.Pointer && fv.Type().Elem().Kind() == reflect.String:
			if !fv.IsNil() {
				out[caminho] = true
			}
		case fv.Kind() == reflect.Slice && fv.Type().Elem().Kind() == reflect.Struct:
			for j := 0; j < fv.Len(); j++ {
				restantes(fv.Index(j), out)
			}
		case fv.Kind() == reflect.Struct && fv.Type().PkgPath() != "time":
			restantes(fv, out)
		}
	}
}

// camposDeCusto é a lista, escrita à mão, do que ocultarCustos tem de esconder. Um campo novo de texto que o ocultarCustos esconda
// (ou deixe de esconder) muda o conjunto e reprova aqui: quem mexe confere se é custo.
var camposDeCusto = []string{
	"Item.Custo", "Item.CustoFinal", "Item.CustoMedio", "Item.DespesasAcessorias", "Item.OutrasDespesas",
	"FornecedorItem.Preco", // preço combinado com o fornecedor é custo de compra
	"Preco.LucroPct", "Preco.LucroSugerido", "Preco.ValorSugerido",
}

func TestOcultarCustosEscondeExatamenteOsCamposDeCusto(t *testing.T) {
	var it Item
	preenchidos := map[string]bool{}
	preencher(reflect.ValueOf(&it).Elem(), preenchidos)
	for _, c := range camposDeCusto {
		if !preenchidos[c] {
			t.Fatalf("o campo %s da lista de custos não existe mais em Item (ou não é texto): atualize camposDeCusto", c)
		}
	}
	it.ocultarCustos()
	ficam := map[string]bool{}
	restantes(reflect.ValueOf(it), ficam)

	var sumiram []string
	for c := range preenchidos {
		if !ficam[c] {
			sumiram = append(sumiram, c)
		}
	}
	sort.Strings(sumiram)
	quer := slices.Clone(camposDeCusto)
	sort.Strings(quer)
	if !slices.Equal(sumiram, quer) {
		t.Errorf("ocultarCustos esconde %v\n queria      %v", sumiram, quer)
	}
}

// Guarda contra o vazamento futuro: todo campo de Item (e dos tipos dentro dele) com custo, lucro, margem, despesa ou sugerido no
// nome tem de estar na lista de campos escondidos. Campo de custo novo sem tratamento reprova.
func TestItemNenhumCampoDeCustoSemTratamento(t *testing.T) {
	suspeitos := []string{"custo", "lucro", "margem", "despesa", "sugerido", "markup"}
	tratados := map[string]bool{}
	for _, c := range camposDeCusto {
		tratados[c] = true
	}
	visto := map[reflect.Type]bool{}
	var anda func(tp reflect.Type)
	anda = func(tp reflect.Type) {
		for tp.Kind() == reflect.Pointer || tp.Kind() == reflect.Slice {
			tp = tp.Elem()
		}
		if tp.Kind() != reflect.Struct || visto[tp] || tp.PkgPath() == "time" {
			return
		}
		visto[tp] = true
		for i := 0; i < tp.NumField(); i++ {
			f := tp.Field(i)
			if !f.IsExported() {
				continue
			}
			nome := strings.ToLower(f.Name + " " + f.Tag.Get("json"))
			for _, s := range suspeitos {
				if strings.Contains(nome, s) && !tratados[tp.Name()+"."+f.Name] {
					t.Errorf("%s.%s parece custo, margem ou despesa e o ocultarCustos não o esconde: trate-o e acrescente-o a camposDeCusto", tp.Name(), f.Name)
				}
			}
			anda(f.Type)
		}
	}
	anda(reflect.TypeOf(Item{}))
	if len(visto) < 5 {
		t.Errorf("a guarda só visitou %d tipos; a árvore de Item mudou?", len(visto))
	}
}

// ---------- histórico ----------

func eventoDe(t *testing.T, acao string, dados any) audit.Evento {
	t.Helper()
	var raw json.RawMessage
	if dados != nil {
		var err error
		if raw, err = json.Marshal(dados); err != nil {
			t.Fatal(err)
		}
	}
	return audit.Evento{ID: uuid.New(), Acao: acao, AtorNome: "Maria", Canal: "web", Dados: raw}
}

func mudancasDe(t *testing.T, e audit.Evento) map[string]json.RawMessage {
	t.Helper()
	var d map[string]json.RawMessage
	if err := json.Unmarshal(e.Dados, &d); err != nil {
		t.Fatalf("dados ilegíveis: %v (%s)", err, e.Dados)
	}
	raw, ok := d["mudancas"]
	if !ok {
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("mudancas ilegível: %v", err)
	}
	return m
}

func deParaTexto(de, para string) map[string]any {
	return map[string]any{"de": de, "para": para}
}

func TestSemCustoNoHistoricoTiraSoOCusto(t *testing.T) {
	preco := "preco:" + tabelaA.String()
	evs := []audit.Evento{
		eventoDe(t, "criado", map[string]any{"nome": "Cerveja", "codigo": "CERV-1"}),
		eventoDe(t, "atualizado", map[string]any{"campos": []string{"custo", "valor_venda"}, "mudancas": map[string]any{
			"custo":               deParaTexto(segredoCusto, "8.00"),
			"despesas_acessorias": deParaTexto(segredoDespesa, "1.00"),
			"outras_despesas":     deParaTexto(segredoOutras, "2.00"),
			"valor_venda":         deParaTexto("12.90", "13.90"),
			"comissao_pct":        deParaTexto("5.00", "6.00"),
			preco:                 map[string]any{"de": "12.90", "para": "13.90", "rotulo": "Varejo"},
		}}),
		eventoDe(t, "excluido", nil),
	}
	ids := []uuid.UUID{evs[0].ID, evs[1].ID, evs[2].ID}
	got := semCustoNoHistorico(evs)

	if len(got) != 3 {
		t.Fatalf("%d eventos, queria 3", len(got))
	}
	for i, e := range got { // a ordem e a identidade dos eventos se mantêm
		if e.ID != ids[i] {
			t.Errorf("evento %d trocou de lugar", i)
		}
	}
	m := mudancasDe(t, got[1])
	for _, k := range []string{"custo", "despesas_acessorias", "outras_despesas"} {
		if _, ok := m[k]; ok {
			t.Errorf("a mudança de %s ficou no histórico", k)
		}
	}
	if c := camposDe(t, got[1]); !slices.Equal(c, []string{"valor_venda"}) {
		t.Errorf("«campos» devia ficar só com valor_venda: %v", c)
	}
	for _, k := range []string{"valor_venda", "comissao_pct", preco} {
		if _, ok := m[k]; !ok {
			t.Errorf("a mudança de %s sumiu (o preço de venda e a comissão continuam)", k)
		}
	}
	if !strings.Contains(string(m[preco]), `"rotulo":"Varejo"`) || !strings.Contains(string(m["valor_venda"]), "13.90") {
		t.Errorf("o conteúdo das mudanças que ficam foi alterado: %s %s", m[preco], m["valor_venda"])
	}
	for _, e := range got {
		for _, s := range []string{segredoCusto, segredoDespesa, segredoOutras} {
			if strings.Contains(string(e.Dados), s) {
				t.Errorf("o valor de custo %s ainda está nos dados: %s", s, e.Dados)
			}
		}
	}
	if !strings.Contains(string(got[0].Dados), "CERV-1") || got[2].Dados != nil {
		t.Errorf("eventos sem custo mudaram: %s / %s", got[0].Dados, got[2].Dados)
	}
	// custo e outro campo: a chave «mudancas» sai inteira, o outro campo e o resto dos dados ficam
	so := semCustoNoHistorico([]audit.Evento{eventoDe(t, "atualizado", map[string]any{"campos": []string{"custo", "comissao_pct"}, "mudancas": map[string]any{
		"custo": deParaTexto(segredoCusto, "8.00"),
	}})})
	var d map[string]json.RawMessage
	_ = json.Unmarshal(so[0].Dados, &d)
	if _, ok := d["mudancas"]; ok {
		t.Errorf("sobrou «mudancas» vazia: %s", so[0].Dados)
	}
	if c := camposDe(t, so[0]); !slices.Equal(c, []string{"comissao_pct"}) {
		t.Errorf("«campos» devia ficar só com comissao_pct: %v", c)
	}
}

func camposDe(t *testing.T, e audit.Evento) []string {
	t.Helper()
	var d struct {
		Campos []string `json:"campos"`
	}
	if err := json.Unmarshal(e.Dados, &d); err != nil {
		t.Fatalf("dados ilegíveis: %v", err)
	}
	return d.Campos
}

// Evento «atualizado» que só mexeu em custo não aparece para quem não vê custo; o que mexeu em outra coisa também continua.
func TestSemCustoNoHistoricoEventoSoDeCustoSome(t *testing.T) {
	soCusto := eventoDe(t, "atualizado", map[string]any{"campos": []string{"custo", "custo_final", "custo_medio"}, "mudancas": map[string]any{
		"custo": deParaTexto(segredoCusto, "8.00"),
	}})
	soNaoRastreado := eventoDe(t, "atualizado", map[string]any{"campos": []string{"custo_medio"}}) // sem de/para
	preco := eventoDe(t, "atualizado", map[string]any{"campos": []string{"precos", "custo"}, "mudancas": map[string]any{
		"preco:" + tabelaA.String(): map[string]any{"de": "1", "para": "2"},
	}})
	semMudanca := eventoDe(t, "atualizado", map[string]any{"campos": []string{}}) // já era «sem mudanças» antes
	criado := eventoDe(t, "criado", map[string]any{"nome": "x"})
	got := semCustoNoHistorico([]audit.Evento{soCusto, soNaoRastreado, preco, semMudanca, criado})
	if len(got) != 3 || got[0].ID != preco.ID || got[1].ID != semMudanca.ID || got[2].ID != criado.ID {
		t.Fatalf("esperava só os eventos com algo visível, na mesma ordem: %d eventos", len(got))
	}
	if c := camposDe(t, got[0]); !slices.Equal(c, []string{"precos"}) {
		t.Errorf("«precos» fica em «campos»: %v", c)
	}
}

// A lista do histórico e o que ocultarCustos esconde do Item andam juntas: campo de custo novo no Item sem entrar na lista reprova aqui.
func TestCamposDeCustoNoHistoricoCobreOsCustosDoItem(t *testing.T) {
	tp := reflect.TypeOf(Item{})
	for _, c := range camposDeCusto {
		nome, ok := strings.CutPrefix(c, "Item.")
		if !ok {
			continue
		}
		f, _ := tp.FieldByName(nome)
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if !slices.Contains(camposDeCustoNoHistorico, tag) {
			t.Errorf("%s (json %q) é custo e não está em camposDeCustoNoHistorico: o nome dele vazaria em «campos»", c, tag)
		}
	}
	for _, k := range camposDeCustoNoHistorico {
		if slices.Contains([]string{"precos", "valor_venda"}, k) {
			t.Errorf("%s não é custo", k)
		}
	}
}

func TestSemCustoNoHistoricoEntradasQueNaoSaoDeMudanca(t *testing.T) {
	invalido := audit.Evento{ID: uuid.New(), Acao: "atualizado", Dados: json.RawMessage(`{"mudancas": nao-e-json`)}
	mudancasLista := audit.Evento{ID: uuid.New(), Acao: "atualizado", Dados: json.RawMessage(`{"mudancas":["custo"]}`)}
	semMudancas := eventoDe(t, "alternativo_ligado", map[string]any{"alternativo_id": "x", "bidirecional": true})
	vazio := audit.Evento{ID: uuid.New(), Acao: "excluido"}
	nulo := audit.Evento{ID: uuid.New(), Acao: "x", Dados: json.RawMessage(`null`)}
	antes := []audit.Evento{invalido, mudancasLista, semMudancas, vazio, nulo}
	copia := make([]string, len(antes))
	for i, e := range antes {
		copia[i] = string(e.Dados)
	}
	got := semCustoNoHistorico(antes)
	for i, e := range got {
		if string(e.Dados) != copia[i] {
			t.Errorf("evento %d mudou sem ter custo: %s → %s", i, copia[i], e.Dados)
		}
	}
	if got := semCustoNoHistorico(nil); len(got) != 0 {
		t.Errorf("lista nula: %v", got)
	}
}

// O que o cadastro grava de verdade: o diffItem monta os dados do evento «atualizado», e o semCustoNoHistorico os filtra.
func TestSemCustoNoHistoricoComODiffDoCadastro(t *testing.T) {
	antes := itemComTodosOsCustos()
	depois := itemComTodosOsCustos()
	depois.Custo, depois.CustoFinal, depois.DespesasAcessorias, depois.OutrasDespesas = "8888.88", "9999.98", "3333.34", "1111.12"
	depois.ValorVenda = "13.90"
	depois.Precos[0].Valor = "13.90"
	depois.Precos[0].LucroPct = "99.99"

	dados := diffItem(antes, depois)
	ev := eventoDe(t, "atualizado", dados)
	if m := mudancasDe(t, ev); m["custo"] == nil || m["valor_venda"] == nil {
		t.Fatalf("o diff nem tem o custo e o preço (teste mal montado): %s", ev.Dados)
	}
	got := semCustoNoHistorico([]audit.Evento{ev})[0]
	m := mudancasDe(t, got)
	if _, ok := m["valor_venda"]; !ok {
		t.Errorf("a mudança do preço sumiu: %s", got.Dados)
	}
	if _, ok := m["preco:"+tabelaA.String()]; !ok {
		t.Errorf("a mudança do preço da tabela sumiu: %s", got.Dados)
	}
	for _, s := range append(slices.Clone(todosOsSegredos), "8888.88", "9999.98", "3333.34", "1111.12", "99.99") {
		if strings.Contains(string(got.Dados), s) {
			t.Errorf("o valor %s de custo ou margem está no histórico filtrado: %s", s, got.Dados)
		}
	}
	for _, k := range []string{"custo", "despesas_acessorias", "outras_despesas"} {
		if _, ok := m[k]; ok {
			t.Errorf("a mudança de %s ficou: %s", k, got.Dados)
		}
	}
	for _, c := range camposDe(t, got) {
		if slices.Contains(camposDeCustoNoHistorico, c) {
			t.Errorf("«campos» ainda nomeia %s: %s", c, got.Dados)
		}
	}
}

// SEG-46: o evento «atualizado» traz, além do de/para, a lista «campos» com o nome de cada campo que mudou. Quem não vê custo
// não fica sabendo QUE o custo, as despesas ou o custo final mudaram; o nome dos preços (que mudam com o de venda) continua.
func TestHistoricoCamposNaoNomeiaOsCamposDeCusto(t *testing.T) {
	antes := itemComTodosOsCustos()
	depois := itemComTodosOsCustos()
	depois.Custo, depois.CustoFinal, depois.DespesasAcessorias = "8888.88", "9999.98", "3333.34"
	depois.ValorVenda = "13.90"

	ev := eventoDe(t, "atualizado", diffItem(antes, depois))
	for _, k := range []string{"custo", "custo_final", "despesas_acessorias"} {
		if !slices.Contains(camposDe(t, ev), k) {
			t.Fatalf("teste mal montado: o diff não tem %s em «campos»: %v", k, camposDe(t, ev))
		}
	}
	got := semCustoNoHistorico([]audit.Evento{ev})
	if len(got) != 1 {
		t.Fatalf("o evento tem mudança visível (valor_venda) e devia ficar: %d", len(got))
	}
	for _, k := range camposDe(t, got[0]) {
		if slices.Contains(camposDeCustoNoHistorico, k) {
			t.Errorf("«campos» ainda nomeia %s", k)
		}
	}
	if !slices.Contains(camposDe(t, got[0]), "valor_venda") {
		t.Errorf("«campos» perdeu valor_venda: %v", camposDe(t, got[0]))
	}

	// mudou só o custo: o evento inteiro some
	soCusto := itemComTodosOsCustos()
	soCusto.Custo, soCusto.CustoFinal = "8888.88", "9999.98"
	if got := semCustoNoHistorico([]audit.Evento{eventoDe(t, "atualizado", diffItem(antes, soCusto))}); len(got) != 0 {
		t.Errorf("evento só de custo devia sumir: %s", got[0].Dados)
	}
}
