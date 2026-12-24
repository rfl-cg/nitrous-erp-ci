package notas

// TEST-123: o que, nos dados da empresa, mexe na emissão fiscal (mudaEmissao) e o que é conferido com rigor só quando muda
// (validarMudancas). Sem banco.

import (
	"maps"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

func empresaGravada() EmpresaDados {
	return EmpresaDados{
		TipoPessoa: "PJ", RazaoSocial: "Loja de Teste LTDA", CNPJ: "22333444000181", Fantasia: "Loja Teste", IE: "12345678", IM: "987",
		CNAE: "4751201", CEP: "40000000", Logradouro: "Rua de Teste", Numero: "10", Complemento: "Sala 1", Bairro: "Centro",
		Cidade: "Salvador", UF: "BA", CodigoMunicipio: "2927408", Telefone: "7100000000", Email: "loja@nitrous.test",
		Celular: "71900000000", Site: "https://nitrous.test", CRT: 1,
		InscricoesST: []InscricaoST{{UF: "SP", Inscricao: "111"}, {UF: "MG", Inscricao: "222"}},
	}
}

func TestMudaEmissaoDaEmpresa(t *testing.T) {
	for _, tc := range []struct {
		campo string
		muda  func(e *EmpresaDados)
		quer  bool
	}{
		{"nada", func(*EmpresaDados) {}, false},
		{"celular (só cadastro)", func(e *EmpresaDados) { e.Celular = "1" }, false},
		{"site (só cadastro)", func(e *EmpresaDados) { e.Site = "x" }, false},
		{"ordem das inscrições ST", func(e *EmpresaDados) { e.InscricoesST = []InscricaoST{e.InscricoesST[1], e.InscricoesST[0]} }, false},
		{"crt", func(e *EmpresaDados) { e.CRT = 3 }, true},
		{"regime especial", func(e *EmpresaDados) { e.RegimeEspecial = 1 }, true},
		{"tipo de pessoa", func(e *EmpresaDados) { e.TipoPessoa = "PF" }, true},
		{"razão social", func(e *EmpresaDados) { e.RazaoSocial = "Outra" }, true},
		{"fantasia", func(e *EmpresaDados) { e.Fantasia = "Outra" }, true},
		{"cnpj", func(e *EmpresaDados) { e.CNPJ = "" }, true},
		{"ie", func(e *EmpresaDados) { e.IE = "ISENTO" }, true},
		{"im", func(e *EmpresaDados) { e.IM = "" }, true},
		{"cnae", func(e *EmpresaDados) { e.CNAE = "4751202" }, true},
		{"cep", func(e *EmpresaDados) { e.CEP = "40000001" }, true},
		{"logradouro", func(e *EmpresaDados) { e.Logradouro = "Outra" }, true},
		{"número", func(e *EmpresaDados) { e.Numero = "11" }, true},
		{"complemento", func(e *EmpresaDados) { e.Complemento = "" }, true},
		{"bairro", func(e *EmpresaDados) { e.Bairro = "Outro" }, true},
		{"cidade", func(e *EmpresaDados) { e.Cidade = "Outra" }, true},
		{"uf", func(e *EmpresaDados) { e.UF = "SE" }, true},
		{"código do município", func(e *EmpresaDados) { e.CodigoMunicipio = "2910800" }, true},
		{"telefone", func(e *EmpresaDados) { e.Telefone = "1" }, true},
		{"e-mail", func(e *EmpresaDados) { e.Email = "outro@nitrous.test" }, true},
		{"inscrição ST a menos", func(e *EmpresaDados) { e.InscricoesST = e.InscricoesST[:1] }, true},
		{"inscrição ST a mais", func(e *EmpresaDados) {
			e.InscricoesST = append(e.InscricoesST, InscricaoST{UF: "RJ", Inscricao: "333"})
		}, true},
		{"número de uma inscrição ST", func(e *EmpresaDados) { e.InscricoesST = []InscricaoST{{UF: "SP", Inscricao: "999"}, e.InscricoesST[1]} }, true},
	} {
		depois := empresaGravada()
		tc.muda(&depois)
		if got := mudaEmissao(empresaGravada(), depois); got != tc.quer {
			t.Errorf("%s: mudaEmissao = %t, esperado %t", tc.campo, got, tc.quer)
		}
	}
}

func TestValidarMudancasDaEmpresa(t *testing.T) {
	const preencha = "Preencha este campo."
	igual := func(*EmpresaDados, *EmpresaDados) {}
	novo := func(f func(e *EmpresaDados)) func(_, in *EmpresaDados) {
		return func(_, in *EmpresaDados) { f(in) }
	}
	for _, tc := range []struct {
		nome  string
		muda  func(antes, in *EmpresaDados)
		erros map[string]string
	}{
		{"nada mudou", igual, nil},
		{"cadastro antigo vazio não trava outra gravação", func(a, in *EmpresaDados) {
			*a, *in = EmpresaDados{}, EmpresaDados{Site: "x"}
		}, nil},
		{"cadastro antigo inválido e não mexido passa", func(a, in *EmpresaDados) {
			for _, e := range []*EmpresaDados{a, in} {
				e.CNPJ, e.IE, e.Email, e.CodigoMunicipio = "1", "abc", "sem-arroba", "3550308"
			}
		}, nil},
		{"apagar os obrigatórios", novo(func(e *EmpresaDados) {
			e.RazaoSocial, e.Fantasia, e.Email, e.Telefone, e.CEP, e.Logradouro, e.Numero, e.Bairro, e.Cidade, e.UF = "", "", "", "", "", "", "", "", "", ""
		}), map[string]string{
			"razao_social": "Informe a razão social.", "fantasia": "Informe o nome fantasia.", "email": preencha, "telefone": preencha,
			"cep": preencha, "logradouro": preencha, "numero": preencha, "bairro": preencha, "cidade": preencha, "uf": preencha,
		}},
		{"apagar CNPJ, IE, IM, complemento e município é permitido aqui", novo(func(e *EmpresaDados) {
			e.CNPJ, e.IE, e.IM, e.Complemento, e.CodigoMunicipio = "", "", "", "", ""
		}), nil},
		{"CNPJ novo inválido", novo(func(e *EmpresaDados) { e.CNPJ = "22333444000180" }), map[string]string{"cnpj": "Documento inválido."}},
		{"IE nova inválida", novo(func(e *EmpresaDados) { e.IE = "12A" }), map[string]string{"ie": "Informe só números ou ISENTO."}},
		{"IE ISENTO", novo(func(e *EmpresaDados) { e.IE = "ISENTO" }), nil},
		{"e-mail novo inválido", novo(func(e *EmpresaDados) { e.Email = "sem-arroba" }), map[string]string{"email": "E-mail inválido."}},
		{"município de outro estado", novo(func(e *EmpresaDados) { e.CodigoMunicipio = "3550308" }),
			map[string]string{"codigo_municipio": "O código IBGE não é de um município deste estado."}},
		{"trocar só a UF cobra o município", novo(func(e *EmpresaDados) { e.UF = "SP" }),
			map[string]string{"codigo_municipio": "O código IBGE não é de um município deste estado."}},
		{"trocar UF e município juntos", novo(func(e *EmpresaDados) { e.UF, e.CodigoMunicipio = "SP", "3550308" }), nil},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			antes, in := empresaGravada(), empresaGravada()
			tc.muda(&antes, &in)
			f := apperr.Fields{}
			validarMudancas(f, antes, in)
			if !maps.Equal(map[string]string(f), tc.erros) {
				t.Fatalf("erros = %v, esperado %v", f, tc.erros)
			}
		})
	}
}
