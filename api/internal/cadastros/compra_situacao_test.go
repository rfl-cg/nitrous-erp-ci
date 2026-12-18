package cadastros

import (
	"nitrous/api/internal/platform/num"

	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
)

// TEST-102: validarCompraSituacao. Só o fornecedor guarda a situação de compra; os outros papéis zeram os três campos.
func TestValidarCompraSituacaoSoFornecedorGuarda(t *testing.T) {
	for _, papel := range []Papel{Cliente, Transportadora, Papel(""), Papel("Fornecedor"), Papel("fornecedor; DROP")} {
		t.Run(string(papel), func(t *testing.T) {
			in := PessoaInput{CompraSituacao: num.Ptr("bloqueado"), CompraMotivo: num.Ptr("x"), CompraLiberaEm: num.Ptr("2999-01-01")}
			f := apperr.Fields{}
			validarCompraSituacao(papel, &in, f)
			if in.CompraSituacao != nil || in.CompraMotivo != nil || in.CompraLiberaEm != nil {
				t.Errorf("papel %q deveria zerar os três campos: %v %v %v", papel, in.CompraSituacao, in.CompraMotivo, in.CompraLiberaEm)
			}
			if len(f) != 0 {
				t.Errorf("papel sem situação não gera erro: %v", f)
			}
		})
	}
}

// Fornecedor sem situação na entrada: nada muda (omitido mantém o atual), mesmo que venham motivo e data soltos.
func TestValidarCompraSituacaoSemSituacaoNaoMexe(t *testing.T) {
	in := PessoaInput{CompraMotivo: num.Ptr("solto"), CompraLiberaEm: num.Ptr("2999-01-01")}
	f := apperr.Fields{}
	validarCompraSituacao(Fornecedor, &in, f)
	if in.CompraSituacao != nil || in.CompraMotivo != nil || in.CompraLiberaEm != nil || len(f) != 0 {
		t.Fatalf("esperava tudo nulo e sem erro: %+v %v", in, f)
	}
}

