package webhooks

import (
	"reflect"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/eventos"
)

// TEST-121: o que um webhook pode assinar. `casa` decide quem recebe o evento; `normalizarEventos` decide o que entra no cadastro.

func TestCasa(t *testing.T) {
	casos := []struct {
		assinatura, tipo string
		quer             bool
	}{
		{"*", "venda.criada", true},
		{"*", "", true},
		{"venda.criada", "venda.criada", true},
		{"venda.criada", "venda.atualizada", false},
		{"venda.*", "venda.criada", true},
		{"venda.*", "venda.situacao_alterada", true},
		{"venda.*", "orcamento.criado", false},
		// o grupo termina no ponto: «nota.*» não pega «nota_compra.recebida»
		{"nota.*", "nota.autorizada", true},
		{"nota.*", "nota_compra.recebida", false},
		// prefixo parcial não é grupo
		{"ven.*", "venda.criada", false},
		{"venda.*", "venda", false},
		{"venda.*", "venda.", true},
		// tipo exato é comparação exata, sem caixa nem prefixo
		{"venda.criada", "VENDA.CRIADA", false},
		{"venda.cria", "venda.criada", false},
		{"", "venda.criada", false},
	}
	for _, c := range casos {
		if got := casa(c.assinatura, c.tipo); got != c.quer {
			t.Errorf("casa(%q, %q) = %v, quer %v", c.assinatura, c.tipo, got, c.quer)
		}
	}
}

func TestNormalizarEventos(t *testing.T) {
	muitos := func(n int, e string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = e
		}
		return out
	}
	casos := []struct {
		nome   string
		bruto  []string
		quer   []string
		avisos string // trecho da mensagem do campo «eventos»; vazio = sem erro
	}{
		{"vazio", nil, nil, "Escolha pelo menos um evento."},
		{"lista vazia", []string{}, nil, "Escolha pelo menos um evento."},
		{"mais que o máximo", muitos(maxEventos+1, "venda.criada"), nil, "Muitos eventos"},
		{"no máximo, repetidos", muitos(maxEventos, "venda.criada"), []string{"venda.criada"}, ""},
		{"estrela", []string{"*"}, []string{"*"}, ""},
		{"estrela com espaços", []string{"  * "}, []string{"*"}, ""},
		{"estrela junto com outro vale só a estrela", []string{"venda.criada", "*", "nota.*"}, []string{"*"}, ""},
		{"estrela com evento inexistente ainda recusa", []string{"*", "nao.existe"}, nil, `O evento "nao.existe" não existe no catálogo.`},
		{"grupo", []string{"venda.*"}, []string{"venda.*"}, ""},
		{"grupo sem tipo dentro", []string{"inexistente.*"}, nil, `O evento "inexistente.*" não existe no catálogo.`},
		{"grupo só de tipos internos", []string{"webhook.*"}, nil, `O evento "webhook.*" não existe no catálogo.`},
		{"prefixo parcial", []string{"ven.*"}, nil, `O evento "ven.*" não existe no catálogo.`},
		{"só o ponto e a estrela", []string{".*"}, nil, `O evento ".*" não existe no catálogo.`},
		{"tipo exato", []string{"venda.criada"}, []string{"venda.criada"}, ""},
		{"caixa mista e espaços viram minúsculas", []string{"  Venda.CRIADA ", "NOTA.*"}, []string{"nota.*", "venda.criada"}, ""},
		{"repetido some", []string{"venda.criada", "VENDA.criada", " venda.criada"}, []string{"venda.criada"}, ""},
		{"ordem alfabética", []string{"venda.criada", "cliente.criado", "nota.*"}, []string{"cliente.criado", "nota.*", "venda.criada"}, ""},
		{"grupo e tipo dele convivem", []string{"venda.*", "venda.criada"}, []string{"venda.*", "venda.criada"}, ""},
		{"tipo interno do catálogo", []string{eventos.CobrancaPasso}, nil, "não existe no catálogo"},
		{"tipo interno webhook.*", []string{eventos.WebhookDesligado}, nil, "não existe no catálogo"},
		{"saldo alterado é interno", []string{eventos.EstoqueSaldoAlterado}, nil, "não existe no catálogo"},
		{"texto vazio na lista", []string{""}, nil, `O evento "" não existe no catálogo.`},
		{"só espaços na lista", []string{"   "}, nil, `O evento "" não existe no catálogo.`},
		{"um válido e um inválido", []string{"venda.criada", "xyz"}, nil, `O evento "xyz" não existe no catálogo.`},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		got := normalizarEventos(f, c.bruto)
		if c.avisos != "" {
			if got != nil {
				t.Errorf("%s: devolveu %v, esperava nil junto do erro", c.nome, got)
			}
			if msg := f["eventos"]; !strings.Contains(msg, c.avisos) {
				t.Errorf("%s: erro = %q, quer conter %q", c.nome, msg, c.avisos)
			}
			continue
		}
		if len(f) != 0 {
			t.Errorf("%s: erro inesperado %v", c.nome, f)
		}
		if !reflect.DeepEqual(got, c.quer) {
			t.Errorf("%s: normalizarEventos = %v, quer %v", c.nome, got, c.quer)
		}
	}
}

