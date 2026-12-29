package cadastros

import (
	"github.com/google/uuid"

	"reflect"
	"testing"

	"nitrous/api/internal/platform/num"
)

func pint(n int) *int { return &n }

func pbool(b bool) *bool { return &b }

func baseSobrepor() PessoaInput {
	return PessoaInput{
		TipoPessoa: "PJ", Nome: "Base Ltda", RazaoSocial: "Base Comércio", Documento: "11222333000181", RG: "rg-base",
		DataNascimento: "1990-01-02", IE: "123", IM: "im-base", Suframa: "sf-base", Responsavel: "Resp Base",
		Email: "base@nitrous.test", Telefone: "1111", Celular: "2222", Fax: "3333", Site: "base.nitrous.test", Pais: "BR",
		Observacoes: "obs base", TipoContribuinte: pint(1), LimiteCredito: num.Ptr("100.00"), Ativo: pbool(true),
		Enderecos: []Endereco{{Logradouro: "Rua Base"}}, Contatos: []Contato{{Nome: "Contato Base"}},
	}
}

// TEST-102: sobrepor (a importação por cima de um cadastro existente). Texto vazio não apaga; o novo sobrescreve; listas e flags têm regra própria.
func TestSobreporNovoVazioNaoApagaNada(t *testing.T) {
	base := baseSobrepor()
	for _, nome := range []string{"vazio", "só espaços"} {
		novo := PessoaInput{}
		if nome == "só espaços" {
			novo = PessoaInput{Nome: "  ", RazaoSocial: "\t", RG: " ", DataNascimento: " ", IM: " ", Suframa: " ", Responsavel: " ", Email: " ", Telefone: " ",
				Celular: " ", Fax: " ", Site: " ", Observacoes: "\n", Documento: "   ", IE: "  "}
		}
		t.Run(nome, func(t *testing.T) {
			if got := sobrepor(base, novo); !reflect.DeepEqual(got, base) {
				t.Errorf("novo vazio mudou a base:\n got %+v\nbase %+v", got, base)
			}
		})
	}
}

func TestSobreporTextosEDocumento(t *testing.T) {
	campos := []struct {
		nome string
		set  func(*PessoaInput, string)
		get  func(PessoaInput) string
	}{
		{"nome", func(p *PessoaInput, v string) { p.Nome = v }, func(p PessoaInput) string { return p.Nome }},
		{"razao_social", func(p *PessoaInput, v string) { p.RazaoSocial = v }, func(p PessoaInput) string { return p.RazaoSocial }},
		{"rg", func(p *PessoaInput, v string) { p.RG = v }, func(p PessoaInput) string { return p.RG }},
		{"data_nascimento", func(p *PessoaInput, v string) { p.DataNascimento = v }, func(p PessoaInput) string { return p.DataNascimento }},
		{"im", func(p *PessoaInput, v string) { p.IM = v }, func(p PessoaInput) string { return p.IM }},
		{"suframa", func(p *PessoaInput, v string) { p.Suframa = v }, func(p PessoaInput) string { return p.Suframa }},
		{"responsavel", func(p *PessoaInput, v string) { p.Responsavel = v }, func(p PessoaInput) string { return p.Responsavel }},
		{"email", func(p *PessoaInput, v string) { p.Email = v }, func(p PessoaInput) string { return p.Email }},
		{"telefone", func(p *PessoaInput, v string) { p.Telefone = v }, func(p PessoaInput) string { return p.Telefone }},
		{"celular", func(p *PessoaInput, v string) { p.Celular = v }, func(p PessoaInput) string { return p.Celular }},
		{"fax", func(p *PessoaInput, v string) { p.Fax = v }, func(p PessoaInput) string { return p.Fax }},
		{"site", func(p *PessoaInput, v string) { p.Site = v }, func(p PessoaInput) string { return p.Site }},
		{"observacoes", func(p *PessoaInput, v string) { p.Observacoes = v }, func(p PessoaInput) string { return p.Observacoes }},
		{"documento", func(p *PessoaInput, v string) { p.Documento = v }, func(p PessoaInput) string { return p.Documento }},
	}
	for _, c := range campos {
		t.Run(c.nome, func(t *testing.T) {
			base := baseSobrepor()
			antes := c.get(base)
			// o novo sobrescreve (e vai como veio, sem aparar: quem aparar é a validação)
			novo := PessoaInput{}
			c.set(&novo, " novo ")
			got := sobrepor(base, novo)
			if c.get(got) != " novo " {
				t.Errorf("%s = %q, quer o valor novo", c.nome, c.get(got))
			}
			// só o campo em questão mudou
			restaurado := got
			c.set(&restaurado, antes)
			if !reflect.DeepEqual(restaurado, base) {
				t.Errorf("sobrepor %s mexeu em outro campo:\n got %+v\nbase %+v", c.nome, restaurado, base)
			}
			// vazio não apaga
			vazio := PessoaInput{}
			c.set(&vazio, "")
			if v := c.get(sobrepor(base, vazio)); v != antes {
				t.Errorf("%s vazio apagou: %q, quer %q", c.nome, v, antes)
			}
			// a base original (passada por valor) não muda
			if c.get(base) != antes {
				t.Errorf("a base foi alterada")
			}
		})
	}
}

