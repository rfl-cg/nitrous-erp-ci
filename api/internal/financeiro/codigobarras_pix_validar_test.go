package financeiro

import (
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/financeiro/cnab"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/pix"
)

// TEST-116: a conferência do código de barras e da chave Pix na hora de salvar. Os vetores de boleto são os públicos do cnab
// (leitura_test.go: Caixa e convênio 8386, de boletos reais), então a conta confere contra uma implementação independente.
const (
	cbCaixaLinha  = "10492006506100010004200997263900989810000021403"
	cbCaixaBarras = "10499898100000214032006561000100040099726390"
	cbConvLinha   = "838600000050096000190009000801782309000343062712"
	cbConvBarras  = "83860000005096000190000008017823000034306271"
)

func TestValidarCodigoBarrasVazioNaoReclama(t *testing.T) {
	for _, tipo := range []string{Pagar, Receber} {
		for _, cod := range []string{"", "   ", "-.- ", "\n"} { // sem nenhum dígito = não informou
			f := apperr.Fields{}
			if got := validarCodigoBarras(tipo, cod, f); got != nil || len(f) != 0 {
				t.Errorf("%s %q: %v %v", tipo, cod, got, f)
			}
		}
	}
}

func TestValidarCodigoBarrasSoParaContaAPagar(t *testing.T) {
	f := apperr.Fields{}
	if got := validarCodigoBarras(Receber, cbCaixaLinha, f); got != nil {
		t.Errorf("a receber devolveu %v", *got)
	}
	if f["codigo_barras"] != "O código de barras só vale para conta a pagar." || len(f) != 1 {
		t.Errorf("erro %v", f)
	}
	// vale para qualquer outro tipo que não seja «pagar»
	f = apperr.Fields{}
	if got := validarCodigoBarras("", cbCaixaLinha, f); got != nil || f["codigo_barras"] == "" {
		t.Errorf("tipo vazio: %v %v", got, f)
	}
}

func TestValidarCodigoBarrasDevolveOsQuarentaEQuatroDigitos(t *testing.T) {
	casos := []struct{ nome, entrada, quer string }{
		{"linha digitável do banco (47)", cbCaixaLinha, cbCaixaBarras},
		{"linha com pontos e espaços", "10492.00650 61000.100042 00997.263900 9 89810000021403", cbCaixaBarras},
		{"código de barras (44)", cbCaixaBarras, cbCaixaBarras},
		{"linha de convênio (48)", cbConvLinha, cbConvBarras},
		{"código de convênio (44)", cbConvBarras, cbConvBarras},
		{"com espaços nas pontas", "  " + cbCaixaLinha + "\n", cbCaixaBarras},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		got := validarCodigoBarras(Pagar, c.entrada, f)
		if len(f) != 0 || got == nil {
			t.Errorf("%s: %v %v", c.nome, got, f)
			continue
		}
		if *got != c.quer || len(*got) != 44 {
			t.Errorf("%s: %s, queria %s", c.nome, *got, c.quer)
		}
	}
}

func TestValidarCodigoBarrasDigitoVerificadorErrado(t *testing.T) {
	troca := func(s string, i int) string { // muda um dígito
		b := []byte(s)
		b[i] = '0' + (b[i]-'0'+1)%10
		return string(b)
	}
	casos := []struct{ nome, entrada string }{
		{"dv do campo 1 da linha", troca(cbCaixaLinha, 9)},
		{"dv geral da linha", troca(cbCaixaLinha, 32)},
		{"valor adulterado na linha", troca(cbCaixaLinha, 40)},
		{"dv do convênio", troca(cbConvLinha, 11)},
		{"tamanho errado (46 dígitos)", cbCaixaLinha[:46]},
		{"texto com dígitos soltos", "abc 123"},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		if got := validarCodigoBarras(Pagar, c.entrada, f); got != nil {
			t.Errorf("%s: aceitou %s", c.nome, *got)
		}
		if f["codigo_barras"] == "" || len(f) != 1 {
			t.Errorf("%s: erro %v", c.nome, f)
		}
	}
	// a mensagem é a do cnab, sem prefixo nosso
	f := apperr.Fields{}
	validarCodigoBarras(Pagar, troca(cbCaixaLinha, 32), f)
	if _, err := cnab.LerCodigo(troca(cbCaixaLinha, 32), cnabHoje()); err == nil || f["codigo_barras"] != err.Error() || !strings.Contains(f["codigo_barras"], "verificador") {
		t.Errorf("mensagem %q vs %v", f["codigo_barras"], err)
	}
}

