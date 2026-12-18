package assistente

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/apperr"
)

// TEST-101: o que o Assistente faz com os argumentos antes de pedir a confirmação. Nada aqui fala com o banco: o cartão mostra o
// que a pessoa vai aprovar, então o que ele esconde ou troca precisa estar coberto.

func TestDecodificarArgs(t *testing.T) {
	big := `{"x":"` + strings.Repeat("a", maxArgumentosBytes) + `"}`
	exato := `{"x":"` + strings.Repeat("a", maxArgumentosBytes-8) + `"}`
	if len(exato) != maxArgumentosBytes {
		t.Fatalf("montagem do caso no teto: %d", len(exato))
	}
	casos := []struct {
		nome    string
		raw     string
		erro    string // trecho esperado do erro; vazio = sem erro
		chaves  []string
		ausente []string
	}{
		{nome: "vazio", raw: "", chaves: nil},
		{nome: "null", raw: "null", chaves: nil},
		{nome: "objeto vazio", raw: "{}", chaves: nil},
		{nome: "passa", raw: `{"nome":"Ana","qtd":2}`, chaves: []string{"nome", "qtd"}},
		{nome: "tira justificativa e chave de idempotência", raw: `{"nome":"Ana","justificativa_pedido":"x","idempotency_key":"k"}`, chaves: []string{"nome"}, ausente: []string{"justificativa_pedido", "idempotency_key"}},
		{nome: "no teto passa", raw: exato, chaves: []string{"x"}},
		{nome: "acima do teto", raw: big, erro: "grandes demais"},
		{nome: "lista não é objeto", raw: `[1,2]`, erro: "inválidos"},
		{nome: "texto não é objeto", raw: `"oi"`, erro: "inválidos"},
		{nome: "número não é objeto", raw: `12`, erro: "inválidos"},
		{nome: "JSON quebrado", raw: `{"a":`, erro: "inválidos"},
		{nome: "lixo depois do objeto", raw: `{"a":1} {"b":2}`, erro: "inválidos"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			m, err := decodificarArgs(json.RawMessage(c.raw))
			if c.erro != "" {
				if err == nil || !strings.Contains(err.Error(), c.erro) {
					t.Fatalf("erro = %v, quero algo com %q", err, c.erro)
				}
				return
			}
			if err != nil {
				t.Fatalf("erro inesperado: %v", err)
			}
			if m == nil {
				t.Fatal("nunca devolve mapa nulo: o chamador grava em cima dele")
			}
			if len(m) != len(c.chaves) {
				t.Fatalf("chaves = %v, quero %v", m, c.chaves)
			}
			for _, k := range c.chaves {
				if _, ok := m[k]; !ok {
					t.Errorf("faltou %q em %v", k, m)
				}
			}
			for _, k := range c.ausente {
				if _, ok := m[k]; ok {
					t.Errorf("%q deveria ter saído", k)
				}
			}
		})
	}
}

// Números do modelo viram json.Number: o que o cartão mostra (valorTexto) precisa ser o mesmo que o servidor executa.
func TestDecodificarArgsNumeroExatoAteOLimiteDoFloat(t *testing.T) {
	m, err := decodificarArgs(json.RawMessage(`{"a":19.9,"b":1234567.89,"c":9007199254740991,"d":0.005}`))
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"a": "19.9", "b": "1234567.89", "c": "9007199254740991", "d": "0.005"} {
		if got := valorTexto(m[k]); got != want {
			t.Errorf("%s: cartão mostra %q, quero %q", k, got, want)
		}
	}
}

