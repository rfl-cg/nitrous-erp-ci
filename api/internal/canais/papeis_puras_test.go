package canais

import (
	"strings"
	"testing"
	"unicode/utf8"

	"nitrous/api/internal/platform/apperr"
)

// TEST-118: os três papéis de situação da venda do canal (OE-22c) são filtros SQL diferentes, só com colunas estruturadas.
func TestPapelSituacaoCondicao(t *testing.T) {
	for _, c := range []struct {
		papel papelSituacao
		quer  string
	}{
		{papelConcretizada, `NOT cancela AND lanca_estoque AND lanca_financeiro`},
		{papelAberta, `NOT cancela AND NOT lanca_estoque AND NOT lanca_financeiro`},
		{papelCancelada, `cancela`},
		// papel desconhecido ou vazio cai em «cancela» (fixa o comportamento como está)
		{papelSituacao("outro"), `cancela`},
		{papelSituacao(""), `cancela`},
		{papelSituacao("CONCRETIZADA"), `cancela`},
	} {
		if got := c.papel.condicao(); got != c.quer {
			t.Errorf("papel %q: condicao() = %q, quer %q", c.papel, got, c.quer)
		}
	}
	vistas := map[string]papelSituacao{}
	for _, p := range []papelSituacao{papelConcretizada, papelAberta, papelCancelada} {
		if outro, ok := vistas[p.condicao()]; ok {
			t.Errorf("os papéis %q e %q têm o mesmo filtro", outro, p)
		}
		vistas[p.condicao()] = p
		if strings.ContainsAny(p.condicao(), "$;'") {
			t.Errorf("o filtro do papel %q não pode ter parâmetro nem texto livre: %q", p, p.condicao())
		}
	}
}

func TestStatusCancelado(t *testing.T) {
	for st, quer := range map[string]bool{
		StatusCancelado: true, StatusInvalido: true,
		StatusPago: false, StatusConfirmado: false, StatusAguardando: false, StatusPagoParcial: false,
		StatusEmCancelamento: false, StatusAguardandoNota: false,
		"": false, "CANCELADO": false, " cancelado": false, "devolucao": false,
	} {
		if got := statusCancelado(st); got != quer {
			t.Errorf("statusCancelado(%q) = %v, quer %v", st, got, quer)
		}
	}
	// o mapa de papéis e o predicado dizem a mesma coisa: só os status cancelados caem no papel «cancelada»
	for st, p := range padraoStatus {
		if (p == papelCancelada) != statusCancelado(st) {
			t.Errorf("status %q: papel %q, statusCancelado = %v", st, p, statusCancelado(st))
		}
	}
}

func TestValidarRespostaRapida(t *testing.T) {
	t.Run("válida, com espaços nas pontas aparados", func(t *testing.T) {
		got, err := validarRespostaRapida(RespostaRapidaIn{Titulo: "  Prazo  ", Texto: "\n Enviamos em 2 dias úteis.  "})
		if err != nil || got.Titulo != "Prazo" || got.Texto != "Enviamos em 2 dias úteis." {
			t.Errorf("veio %+v, %v", got, err)
		}
	})

	limites := []struct {
		nome   string
		in     RespostaRapidaIn
		campos map[string]string
	}{
		{"título e texto vazios", RespostaRapidaIn{}, map[string]string{"titulo": "Informe um nome de até 60 caracteres.", "texto": "Informe o texto, de até 2000 caracteres."}},
		{"só espaços", RespostaRapidaIn{Titulo: "  ", Texto: "\t\n"}, map[string]string{"titulo": "Informe um nome de até 60 caracteres.", "texto": "Informe o texto, de até 2000 caracteres."}},
		{"título com 60 letras acentuadas", RespostaRapidaIn{Titulo: strings.Repeat("ã", 60), Texto: "ok"}, nil},
		{"título com 61 letras acentuadas", RespostaRapidaIn{Titulo: strings.Repeat("ã", 61), Texto: "ok"}, map[string]string{"titulo": "Informe um nome de até 60 caracteres."}},
		{"título com 61 letras ASCII", RespostaRapidaIn{Titulo: strings.Repeat("a", 61), Texto: "ok"}, map[string]string{"titulo": "Informe um nome de até 60 caracteres."}},
		{"texto com 2000 letras acentuadas", RespostaRapidaIn{Titulo: "t", Texto: strings.Repeat("é", 2000)}, nil},
		{"texto com 2001 letras acentuadas", RespostaRapidaIn{Titulo: "t", Texto: strings.Repeat("é", 2001)}, map[string]string{"texto": "Informe o texto, de até 2000 caracteres."}},
		{"texto com e-mail", RespostaRapidaIn{Titulo: "t", Texto: "Fale com ana@nitrous.test"}, map[string]string{"texto": "Os canais não permitem e-mail nas respostas. Remova-o do modelo."}},
		{"texto com site", RespostaRapidaIn{Titulo: "t", Texto: "Veja https://loja.nitrous.test/frete"}, map[string]string{"texto": "Os canais não permitem endereço de site nas respostas. Remova-o do modelo."}},
		{"texto com telefone", RespostaRapidaIn{Titulo: "t", Texto: "Ligue para (11) 91234-5678"}, map[string]string{"texto": "Os canais não permitem telefone nas respostas. Remova-o do modelo."}},
		{"texto com convite de conversa", RespostaRapidaIn{Titulo: "t", Texto: "Chame no WhatsApp"}, map[string]string{"texto": "Os canais não permitem convite para outro aplicativo de conversa nas respostas. Remova-o do modelo."}},
		{"título vazio e texto com contato", RespostaRapidaIn{Titulo: "", Texto: "ana@nitrous.test"}, map[string]string{"titulo": "Informe um nome de até 60 caracteres.", "texto": "Os canais não permitem e-mail nas respostas. Remova-o do modelo."}},
	}
	for _, c := range limites {
		_, err := validarRespostaRapida(c.in)
		if c.campos == nil {
			if err != nil {
				t.Errorf("%s: esperava aceitar, veio %v", c.nome, err)
			}
			continue
		}
		ae, ok := apperr.As(err)
		if !ok || ae.Kind != apperr.KindInvalid || len(ae.Fields) != len(c.campos) {
			t.Errorf("%s: esperava recusa nos campos %v, veio %v", c.nome, c.campos, err)
			continue
		}
		for campo, msg := range c.campos {
			if ae.Fields[campo] != msg {
				t.Errorf("%s: campo %s = %q, quer %q", c.nome, campo, ae.Fields[campo], msg)
			}
		}
	}

	// o limite é em caracteres, não em bytes: 60 «ã» ocupam 120 bytes e passam
	if s := strings.Repeat("ã", 60); utf8.RuneCountInString(s) != 60 || len(s) != 120 {
		t.Fatal("a preparação do teste mudou")
	}
}