func TestSobreporInscricaoEstadual(t *testing.T) {
	casos := []struct {
		nome       string
		baseIE     string
		baseIsento bool
		novoIE     string
		novoIsento bool
		wantIE     string
		wantIsento bool
	}{
		{"novo sem IE nem isento mantém", "123", false, "", false, "123", false},
		{"novo só espaços mantém", "123", false, "  ", false, "123", false},
		{"novo IE troca", "123", false, "456", false, "456", false},
		{"novo IE desliga o isento da base", "ISENTO", true, "456", false, "456", false},
		{"novo isento limpa a IE (é isento)", "123", false, "", true, "", true},
		{"novo isento com IE grava os dois como vieram", "123", false, "ISENTO", true, "ISENTO", true},
		{"base isento e novo vazio mantém o isento", "", true, "", false, "", true},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			base := baseSobrepor()
			base.IE, base.IEIsento = c.baseIE, c.baseIsento
			got := sobrepor(base, PessoaInput{IE: c.novoIE, IEIsento: c.novoIsento})
			if got.IE != c.wantIE || got.IEIsento != c.wantIsento {
				t.Errorf("IE=%q isento=%v, quer IE=%q isento=%v", got.IE, got.IEIsento, c.wantIE, c.wantIsento)
			}
		})
	}
}

func TestSobreporPonteirosEListas(t *testing.T) {
	base := baseSobrepor()
	novo := PessoaInput{TipoContribuinte: pint(9), LimiteCredito: num.Ptr("0.00"), Ativo: pbool(false),
		Enderecos: []Endereco{{Logradouro: "Rua Nova"}, {Logradouro: "Rua Nova 2"}}, Contatos: []Contato{{Nome: "Contato Novo"}}}
	got := sobrepor(base, novo)
	if *got.TipoContribuinte != 9 || *got.LimiteCredito != "0.00" || *got.Ativo != false {
		t.Errorf("ponteiros não sobrescreveram: %d %q %v", *got.TipoContribuinte, *got.LimiteCredito, *got.Ativo)
	}
	if len(got.Enderecos) != 2 || got.Enderecos[0].Logradouro != "Rua Nova" || len(got.Contatos) != 1 || got.Contatos[0].Nome != "Contato Novo" {
		t.Errorf("a lista nova substitui a antiga inteira: %+v %+v", got.Enderecos, got.Contatos)
	}
	// o ponteiro «false» e o limite «0.00» são valores de verdade, não «vazio»; nil e lista vazia mantêm a base
	got = sobrepor(base, PessoaInput{Enderecos: []Endereco{}, Contatos: []Contato{}})
	if !reflect.DeepEqual(got, base) {
		t.Errorf("listas vazias (não nulas) não podem apagar as da base: %+v", got)
	}
	if got := sobrepor(base, PessoaInput{LimiteCredito: num.Ptr("")}); got.LimiteCredito == nil || *got.LimiteCredito != "" {
		t.Errorf("limite informado vazio é «sem limite» (ponteiro não nulo grava): %v", got.LimiteCredito)
	}
}

// Campos que a planilha de importação não preenche (e que o sobrepor não toca) ficam como a base.
func TestSobreporNaoTocaOQueNaoEDaPlanilha(t *testing.T) {
	base := baseSobrepor()
	base.CamposExtras = map[string]any{"k": "v"}
	base.AvisoVenda = num.Ptr("aviso")
	base.VendaSituacao = num.Ptr("bloqueado")
	base.CompraSituacao = num.Ptr("em_espera")
	novo := PessoaInput{TipoPessoa: "PF", Pais: "AR", VendedorID: nil, PermiteExcederLimite: false, OrgaoPublico: pbool(true),
		CamposExtras: map[string]any{"outro": 1}, AvisoVenda: num.Ptr("novo"), VendaSituacao: num.Ptr("liberado"), CompraSituacao: num.Ptr("liberado"), MatrizID: num.Ptr("x")}
	got := sobrepor(base, novo)
	if !reflect.DeepEqual(got, base) {
		t.Errorf("sobrepor passou a mexer em campo que a importação não traz (ajuste o teste se foi de propósito):\n got %+v\nbase %+v", got, base)
	}
}

// gestaoclick-63: a migração pela API traz o vendedor e o «pode ultrapassar o limite»; vazio não apaga o que já está.
func TestSobreporVendedorEExcederLimite(t *testing.T) {
	base := baseSobrepor()
	v := uuid.New()
	got := sobrepor(base, PessoaInput{VendedorID: &v, PermiteExcederLimite: true})
	if got.VendedorID == nil || *got.VendedorID != v || !got.PermiteExcederLimite {
		t.Errorf("vendedor e limite não entraram: %v %v", got.VendedorID, got.PermiteExcederLimite)
	}
	if again := sobrepor(got, PessoaInput{}); again.VendedorID == nil || !again.PermiteExcederLimite {
		t.Errorf("vazio apagou: %v %v", again.VendedorID, again.PermiteExcederLimite)
	}
}