// ROB-107 (lacuna A do TEST-101): decodificarArgs lê números como json.Number, então acima de 2^53 o cartão e a execução recebem
// o mesmo valor que o modelo escreveu.
func TestDecodificarArgsNumeroGrandeSemPerderPrecisao(t *testing.T) {
	m, err := decodificarArgs(json.RawMessage(`{"a":9007199254740993}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := valorTexto(m["a"]); got != "9007199254740993" {
		t.Fatalf("o número virou %s", got)
	}
}

func TestAplanar(t *testing.T) {
	lista := func(v any) []folha {
		var out []folha
		aplanar("", "", v, &out)
		return out
	}
	t.Run("objeto, lista e rótulos", func(t *testing.T) {
		fs := lista(map[string]any{
			"nome":  "Ana",
			"itens": []any{map[string]any{"quantidade": 2.0}, map[string]any{"quantidade": 5.0}},
		})
		want := map[string]string{"nome": "Nome", "itens.0.quantidade": "Itens 1 › Quantidade", "itens.1.quantidade": "Itens 2 › Quantidade"}
		if len(fs) != len(want) {
			t.Fatalf("folhas = %+v", fs)
		}
		for _, f := range fs {
			if want[f.caminho] != f.rotulo {
				t.Errorf("%s: rótulo %q, quero %q", f.caminho, f.rotulo, want[f.caminho])
			}
		}
	})
	t.Run("ordem estável", func(t *testing.T) {
		m := map[string]any{"c": "3", "a": "1", "b": "2", "d": "4"}
		for i := 0; i < 20; i++ {
			fs := lista(m)
			var got []string
			for _, f := range fs {
				got = append(got, f.caminho)
			}
			if strings.Join(got, ",") != "a,b,c,d" {
				t.Fatalf("ordem %v: o cartão precisa ser o mesmo a cada montagem", got)
			}
		}
	})
	t.Run("nulo, vazio e oculto não aparecem", func(t *testing.T) {
		fs := lista(map[string]any{"a": nil, "b": "", "versao": 3.0, "atualizado_em": "2026-01-01", "idempotency_key": "k", "justificativa_pedido": "j", "c": "ok", "d": 0.0, "e": false})
		got := map[string]bool{}
		for _, f := range fs {
			got[f.caminho] = true
		}
		if len(got) != 3 || !got["c"] || !got["d"] || !got["e"] {
			t.Fatalf("folhas = %v (zero e falso são valores; nulo, vazio e oculto, não)", got)
		}
	})
	t.Run("lista de nulos e vazios", func(t *testing.T) {
		if fs := lista(map[string]any{"l": []any{nil, "", nil}}); len(fs) != 0 {
			t.Fatalf("folhas = %+v", fs)
		}
	})
	t.Run("objeto dentro de lista dentro de objeto", func(t *testing.T) {
		fs := lista(map[string]any{"a": []any{[]any{map[string]any{"x": "1"}}}})
		if len(fs) != 1 || fs[0].caminho != "a.0.0.x" {
			t.Fatalf("folhas = %+v", fs)
		}
	})
	t.Run("raiz que não é objeto", func(t *testing.T) {
		if fs := lista(nil); len(fs) != 0 {
			t.Fatalf("nulo: %+v", fs)
		}
		if fs := lista("solto"); len(fs) != 1 {
			t.Fatalf("texto solto: %+v", fs)
		}
	})
	t.Run("teto de linhas", func(t *testing.T) {
		itens := make([]any, 0, maxLinhasCartao*3)
		for i := 0; i < maxLinhasCartao*3; i++ {
			itens = append(itens, "v")
		}
		fs := lista(map[string]any{"itens": itens})
		if len(fs) != maxLinhasCartao*2 {
			t.Fatalf("folhas = %d, teto %d", len(fs), maxLinhasCartao*2)
		}
		// o teto vale para quem já chegou nele, em qualquer nível
		var out []folha
		for i := 0; i < maxLinhasCartao*2; i++ {
			out = append(out, folha{})
		}
		aplanar("", "", map[string]any{"x": "1"}, &out)
		if len(out) != maxLinhasCartao*2 {
			t.Fatalf("passou do teto: %d", len(out))
		}
	})
}

func TestValorTexto(t *testing.T) {
	casos := []struct {
		nome string
		in   any
		want string
	}{
		{"texto", "Ana", "Ana"},
		{"texto com marcação", "<b>oi</b>", "‹b›oi‹/b›"},
		{"texto com controle", "a\x07b\nc", "ab c"},
		{"sim", true, "Sim"},
		{"não", false, "Não"},
		{"inteiro", 3.0, "3"},
		{"decimal", 19.9, "19.9"},
		{"negativo", -0.5, "-0.5"},
		{"sem notação científica", 0.00001, "0.00001"},
		{"grande sem notação científica", 1e21, "1000000000000000000000"},
		{"json.Number", json.Number("12.50"), "12.50"},
		{"nulo (aplanar nunca entrega; «<» e «>» do texto viram ‹ e ›)", nil, "‹nil›"},
		{"lista", []any{"a", "b"}, "[a b]"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := valorTexto(c.in); got != c.want {
				t.Fatalf("got %q, quero %q", got, c.want)
			}
		})
	}
	t.Run("texto longo é cortado", func(t *testing.T) {
		got := valorTexto(strings.Repeat("x", 500))
		if n := len([]rune(got)); n != 201 || !strings.HasSuffix(got, "…") {
			t.Fatalf("len=%d fim=%q", n, got[len(got)-3:])
		}
	})
}

func TestRecusaPorEstado(t *testing.T) {
	futuro := time.Now().Add(time.Hour)
	passado := time.Now().Add(-time.Second)
	casos := []struct {
		nome    string
		estado  string
		expira  time.Time
		codigo  string // vazio = passa
		trecho  string
		conflit bool
	}{
		{"proposta no prazo passa", EstadoProposta, futuro, "", "", false},
		{"proposta vencida", EstadoProposta, passado, "acao_expirada", "10 minutos", true},
		{"expirada", EstadoExpirada, futuro, "acao_expirada", "10 minutos", true},
		{"confirmada", EstadoConfirmada, futuro, "acao_ja_confirmada", "já foi confirmada", true},
		{"executando", estadoExecutando, futuro, "acao_ja_confirmada", "já foi confirmada", true},
		{"cancelada", EstadoCancelada, futuro, "acao_encerrada", "não está mais esperando", true},
		{"falhou", EstadoFalhou, futuro, "acao_encerrada", "não está mais esperando", true},
		{"estado desconhecido", "inventado", futuro, "acao_encerrada", "não está mais esperando", true},
		{"estado vazio", "", futuro, "acao_encerrada", "não está mais esperando", true},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			var a linhaAcao
			a.Estado, a.ExpiraEm = c.estado, c.expira
			err := recusaPorEstado(a)
			if c.codigo == "" {
				if err != nil {
					t.Fatalf("deveria passar: %v", err)
				}
				return
			}
			var ae *apperr.Error
			if !errors.As(err, &ae) {
				t.Fatalf("erro = %v", err)
			}
			if ae.Code != c.codigo || ae.Kind != apperr.KindConflict || !strings.Contains(ae.Msg, c.trecho) {
				t.Fatalf("erro = %+v, quero %s com %q", ae, c.codigo, c.trecho)
			}
		})
	}
}

func TestDefinirCaminho(t *testing.T) {
	novo := func() map[string]any {
		return map[string]any{
			"nome":     "Ana",
			"qtd":      2.0,
			"pago":     false,
			"preco":    json.Number("10.5"),
			"nada":     nil,
			"cliente":  "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b",
			"endereco": map[string]any{"rua": "A", "numero": 10.0},
			"itens":    []any{map[string]any{"quantidade": 1.0, "obs": "x"}, "solto", 3.0},
		}
	}
	casos := []struct {
		nome    string
		caminho []string
		valor   string
		erro    string // vazio = ok
		check   func(t *testing.T, m map[string]any)
	}{
		{"texto", []string{"nome"}, "Bia", "", func(t *testing.T, m map[string]any) { igual(t, m["nome"], "Bia") }},
		{"texto vazio ainda é texto", []string{"nome"}, "", "", func(t *testing.T, m map[string]any) { igual(t, m["nome"], "") }},
		{"número continua número (vírgula)", []string{"qtd"}, "3,5", "", func(t *testing.T, m map[string]any) { igual(t, m["qtd"], json.Number("3.5")) }},
		{"json.Number continua número", []string{"preco"}, "1.234,56", "", func(t *testing.T, m map[string]any) { igual(t, m["preco"], json.Number("1234.56")) }},
		{"número não aceita texto", []string{"qtd"}, "muitos", "informe um número", nil},
		{"número não aceita vazio", []string{"qtd"}, "", "informe um número", nil},
		{"número não aceita notação científica", []string{"qtd"}, "1e3", "informe um número", nil},
		{"booleano true", []string{"pago"}, "true", "", func(t *testing.T, m map[string]any) { igual(t, m["pago"], true) }},
		{"booleano sim", []string{"pago"}, "SIM", "", func(t *testing.T, m map[string]any) { igual(t, m["pago"], true) }},
		{"booleano continua booleano", []string{"pago"}, "não", "", func(t *testing.T, m map[string]any) { igual(t, m["pago"], false) }},
		{"id não se edita", []string{"cliente"}, "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5c", "ids não se editam", nil},
		{"valor novo que não é id passa no campo que era texto", []string{"cliente"}, "outro texto", "", func(t *testing.T, m map[string]any) { igual(t, m["cliente"], "outro texto") }},
		{"campo nulo não se edita", []string{"nada"}, "x", "não se edita", nil},
		{"campo que não existe", []string{"inexistente"}, "x", "não existe", nil},
		{"campo novo dentro de objeto", []string{"endereco", "cidade"}, "SP", "não existe", nil},
		{"objeto não é folha", []string{"endereco"}, "x", "não se edita", nil},
		{"lista não é folha", []string{"itens"}, "x", "não se edita", nil},
		{"folha dentro de objeto", []string{"endereco", "rua"}, "B", "", func(t *testing.T, m map[string]any) { igual(t, m["endereco"].(map[string]any)["rua"], "B") }},
		{"número dentro de objeto", []string{"endereco", "numero"}, "11", "", func(t *testing.T, m map[string]any) {
			igual(t, m["endereco"].(map[string]any)["numero"], json.Number("11"))
		}},
		{"folha de objeto dentro de lista", []string{"itens", "0", "quantidade"}, "4", "", func(t *testing.T, m map[string]any) {
			igual(t, m["itens"].([]any)[0].(map[string]any)["quantidade"], json.Number("4"))
		}},
		{"folha direta da lista", []string{"itens", "1"}, "outro", "", func(t *testing.T, m map[string]any) { igual(t, m["itens"].([]any)[1], "outro") }},
		{"último índice da lista", []string{"itens", "2"}, "9", "", func(t *testing.T, m map[string]any) { igual(t, m["itens"].([]any)[2], json.Number("9")) }},
		{"índice fora do limite", []string{"itens", "3"}, "x", "posição inválida", nil},
		{"índice muito fora", []string{"itens", "99", "obs"}, "x", "posição inválida", nil},
		{"índice negativo", []string{"itens", "-1"}, "x", "posição inválida", nil},
		{"índice que não é número", []string{"itens", "a"}, "x", "posição inválida", nil},
		{"índice vazio", []string{"itens", ""}, "x", "posição inválida", nil},
		{"caminho vazio", []string{}, "x", "caminho inválido", nil},
		{"caminho nulo", nil, "x", "caminho inválido", nil},
		{"segmento vazio (a..b)", []string{"endereco", "", "rua"}, "x", "não existe", nil},
		{"segmento vazio sozinho (caminho em branco)", []string{""}, "x", "não existe", nil},
		{"segmento ..", []string{"endereco", "..", "nome"}, "x", "não existe", nil},
		{"segmento .. sozinho", []string{".."}, "x", "não existe", nil},
		{"passa por texto como se fosse objeto", []string{"nome", "x"}, "x", "caminho inválido", nil},
		{"passa por número como se fosse objeto", []string{"qtd", "0"}, "x", "caminho inválido", nil},
		{"passa por nulo como se fosse objeto", []string{"nada", "x"}, "x", "caminho inválido", nil},
		{"passa por texto da lista", []string{"itens", "1", "x"}, "x", "caminho inválido", nil},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			m := novo()
			err := definirCaminho(m, c.caminho, c.valor)
			if c.erro != "" {
				if err == nil || !strings.Contains(err.Error(), c.erro) {
					t.Fatalf("erro = %v, quero algo com %q", err, c.erro)
				}
				// erro não pode deixar o mapa meio editado
				if !mesmoJSON(t, m, novo()) {
					t.Fatalf("o mapa mudou apesar do erro: %v", m)
				}
				return
			}
			if err != nil {
				t.Fatalf("erro inesperado: %v", err)
			}
			c.check(t, m)
		})
	}
	t.Run("nunca cria campo novo", func(t *testing.T) {
		m := novo()
		antes := contarFolhas(m)
		for _, cam := range [][]string{{"novo"}, {"endereco", "novo"}, {"itens", "7"}, {"novo", "x"}} {
			_ = definirCaminho(m, cam, "x")
		}
		if depois := contarFolhas(m); depois != antes {
			t.Fatalf("folhas %d → %d", antes, depois)
		}
		if _, ok := m["novo"]; ok {
			t.Fatal("criou a chave «novo»")
		}
	})
	t.Run("mapa nulo", func(t *testing.T) {
		if err := definirCaminho(nil, []string{"a"}, "x"); err == nil {
			t.Fatal("deveria falhar")
		}
	})
}

// A edição do cartão só vale para o que o cartão mostra: cada folha listada por aplanar e marcada como editável aceita a troca; o que
// aplanar não lista (nulo, oculto, id) não pode ser trocado por quem editou o cartão.
func TestDefinirCaminhoSoEditaOQueOCartaoMostra(t *testing.T) {
	const id = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"
	args := func() map[string]any {
		m, err := decodificarArgs(json.RawMessage(`{"nome":"Ana","qtd":2,"pago":false,"cliente_id":"` + id + `","obs":null,
			"itens":[{"quantidade":1,"item_id":"` + id + `"},{"quantidade":4}],"endereco":{"rua":"A"},
			"justificativa_pedido":"porque sim","idempotency_key":"k"}`))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	var fs []folha
	aplanar("", "", args(), &fs)
	if len(fs) == 0 {
		t.Fatal("nenhuma folha")
	}
	mostradas := map[string]bool{}
	for _, f := range fs {
		mostradas[f.caminho] = true
		if s, ok := f.valor.(string); ok && s == id {
			continue // id é mostrado como nome e não é editável; coberto abaixo
		}
		novo := "7"
		if _, ehBool := f.valor.(bool); ehBool {
			novo = "sim" // booleano só aceita sim/não (ROB-107, lacuna C)
		}
		m := args()
		if err := definirCaminho(m, strings.Split(f.caminho, "."), novo); err != nil {
			t.Errorf("folha %q do cartão deveria aceitar edição: %v", f.caminho, err)
		}
	}
	// o que o modelo mandou e o cartão não mostra
	for _, cam := range []string{"obs", "justificativa_pedido", "idempotency_key", "inexistente", "itens.1.item_id", "endereco.cidade"} {
		if mostradas[cam] {
			continue
		}
		m := args()
		if err := definirCaminho(m, strings.Split(cam, "."), "7"); err == nil {
			t.Errorf("%q não aparece no cartão, mas definirCaminho o aceitou", cam)
		}
	}
	// ids aparecem no cartão e não se editam
	for _, cam := range []string{"cliente_id", "itens.0.item_id"} {
		m := args()
		if err := definirCaminho(m, strings.Split(cam, "."), id); err == nil {
			t.Errorf("id %q foi aceito", cam)
		}
	}
}

// ROB-107 (lacuna B do TEST-101): definirCaminho só edita o que o cartão mostra (as folhas de aplanar), não os campos ocultos nem o
// texto vazio.
func TestDefinirCaminhoNaoEditaCampoOcultoOuVazio(t *testing.T) {
	casos := []struct {
		nome string
		json string
		cam  string
	}{
		{"versao (oculto)", `{"versao":3,"nome":"a"}`, "versao"},
		{"atualizado_em (oculto)", `{"atualizado_em":"2026-01-01T00:00:00Z","nome":"a"}`, "atualizado_em"},
		{"texto vazio (o cartão não lista)", `{"obs":"","nome":"a"}`, "obs"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			m, err := decodificarArgs(json.RawMessage(c.json))
			if err != nil {
				t.Fatal(err)
			}
			var fs []folha
			aplanar("", "", m, &fs)
			for _, f := range fs {
				if f.caminho == c.cam {
					t.Fatalf("%q aparece no cartão; o caso ficou sem sentido", c.cam)
				}
			}
			if err := definirCaminho(m, []string{c.cam}, "9"); err == nil {
				t.Fatalf("definirCaminho editou %q, que o cartão não mostra", c.cam)
			}
		})
	}
}

// ROB-107 (lacuna C do TEST-101): texto que não é booleano é recusado, como o número recusa «muitos».
func TestDefinirCaminhoBooleanoRecusaTextoQueNaoEBooleano(t *testing.T) {
	for _, v := range []string{"talvez", "", "1", "verdadeiro"} {
		t.Run("«"+v+"»", func(t *testing.T) {
			m := map[string]any{"pago": true}
			if err := definirCaminho(m, []string{"pago"}, v); err == nil {
				t.Fatalf("«%s» virou %v sem erro", v, m["pago"])
			}
		})
	}
}

func TestDefinirCaminhoBooleanoAceitaConjuntoFechado(t *testing.T) {
	casos := map[string]bool{"true": true, "TRUE": true, " sim ": true, "Sim": true, "false": false, "False": false, "não": false, "NÃO": false, "nao": false, " Nao ": false}
	for v, want := range casos {
		m := map[string]any{"pago": !want}
		if err := definirCaminho(m, []string{"pago"}, v); err != nil {
			t.Errorf("«%s» foi recusado: %v", v, err)
			continue
		}
		igual(t, m["pago"], want)
	}
}

// Número grande passa pelo validador do esquema (que lê json.Number como texto): a conferência de tipo e limites continua valendo.
func TestNumerosParaValidacao(t *testing.T) {
	m, err := decodificarArgs(json.RawMessage(`{"a":9007199254740993,"l":[1.5,{"b":2}],"s":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	v, err := numerosParaValidacao(m)
	if err != nil {
		t.Fatal(err)
	}
	got := v.(map[string]any)
	if _, ok := got["a"].(float64); !ok {
		t.Fatalf("a = %#v, quero float64", got["a"])
	}
	if _, ok := m["a"].(json.Number); !ok {
		t.Fatalf("a original = %#v, deveria continuar json.Number", m["a"])
	}
	igual(t, got["s"], "x")
	if _, err := numerosParaValidacao(map[string]any{"a": json.Number("1e999")}); err == nil {
		t.Error("número fora do limite foi aceito")
	}
}

func TestValorTextoJSONNumber(t *testing.T) {
	for in, want := range map[string]string{"1.50": "1.50", "1e3": "1000", "2.5E-3": "0.0025", "19.9": "19.9", "-0.005": "-0.005", "12345678901234567.89": "12345678901234567.89"} {
		igual(t, valorTexto(json.Number(in)), want)
	}
}

// Campo int do serviço não lê «2.0» nem «1e3»: o modelo pode escrever assim, e o float64 de antes já entregava «2» e «1000».
func TestDecodificarArgsInteiroEscritoComSufixoViraInteiro(t *testing.T) {
	m, err := decodificarArgs(json.RawMessage(`{"a":2.0,"b":1e3,"c":[3.00],"d":{"e":9007199254740993.0},"f":12.50,"g":1.5e1}`))
	if err != nil {
		t.Fatal(err)
	}
	igual(t, m["a"], json.Number("2"))
	igual(t, m["b"], json.Number("1000"))
	igual(t, m["c"].([]any)[0], json.Number("3"))
	igual(t, m["d"].(map[string]any)["e"], json.Number("9007199254740993"))
	igual(t, m["f"], json.Number("12.50"))
	igual(t, m["g"], json.Number("15"))
	raw, _ := json.Marshal(m)
	var alvo struct {
		A int   `json:"a"`
		B int64 `json:"b"`
	}
	if err := json.Unmarshal(raw, &alvo); err != nil || alvo.A != 2 || alvo.B != 1000 {
		t.Fatalf("campos int não leram os argumentos: %v %+v", err, alvo)
	}
}

func TestDecodificarArgsAceitaEspacoDepoisDoJSON(t *testing.T) {
	if _, err := decodificarArgs(json.RawMessage("{\"a\":1}\n  ")); err != nil {
		t.Errorf("espaço e quebra de linha no fim foram recusados: %v", err)
	}
}

func TestDecodificarArgsRecusaTextoDepoisDoJSON(t *testing.T) {
	if _, err := decodificarArgs(json.RawMessage(`{"a":1} {"b":2}`)); err == nil {
		t.Error("JSON com sobra foi aceito")
	}
}

func igual(t *testing.T, got, want any) {
	t.Helper()
	if got != want {
		t.Fatalf("got %#v (%T), quero %#v (%T)", got, got, want, want)
	}
}

func mesmoJSON(t *testing.T, a, b any) bool {
	t.Helper()
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func contarFolhas(v any) int {
	switch x := v.(type) {
	case map[string]any:
		n := 0
		for _, e := range x {
			n += contarFolhas(e)
		}
		return n
	case []any:
		n := 0
		for _, e := range x {
			n += contarFolhas(e)
		}
		return n
	}
	return 1
}