func TestValidarCompraSituacaoRegras(t *testing.T) {
	const msgData = "Use o formato AAAA-MM-DD."
	const msgPassada = "A data de liberação precisa ser depois de hoje."
	const msgSit = "Escolha liberado, em espera ou bloqueado."
	motivo300 := strings.Repeat("ç", 300)
	casos := []struct {
		nome                          string
		situacao, motivo, data        *string
		dias                          *int   // quando preenchido, a data é hoje + dias (lida dentro da rodada, no dia estável)
		wantSit, wantMotivo, wantData string // wantData vazio com `dias` = a própria data enviada
		wantErr                       map[string]string
	}{
		{nome: "liberado zera motivo e data", situacao: num.Ptr("liberado"), motivo: num.Ptr("antigo"), data: num.Ptr("lixo"), wantSit: "liberado"},
		{nome: "liberado com espaços", situacao: num.Ptr(" liberado "), wantSit: "liberado"},
		{nome: "bloqueado sem motivo", situacao: num.Ptr("bloqueado"), wantSit: "bloqueado", wantErr: map[string]string{"compra_motivo": "Informe o motivo."}},
		{nome: "em espera com motivo só espaços", situacao: num.Ptr("em_espera"), motivo: num.Ptr("  "), wantSit: "em_espera", wantErr: map[string]string{"compra_motivo": "Informe o motivo."}},
		{nome: "motivo aparado", situacao: num.Ptr("bloqueado"), motivo: num.Ptr(" atrasou entrega "), wantSit: "bloqueado", wantMotivo: "atrasou entrega"},
		{nome: "motivo com 300 caracteres", situacao: num.Ptr("bloqueado"), motivo: num.Ptr(motivo300), wantSit: "bloqueado", wantMotivo: motivo300},
		{nome: "motivo com 301 caracteres", situacao: num.Ptr("bloqueado"), motivo: num.Ptr(motivo300 + "a"), wantSit: "bloqueado", wantMotivo: motivo300 + "a", wantErr: map[string]string{"compra_motivo": "O motivo aceita até 300 caracteres."}},
		{nome: "data no formato errado", situacao: num.Ptr("bloqueado"), motivo: num.Ptr("x"), data: num.Ptr("31/12/2999"), wantSit: "bloqueado", wantMotivo: "x", wantData: "31/12/2999", wantErr: map[string]string{"compra_libera_em": msgData}},
		{nome: "data inexistente", situacao: num.Ptr("em_espera"), motivo: num.Ptr("x"), data: num.Ptr("2999-13-01"), wantSit: "em_espera", wantMotivo: "x", wantData: "2999-13-01", wantErr: map[string]string{"compra_libera_em": msgData}},
		{nome: "data no passado", situacao: num.Ptr("bloqueado"), motivo: num.Ptr("x"), data: num.Ptr("2000-01-01"), wantSit: "bloqueado", wantMotivo: "x", wantData: "2000-01-01", wantErr: map[string]string{"compra_libera_em": msgPassada}},
		{nome: "data de hoje não vale", situacao: num.Ptr("bloqueado"), motivo: num.Ptr("x"), dias: pint(0), wantSit: "bloqueado", wantMotivo: "x", wantErr: map[string]string{"compra_libera_em": msgPassada}},
		{nome: "data de amanhã vale", situacao: num.Ptr("bloqueado"), motivo: num.Ptr("x"), dias: pint(1), wantSit: "bloqueado", wantMotivo: "x"},
		{nome: "data futura aparada", situacao: num.Ptr("bloqueado"), motivo: num.Ptr("x"), data: num.Ptr(" 2999-12-31 "), wantSit: "bloqueado", wantMotivo: "x", wantData: "2999-12-31"},
		{nome: "data vazia = sem data", situacao: num.Ptr("bloqueado"), motivo: num.Ptr("x"), data: num.Ptr(" "), wantSit: "bloqueado", wantMotivo: "x"},
		{nome: "situação vazia é erro", situacao: num.Ptr(""), wantSit: "", wantErr: map[string]string{"compra_situacao": msgSit}},
		{nome: "situação desconhecida é erro", situacao: num.Ptr("ativo"), motivo: num.Ptr("x"), wantSit: "ativo", wantMotivo: "x", wantErr: map[string]string{"compra_situacao": msgSit}},
		{nome: "caixa alta não vale", situacao: num.Ptr("LIBERADO"), wantSit: "LIBERADO", wantErr: map[string]string{"compra_situacao": msgSit}},
		{nome: "motivo e data com erro juntos", situacao: num.Ptr("em_espera"), data: num.Ptr("lixo"), wantSit: "em_espera", wantData: "lixo", wantErr: map[string]string{"compra_motivo": "Informe o motivo.", "compra_libera_em": msgData}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			comDiaEstavel(t, func(hoje string) (falhas []string) {
				data, wantData := c.data, c.wantData
				if c.dias != nil {
					d := diaRelativo(hoje, *c.dias)
					data, wantData = &d, d
				}
				in := PessoaInput{CompraSituacao: c.situacao, CompraMotivo: c.motivo, CompraLiberaEm: data}
				f := apperr.Fields{}
				validarCompraSituacao(Fornecedor, &in, f)
				if in.CompraSituacao == nil || in.CompraMotivo == nil || in.CompraLiberaEm == nil {
					return []string{fmt.Sprintf("com situação na entrada os três campos ficam preenchidos: %+v", in)}
				}
				if *in.CompraSituacao != c.wantSit || *in.CompraMotivo != c.wantMotivo || *in.CompraLiberaEm != wantData {
					falhas = append(falhas, fmt.Sprintf("campos = %q/%q/%q, quer %q/%q/%q", *in.CompraSituacao, *in.CompraMotivo, *in.CompraLiberaEm, c.wantSit, c.wantMotivo, wantData))
				}
				if len(f) != len(c.wantErr) {
					falhas = append(falhas, fmt.Sprintf("erros = %v, quer %v", f, c.wantErr))
				}
				for k, v := range c.wantErr {
					if f[k] != v {
						falhas = append(falhas, fmt.Sprintf("erro de %q = %q, quer %q", k, f[k], v))
					}
				}
				return falhas
			})
		})
	}
}