func TestValidarPixSemChaveNaoReclama(t *testing.T) {
	for _, tipo := range []string{"", pix.TipoCPF, "lixo"} {
		f := apperr.Fields{}
		if got := validarPix(f, tipo, ""); got != "" || len(f) != 0 {
			t.Errorf("tipo %q: %q %v", tipo, got, f)
		}
	}
}

func TestValidarPixChaveSemTipoPedeOTipo(t *testing.T) {
	f := apperr.Fields{}
	if got := validarPix(f, "", "529.982.247-25"); got != "529.982.247-25" {
		t.Errorf("devolve a chave como veio: %q", got)
	}
	if f["pix_tipo"] != "Escolha o tipo da chave Pix." || len(f) != 1 {
		t.Errorf("erro %v", f)
	}
}

func TestValidarPixNormalizaPorTipo(t *testing.T) {
	casos := []struct{ nome, tipo, chave, quer string }{
		{"CPF só com dígitos", pix.TipoCPF, "529.982.247-25", "52998224725"},
		{"CPF já só com dígitos", pix.TipoCPF, "52998224725", "52998224725"},
		{"CNPJ só com dígitos", pix.TipoCNPJ, "11.222.333/0001-81", "11222333000181"},
		{"e-mail em minúsculas", pix.TipoEmail, "Loja@Nitrous.TEST", "loja@nitrous.test"},
		{"telefone ganha +55", pix.TipoTelefone, "(11) 91234-5678", "+5511912345678"},
		{"telefone fixo ganha +55", pix.TipoTelefone, "11 3234-5678", "+551132345678"},
		{"telefone que já tem 55 não duplica", pix.TipoTelefone, "5511912345678", "+5511912345678"},
		{"EVP em minúsculas", pix.TipoAleatoria, "123E4567-E89B-12D3-A456-426614174000", "123e4567-e89b-12d3-a456-426614174000"},
		{"EVP sem hífens ganha os hífens", pix.TipoAleatoria, "123E4567E89B12D3A456426614174000", "123e4567-e89b-12d3-a456-426614174000"},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		if got := validarPix(f, c.tipo, c.chave); got != c.quer || len(f) != 0 {
			t.Errorf("%s: %q %v, queria %q", c.nome, got, f, c.quer)
		}
	}
}

func TestValidarPixChaveInvalidaParaOTipo(t *testing.T) {
	casos := []struct{ nome, tipo, chave string }{
		{"CPF com dígito verificador errado", pix.TipoCPF, "529.982.247-26"},
		{"CPF repetido", pix.TipoCPF, "111.111.111-11"},
		{"CNPJ com dígito verificador errado", pix.TipoCNPJ, "11.222.333/0001-82"},
		{"e-mail sem arroba", pix.TipoEmail, "loja.nitrous.test"},
		{"telefone sem DDD", pix.TipoTelefone, "91234-5678"},
		{"telefone com DDD zero", pix.TipoTelefone, "(01) 91234-5678"},
		{"celular sem o 9", pix.TipoTelefone, "(11) 81234-5678"},
		{"EVP curta", pix.TipoAleatoria, "123e4567-e89b-12d3-a456"},
		{"EVP com letra fora do hexadecimal", pix.TipoAleatoria, "123g4567-e89b-12d3-a456-426614174000"},
		{"tipo desconhecido", "lixo", "529.982.247-25"},
		{"CPF numa chave do tipo e-mail", pix.TipoEmail, "52998224725"},
	}
	for _, c := range casos {
		f := apperr.Fields{}
		got := validarPix(f, c.tipo, c.chave)
		if got != c.chave {
			t.Errorf("%s: devolve a chave como veio, não %q", c.nome, got)
		}
		if f["pix_chave"] != "Chave Pix inválida para o tipo escolhido." || len(f) != 1 {
			t.Errorf("%s: erro %v", c.nome, f)
		}
	}
}

func cnabHoje() time.Time { return br.HojeData() }