// Lista todos os tipos selecionáveis: cada um é aceito pelo nome, cada grupo existente é aceito como «grupo.*» e o prefixo parcial do
// grupo é recusado. Nenhum tipo interno aparece na lista.
func TestNormalizarEventosCatalogoSelecionavel(t *testing.T) {
	sel := selecionaveis()
	if len(sel) == 0 {
		t.Fatal("o catálogo selecionável veio vazio")
	}
	grupos := map[string]bool{}
	for _, tp := range sel {
		f := apperr.Fields{}
		if got := normalizarEventos(f, []string{tp.Tipo}); len(f) != 0 || !reflect.DeepEqual(got, []string{tp.Tipo}) {
			t.Errorf("tipo selecionável %q: got %v, erro %v", tp.Tipo, got, f)
		}
		grupo, _, achou := strings.Cut(tp.Tipo, ".")
		if !achou {
			t.Errorf("tipo %q sem ponto: não pertence a nenhum grupo", tp.Tipo)
			continue
		}
		grupos[grupo] = true
	}
	for grupo := range grupos {
		f := apperr.Fields{}
		quer := []string{grupo + ".*"}
		if got := normalizarEventos(f, quer); len(f) != 0 || !reflect.DeepEqual(got, quer) {
			t.Errorf("grupo %q: got %v, erro %v", quer[0], got, f)
		}
		// «vend.*» não cobre «venda.*»; só valeria se outro grupo tivesse esse nome
		if parcial := grupo[:len(grupo)-1]; !grupos[parcial] {
			f = apperr.Fields{}
			if got := normalizarEventos(f, []string{parcial + ".*"}); got != nil || f["eventos"] == "" {
				t.Errorf("prefixo parcial %q.* foi aceito (got %v)", parcial, got)
			}
		}
	}
	// os tipos internos conhecidos (cobrança, desligamento do webhook, saldo de estoque, privacidade) nunca aparecem na lista, e o
	// cadastro os recusa pelo nome; a conferência não passa por interno(), que é quem monta a lista
	for _, tipo := range []string{eventos.CobrancaPasso, eventos.WebhookDesligado, eventos.EstoqueSaldoAlterado, eventos.CanalPrivacidadeDados} {
		for _, s := range sel {
			if s.Tipo == tipo {
				t.Errorf("%q é interno e apareceu como selecionável", tipo)
			}
		}
		f := apperr.Fields{}
		if got := normalizarEventos(f, []string{tipo}); got != nil || f["eventos"] == "" {
			t.Errorf("o tipo interno %q foi aceito (got %v)", tipo, got)
		}
	}
}