// O pós-condição que o comandoCompraSituacao usa: situação aceita é sempre uma das três constantes.
func TestValidarCompraSituacaoAceitaSoAsTresSituacoes(t *testing.T) {
	aceitas := map[string]bool{CompraLiberado: true, CompraEmEspera: true, CompraBloqueado: true}
	for _, s := range []string{"liberado", "em_espera", "bloqueado", "", "x", "Liberado", "em espera", "bloqueado;"} {
		in := PessoaInput{CompraSituacao: num.Ptr(s), CompraMotivo: num.Ptr("m")}
		f := apperr.Fields{}
		validarCompraSituacao(Fornecedor, &in, f)
		if aceitas[strings.TrimSpace(s)] == (f["compra_situacao"] != "") {
			t.Errorf("situação %q: aceita=%v mas erro=%q", s, aceitas[strings.TrimSpace(s)], f["compra_situacao"])
		}
	}
}

func TestCompraDoFornecedorTexto(t *testing.T) {
	casos := []struct {
		c    CompraDoFornecedor
		want string
	}{
		{CompraDoFornecedor{Situacao: "bloqueado"}, "O fornecedor ACME está bloqueado para compras"},
		{CompraDoFornecedor{Situacao: "bloqueado", Motivo: "atraso"}, "O fornecedor ACME está bloqueado para compras (atraso)"},
		{CompraDoFornecedor{Situacao: "bloqueado", Motivo: "atraso", LiberaEm: "2999-01-02"}, "O fornecedor ACME está bloqueado para compras (atraso), até 2999-01-02"},
		{CompraDoFornecedor{Situacao: "bloqueado", LiberaEm: "2999-01-02"}, "O fornecedor ACME está bloqueado para compras, até 2999-01-02"},
	}
	for _, c := range casos {
		if got := c.c.texto("ACME", "bloqueado"); got != c.want {
			t.Errorf("texto = %q, quer %q", got, c.want)
		}
	}
}

func TestComandoCompraSituacao(t *testing.T) {
	id := uuid.MustParse("00000000-0000-7000-8000-000000000003")
	if cs := comandoCompraSituacao(id, PessoaInput{CompraMotivo: num.Ptr("x")}); cs != nil {
		t.Fatalf("sem situação não grava (omitido mantém a atual): %v", cs)
	}
	cs := comandoCompraSituacao(id, PessoaInput{CompraSituacao: num.Ptr("liberado"), CompraMotivo: num.Ptr(""), CompraLiberaEm: num.Ptr("")})
	if len(cs) != 1 || len(cs[0].args) != 4 {
		t.Fatalf("comandos = %+v", cs)
	}
	if cs[0].args[0] != id || cs[0].args[1] != "liberado" || cs[0].args[2] != nil || cs[0].args[3] != nil {
		t.Errorf("liberado grava NULL em motivo e data: %v", cs[0].args)
	}
	cs = comandoCompraSituacao(id, PessoaInput{CompraSituacao: num.Ptr("bloqueado"), CompraMotivo: num.Ptr("m"), CompraLiberaEm: num.Ptr("2999-01-01")})
	if cs[0].args[2] != "m" || cs[0].args[3] != "2999-01-01" {
		t.Errorf("args = %v", cs[0].args)
	}
	if want := "UPDATE pessoas SET compra_situacao = $2, compra_motivo = $3, compra_libera_em = $4::date WHERE id = $1"; cs[0].sql != want {
		t.Errorf("sql = %q", cs[0].sql)
	}
}
