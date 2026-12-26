package prospeccao

import (
	"strings"
	"testing"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
)

func TestFoneChave(t *testing.T) {
	casos := []struct{ in, fim, ddd string }{
		{"(75) 99104-9960", "91049960", "75"},
		{"+55 75 99104-9960", "91049960", "75"},
		{"5575991049960", "91049960", "75"},
		{"3221-6181", "32216181", ""}, // sem DDD
		{"123", "", ""},
		{"", "", ""},
	}
	for _, c := range casos {
		if fim, ddd := foneChave(c.in); fim != c.fim || ddd != c.ddd {
			t.Errorf("foneChave(%q) = %q, %q; esperava %q, %q", c.in, fim, ddd, c.fim, c.ddd)
		}
	}
}

func TestLeadLimpar(t *testing.T) {
	ok := Lead{Nome: "  Ana   Paula ", Telefone: "(75) 99104-9960", Email: " ANA@Nitrous.Test ", UF: "ba", Cidade: " Feira  de Santana "}
	if f := ok.limpar(); len(f) != 0 {
		t.Fatalf("lead válido recusado: %v", f)
	}
	if ok.Nome != "Ana Paula" || ok.Email != "ana@nitrous.test" || ok.UF != "BA" || ok.Cidade != "Feira de Santana" {
		t.Fatalf("campos mal limpos: %+v", ok)
	}
	invalidos := map[string]Lead{
		"nome":     {Telefone: "75991049960"},
		"telefone": {Nome: "X", Telefone: "12"},
		"email":    {Nome: "X", Email: "isto-nao-e-email"},
		"uf":       {Nome: "X", Telefone: "75991049960", UF: "B4"},
		"mensagem": {Nome: "X", Telefone: "75991049960", Mensagem: strings.Repeat("a", 1001)},
	}
	for campo, l := range invalidos {
		f := l.limpar()
		if f[campo] == "" {
			t.Errorf("campo %s deveria ser recusado: %v", campo, f)
		}
	}
	sem := Lead{Nome: "X"}
	if f := sem.limpar(); f["telefone"] == "" {
		t.Errorf("sem telefone nem e-mail deveria ser recusado: %v", f)
	}
}

// Nenhuma mensagem de erro repete o que a pessoa digitou (o formulário público não devolve dado pessoal).
func TestLeadLimparNaoRepeteODigitado(t *testing.T) {
	l := Lead{Nome: "Fulano Secreto", Telefone: "999-ABC", Email: "segredo@@nitrous.test", UF: "ZZZ"}
	for campo, msg := range l.limpar() {
		for _, digitado := range []string{"Secreto", "999-ABC", "segredo", "ZZZ"} {
			if strings.Contains(msg, digitado) {
				t.Errorf("a mensagem de %s repete %q: %s", campo, digitado, msg)
			}
		}
	}
}

func TestConferirLeadsRepetidoNaPlanilha(t *testing.T) {
	imp := cadastros.Importacao{Colunas: []string{"Nome", "Fone", "Email"}, Mapeamento: map[string]string{"Nome": "nome", "Fone": "telefone", "Email": "email"}}
	rows := [][]string{
		{"Ana", "(75) 99104-9960", "ana@nitrous.test"},
		{"Ana de novo", "+55 75 99104-9960", ""},       // mesmo telefone
		{"Outra", "", "ana@nitrous.test"},              // mesmo e-mail
		{"Sem contato", "", ""},                        // nem telefone nem e-mail
		{"Bia", "(71) 98888-7777", "bia@nitrous.test"}, // ok
	}
	prev, leads := conferirLeads(imp, rows)
	if prev.Total != 5 || prev.Validas != 2 || prev.Invalidas != 3 {
		t.Fatalf("conferência errada: %+v", prev)
	}
	if leads[0] == nil || leads[4] == nil || leads[1] != nil || leads[2] != nil || leads[3] != nil {
		t.Fatalf("só a primeira e a última deveriam seguir: %v", leads)
	}
	if leads[0].Origem != OrigemPlanilha {
		t.Fatalf("origem da planilha: %q", leads[0].Origem)
	}
	if prev.Linhas[1].Linha != 3 || len(prev.Linhas[1].Erros) == 0 {
		t.Fatalf("linha repetida sem erro: %+v", prev.Linhas[1])
	}
}

func TestSugerirMapeamentoLead(t *testing.T) {
	m := sugerirMapeamentoLead([]string{"Nome fantasia", "WhatsApp", "E-mail", "Cidade", "Estado", "Recado"})
	esperado := map[string]string{"Nome fantasia": "nome", "WhatsApp": "telefone", "E-mail": "email", "Cidade": "cidade", "Estado": "uf", "Recado": "mensagem"}
	for col, campo := range esperado {
		if m[col] != campo {
			t.Errorf("coluna %q → %q, esperava %q (mapa %v)", col, m[col], campo, m)
		}
	}
}

func TestUmaMensagemDeErroPorCampo(t *testing.T) {
	l := Lead{}
	f := l.limpar()
	if e := f.Err(); e == nil {
		t.Fatal("lead vazio deveria dar erro")
	} else if ae, ok := apperr.As(e); !ok || ae.Kind != apperr.KindInvalid {
		t.Fatalf("erro de validação esperado: %v", e)
	}
}
