package cadastros

import (
	"nitrous/api/internal/platform/num"

	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
)

// diaRelativo devolve a data (AAAA-MM-DD) `n` dias depois de `hoje` (AAAA-MM-DD).
func diaRelativo(hoje string, n int) string {
	d, ok := br.DataISO(hoje)
	if !ok {
		panic("hoje inválido: " + hoje)
	}
	return d.AddDate(0, 0, n).Format(br.LayoutData)
}

// comDiaEstavel roda `rodar` com o dia de hoje (Brasília) lido uma vez e só dá as falhas por boas se o dia não virou no meio:
// o código de produção lê o relógio por conta própria (`br.Hoje()`), então perto da meia-noite de Brasília a rodada é refeita
// em vez de reprovar sem motivo.
func comDiaEstavel(t *testing.T, rodar func(hoje string) []string) {
	t.Helper()
	for tentativa := 0; tentativa < 3; tentativa++ {
		hoje := br.Hoje()
		falhas := rodar(hoje)
		if len(falhas) == 0 {
			return
		}
		if br.Hoje() == hoje {
			for _, f := range falhas {
				t.Error(f)
			}
			return
		}
	}
	t.Fatal("o dia de Brasília virou em todas as tentativas")
}

// TEST-102: ValidarRestricao em tabela. Os valores esperados saem da regra escrita no comentário da função (situação nula não mexe;
// liberado zera motivo e data; em espera e bloqueado pedem motivo de até 300 caracteres; a data, se vier, é AAAA-MM-DD e futura).
func TestValidarRestricaoRegras(t *testing.T) {
	const msgData = "Use o formato AAAA-MM-DD."
	const msgPassada = "A data de liberação deve ser depois de hoje."
	motivo300 := strings.Repeat("ã", 300) // 300 caracteres, 600 bytes: o limite conta caracteres
	casos := []struct {
		nome                   string
		situacao, motivo, data *string
		dias                   *int // quando preenchido, a data é hoje + dias (lida dentro da rodada, no dia estável)
		dataVale               bool // a data enviada (relativa ou não) deve sair em LiberaEm
		prefixo                string
		wantOK                 bool
		want                   Restricao
		wantErr                map[string]string
	}{
		{nome: "situação nula não mexe", wantOK: false},
		{nome: "situação nula ignora motivo e data", motivo: num.Ptr("x"), data: num.Ptr("lixo"), wantOK: false},
		{nome: "liberado zera motivo e data", situacao: num.Ptr("liberado"), motivo: num.Ptr("antigo"), data: num.Ptr("lixo"), wantOK: true, want: Restricao{Situacao: "liberado"}},
		{nome: "liberado com espaços", situacao: num.Ptr("  liberado "), wantOK: true, want: Restricao{Situacao: "liberado"}},
		{nome: "situação vazia", situacao: num.Ptr(""), wantOK: true, wantErr: map[string]string{"situacao": "Escolha liberado, em espera ou bloqueado."}},
		{nome: "situação só espaços", situacao: num.Ptr("   "), wantOK: true, wantErr: map[string]string{"situacao": "Escolha liberado, em espera ou bloqueado."}},
		{nome: "situação desconhecida", situacao: num.Ptr("ativo"), motivo: num.Ptr("x"), wantOK: true, want: Restricao{Situacao: "ativo"}, wantErr: map[string]string{"situacao": "Escolha liberado, em espera ou bloqueado."}},
		{nome: "caixa alta não vale", situacao: num.Ptr("BLOQUEADO"), motivo: num.Ptr("x"), wantOK: true, want: Restricao{Situacao: "BLOQUEADO"}, wantErr: map[string]string{"situacao": "Escolha liberado, em espera ou bloqueado."}},
		{nome: "«em espera» com espaço não vale", situacao: num.Ptr("em espera"), motivo: num.Ptr("x"), wantOK: true, want: Restricao{Situacao: "em espera"}, wantErr: map[string]string{"situacao": "Escolha liberado, em espera ou bloqueado."}},
		{nome: "bloqueado sem motivo (nulo)", situacao: num.Ptr("bloqueado"), wantOK: true, want: Restricao{Situacao: "bloqueado"}, wantErr: map[string]string{"motivo": "Informe o motivo."}},
		{nome: "em espera com motivo vazio", situacao: num.Ptr("em_espera"), motivo: num.Ptr(""), wantOK: true, want: Restricao{Situacao: "em_espera"}, wantErr: map[string]string{"motivo": "Informe o motivo."}},
		{nome: "motivo só espaços", situacao: num.Ptr("em_espera"), motivo: num.Ptr(" \t "), wantOK: true, want: Restricao{Situacao: "em_espera"}, wantErr: map[string]string{"motivo": "Informe o motivo."}},
		{nome: "motivo aparado", situacao: num.Ptr("bloqueado"), motivo: num.Ptr("  inadimplente  "), wantOK: true, want: Restricao{Situacao: "bloqueado", Motivo: "inadimplente"}},
		{nome: "motivo com 300 caracteres passa", situacao: num.Ptr("bloqueado"), motivo: num.Ptr(motivo300), wantOK: true, want: Restricao{Situacao: "bloqueado", Motivo: motivo300}},
		{nome: "motivo com 301 caracteres", situacao: num.Ptr("bloqueado"), motivo: num.Ptr(motivo300 + "a"), wantOK: true, want: Restricao{Situacao: "bloqueado", Motivo: motivo300 + "a"}, wantErr: map[string]string{"motivo": "O motivo aceita até 300 caracteres."}},
		{nome: "data no formato errado (dia primeiro)", situacao: num.Ptr("bloqueado"), motivo: num.Ptr("x"), data: num.Ptr("31/12/2999"), wantOK: true, want: Restricao{Situacao: "bloqueado", Motivo: "x"}, wantErr: map[string]string{"libera_em": msgData}},
		{nome: "data inexistente", situacao: num.Ptr("bloqueado"), motivo: num.Ptr("x"), data: num.Ptr("2999-02-30"), wantOK: true, want: Restricao{Situacao: "bloqueado", Motivo: "x"}, wantErr: map[string]string{"libera_em": msgData}},
		{nome: "data não é data", situacao: num.Ptr("bloqueado"), motivo: num.Ptr("x"), data: num.Ptr("amanhã"), wantOK: true, want: Restricao{Situacao: "bloqueado", Motivo: "x"}, wantErr: map[string]string{"libera_em": msgData}},
		{nome: "data no passado", situacao: num.Ptr("bloqueado"), motivo: num.Ptr("x"), data: num.Ptr("2000-01-01"), wantOK: true, want: Restricao{Situacao: "bloqueado", Motivo: "x"}, wantErr: map[string]string{"libera_em": msgPassada}},
		{nome: "data de hoje não vale", situacao: num.Ptr("em_espera"), motivo: num.Ptr("x"), dias: pint(0), wantOK: true, want: Restricao{Situacao: "em_espera", Motivo: "x"}, wantErr: map[string]string{"libera_em": msgPassada}},
		{nome: "data de ontem não vale", situacao: num.Ptr("em_espera"), motivo: num.Ptr("x"), dias: pint(-1), wantOK: true, want: Restricao{Situacao: "em_espera", Motivo: "x"}, wantErr: map[string]string{"libera_em": msgPassada}},
		{nome: "data de amanhã vale", situacao: num.Ptr("em_espera"), motivo: num.Ptr("x"), dias: pint(1), dataVale: true, wantOK: true, want: Restricao{Situacao: "em_espera", Motivo: "x"}},
		{nome: "data futura aparada", situacao: num.Ptr("bloqueado"), motivo: num.Ptr("x"), data: num.Ptr(" 2999-12-31 "), wantOK: true, want: Restricao{Situacao: "bloqueado", Motivo: "x", LiberaEm: "2999-12-31"}},
		{nome: "data vazia = sem data", situacao: num.Ptr("bloqueado"), motivo: num.Ptr("x"), data: num.Ptr("  "), wantOK: true, want: Restricao{Situacao: "bloqueado", Motivo: "x"}},
		{nome: "erros de motivo e de data juntos", situacao: num.Ptr("bloqueado"), data: num.Ptr("2000-01-01"), wantOK: true, want: Restricao{Situacao: "bloqueado"}, wantErr: map[string]string{"motivo": "Informe o motivo.", "libera_em": msgPassada}},
		{nome: "prefixo venda_ nos erros", prefixo: "venda_", situacao: num.Ptr("bloqueado"), data: num.Ptr("lixo"), wantOK: true, want: Restricao{Situacao: "bloqueado"}, wantErr: map[string]string{"venda_motivo": "Informe o motivo.", "venda_libera_em": msgData}},
		{nome: "prefixo venda_ na situação", prefixo: "venda_", situacao: num.Ptr("x"), wantOK: true, want: Restricao{Situacao: "x"}, wantErr: map[string]string{"venda_situacao": "Escolha liberado, em espera ou bloqueado."}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			comDiaEstavel(t, func(hoje string) (falhas []string) {
				data, want := c.data, c.want
				if c.dias != nil {
					d := diaRelativo(hoje, *c.dias)
					data = &d
				}
				if c.dataVale && c.dias != nil {
					want.LiberaEm = *data
				}
				f := apperr.Fields{}
				r, ok := ValidarRestricao(f, c.prefixo, c.situacao, c.motivo, data)
				if ok != c.wantOK {
					falhas = append(falhas, fmt.Sprintf("ok = %v, quer %v", ok, c.wantOK))
				}
				if r != want {
					falhas = append(falhas, fmt.Sprintf("restrição = %+v, quer %+v", r, want))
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

// A situação desconhecida não pode ser gravada como veio: o resultado leva a situação aparada mas o erro de campo barra a gravação.
func TestValidarRestricaoSituacaoDesconhecidaGeraErro(t *testing.T) {
	f := apperr.Fields{}
	if _, ok := ValidarRestricao(f, "", num.Ptr("qualquer"), nil, nil); !ok || f.Err() == nil {
		t.Fatalf("situação desconhecida precisa virar erro de validação: ok=%v erros=%v", ok, f)
	}
}

func TestRestricaoEfetiva(t *testing.T) {
	const hoje = "2026-12-15"
	liberado := Restricao{Situacao: "liberado"}
	casos := []struct {
		nome string
		r    Restricao
		want Restricao
	}{
		{"situação vazia vale liberado", Restricao{Motivo: "x"}, liberado},
		{"liberado some com o motivo", Restricao{Situacao: "liberado", Motivo: "x", LiberaEm: "2999-01-01"}, liberado},
		{"bloqueado sem data segue", Restricao{Situacao: "bloqueado", Motivo: "x"}, Restricao{Situacao: "bloqueado", Motivo: "x"}},
		{"data de amanhã segue", Restricao{Situacao: "bloqueado", Motivo: "x", LiberaEm: "2026-12-16"}, Restricao{Situacao: "bloqueado", Motivo: "x", LiberaEm: "2026-12-16"}},
		{"data de hoje libera", Restricao{Situacao: "bloqueado", Motivo: "x", LiberaEm: "2026-12-15"}, liberado},
		{"data de ontem libera", Restricao{Situacao: "em_espera", Motivo: "x", LiberaEm: "2026-12-14"}, liberado},
		{"mês seguinte compara como texto ISO", Restricao{Situacao: "em_espera", Motivo: "x", LiberaEm: "2027-01-01"}, Restricao{Situacao: "em_espera", Motivo: "x", LiberaEm: "2027-01-01"}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := c.r.Efetiva(hoje); got != c.want {
				t.Errorf("Efetiva = %+v, quer %+v", got, c.want)
			}
		})
	}
}

func TestRestricaoAviso(t *testing.T) {
	casos := []struct {
		nome string
		r    Restricao
		want string
	}{
		{"liberado não avisa", Restricao{Situacao: "liberado", Motivo: "x"}, ""},
		{"vazio não avisa", Restricao{}, ""},
		{"situação desconhecida não avisa", Restricao{Situacao: "ativo", Motivo: "x"}, ""},
		{"em espera sem motivo", Restricao{Situacao: "em_espera"}, "Ana está em espera para vender."},
		{"bloqueado com motivo", Restricao{Situacao: "bloqueado", Motivo: "inadimplente"}, "Ana está bloqueado para vender: inadimplente."},
		{"bloqueado com data", Restricao{Situacao: "bloqueado", Motivo: "x", LiberaEm: "2999-12-31"}, "Ana está bloqueado para vender: x (libera em 31/12/2999)."},
		{"data inválida é omitida", Restricao{Situacao: "em_espera", LiberaEm: "31/12/2999"}, "Ana está em espera para vender."},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := c.r.Aviso("Ana"); got != c.want {
				t.Errorf("Aviso = %q, quer %q", got, c.want)
			}
		})
	}
}

// comandoRestricao só grava quando a entrada trouxe a situação, e o prefixo (coluna) vem do código, nunca do valor.
func TestComandoRestricao(t *testing.T) {
	id := uuid.MustParse("00000000-0000-7000-8000-000000000001")
	if cs := comandoRestricao(id, "venda", Restricao{Situacao: "bloqueado"}, false); cs != nil {
		t.Fatalf("ok=false não grava: %v", cs)
	}
	cs := comandoRestricao(id, "venda", Restricao{Situacao: "liberado"}, true)
	if len(cs) != 1 {
		t.Fatalf("comandos = %d, quer 1", len(cs))
	}
	if want := "UPDATE pessoas SET venda_situacao = $2, venda_motivo = $3, venda_libera_em = $4::date WHERE id = $1"; cs[0].sql != want {
		t.Errorf("sql = %q", cs[0].sql)
	}
	if len(cs[0].args) != 4 || cs[0].args[0] != id || cs[0].args[1] != "liberado" {
		t.Fatalf("args = %v", cs[0].args)
	}
	if m, ok := cs[0].args[2].(*string); !ok || m != nil {
		t.Errorf("motivo vazio deveria gravar NULL, veio %#v", cs[0].args[2])
	}
	if d, ok := cs[0].args[3].(*string); !ok || d != nil {
		t.Errorf("data vazia deveria gravar NULL, veio %#v", cs[0].args[3])
	}
	cs = comandoRestricao(id, "venda", Restricao{Situacao: "bloqueado", Motivo: " m ", LiberaEm: "2999-01-01"}, true)
	if m, ok := cs[0].args[2].(*string); !ok || m == nil || *m != "m" {
		t.Errorf("motivo deveria ir aparado, veio %#v", cs[0].args[2])
	}
	if d, ok := cs[0].args[3].(*string); !ok || d == nil || *d != "2999-01-01" {
		t.Errorf("data deveria ir como veio, veio %#v", cs[0].args[3])
	}
}

func TestComandoRestricaoDe(t *testing.T) {
	id := uuid.MustParse("00000000-0000-7000-8000-000000000002")
	if cs := comandoRestricaoDe(id, PessoaInput{VendaMotivo: num.Ptr("x")}); cs != nil {
		t.Fatalf("sem situação não grava (omitido mantém o atual): %v", cs)
	}
	cs := comandoRestricaoDe(id, PessoaInput{VendaSituacao: num.Ptr("em_espera"), VendaMotivo: num.Ptr("m"), VendaLiberaEm: num.Ptr("2999-01-01")})
	if len(cs) != 1 || !strings.HasPrefix(cs[0].sql, "UPDATE pessoas SET venda_situacao") {
		t.Fatalf("comandos = %+v", cs)
	}
	if got := cs[0].args[1]; got != "em_espera" {
		t.Errorf("situação = %v", got)
	}
}

func TestRestricaoSQL(t *testing.T) {
	got := RestricaoSQL("p", "venda", "$3")
	want := "(CASE WHEN p.venda_libera_em IS NOT NULL AND p.venda_libera_em <= $3::date THEN 'liberado' ELSE p.venda_situacao END)"
	if got != want {
		t.Errorf("RestricaoSQL = %q", got)
	}
}
