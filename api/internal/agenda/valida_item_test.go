package agenda

// TEST-127: a conferência de um item da agenda (valida), a mesma para a API, o MCP e os jobs. Sem banco.

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// itemValido é o mínimo que passa; cada caso muda o que interessa.
func itemValido() AgendaItemInput {
	return AgendaItemInput{Tipo: TipoCompromisso, Titulo: "Reunião de teste", Inicio: hora("2026-12-03T14:00:00-03:00"), Visibilidade: "equipe"}
}

func TestValidaItemBomNormaliza(t *testing.T) {
	in := itemValido()
	in.Titulo = "  Reunião de teste \n"
	in.Visibilidade = ""
	fim := in.Inicio // fim igual ao início vale
	in.Fim = &fim
	in.Repetir = "freq=weekly; byday=we,mo"
	in.Lembretes = []AgendaLembrete{{AntesMin: 0, Canal: "sino"}, {AntesMin: 60, Canal: "email"}}
	if err := valida(&in); err != nil {
		t.Fatal(err)
	}
	if in.Titulo != "Reunião de teste" || in.Visibilidade != "equipe" || in.Repetir != "FREQ=WEEKLY;BYDAY=MO,WE" {
		t.Fatalf("titulo=%q visibilidade=%q repetir=%q", in.Titulo, in.Visibilidade, in.Repetir)
	}
	in = itemValido()
	in.Visibilidade = "privado"
	if err := valida(&in); err != nil || in.Visibilidade != "privado" {
		t.Fatalf("privado: %q %v", in.Visibilidade, err)
	}
}

func TestValidaItemRecusas(t *testing.T) {
	id := uuidFixo(1)
	casos := []struct {
		nome   string
		muda   func(*AgendaItemInput)
		campos []string
	}{
		{"título só com espaço", func(in *AgendaItemInput) { in.Titulo = " \t " }, []string{"titulo"}},
		{"tipo lixo", func(in *AgendaItemInput) { in.Tipo = "Tarefa" }, []string{"tipo"}},
		{"retorno sem cliente", func(in *AgendaItemInput) { in.Tipo = TipoRetorno }, []string{"pessoa_id"}},
		{"sem quando", func(in *AgendaItemInput) { in.Inicio = time.Time{} }, []string{"inicio"}},
		{"fim antes do início", func(in *AgendaItemInput) { f := in.Inicio.Add(-time.Minute); in.Fim = &f }, []string{"fim"}},
		{"origem sem id", func(in *AgendaItemInput) { in.OrigemTipo = "pedido" }, []string{"origem_id"}},
		{"id sem tipo de origem", func(in *AgendaItemInput) { in.OrigemID = &id }, []string{"origem_id"}},
		{"canal lixo", func(in *AgendaItemInput) { in.Lembretes = []AgendaLembrete{{Canal: "sino"}, {Canal: "sms"}} }, []string{"lembretes"}},
		{"repetição lixo", func(in *AgendaItemInput) { in.Repetir = "toda terça" }, []string{"repetir"}},
		{"repetição acima do teto", func(in *AgendaItemInput) { in.Repetir = "FREQ=DAILY;COUNT=1000" }, []string{"repetir"}},
		{"item vazio", func(in *AgendaItemInput) { *in = AgendaItemInput{} }, []string{"inicio", "tipo", "titulo"}},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			in := itemValido()
			c.muda(&in)
			ae, ok := apperr.As(valida(&in))
			if !ok || ae.Kind != apperr.KindInvalid {
				t.Fatalf("queria entrada inválida, veio %v", ae)
			}
			var got []string
			for k := range ae.Fields {
				got = append(got, k)
			}
			slices.Sort(got)
			if !reflect.DeepEqual(got, c.campos) {
				t.Fatalf("campos = %v (%v), queria %v", got, ae.Fields, c.campos)
			}
		})
	}
}

func TestValidaRetornoComCliente(t *testing.T) {
	in := itemValido()
	id := uuidFixo(2)
	in.Tipo, in.PessoaID, in.OrigemTipo, in.OrigemID = TipoRetorno, &id, "pessoa", &id
	if err := valida(&in); err != nil {
		t.Fatal(err)
	}
}

// Os tetos são os das tags da API e dos CHECKs do banco: o MCP recebe o erro do campo, não um «erro interno» (ROB-142).
func TestValidaItemTetos(t *testing.T) {
	// no teto passa; a contagem é de caracteres (o «ã» tem dois bytes) e os espaços das pontas não contam
	in := itemValido()
	in.Titulo, in.Descricao, in.Local = " "+strings.Repeat("ã", 160)+" ", strings.Repeat("ã", 2000)+"\n", strings.Repeat("ã", 160)
	in.Lembretes = []AgendaLembrete{{AntesMin: 0, Canal: "sino"}, {AntesMin: 20160, Canal: "email"}}
	for len(in.Lembretes) < 6 {
		in.Lembretes = append(in.Lembretes, AgendaLembrete{AntesMin: len(in.Lembretes), Canal: "sino"})
	}
	if err := valida(&in); err != nil {
		t.Fatal(err)
	}
	casos := []struct {
		nome, campo string
		muda        func(*AgendaItemInput)
	}{
		{"título", "titulo", func(in *AgendaItemInput) { in.Titulo = strings.Repeat("a", 161) }},
		{"descrição", "descricao", func(in *AgendaItemInput) { in.Descricao = strings.Repeat("a", 2001) }},
		{"local", "local", func(in *AgendaItemInput) { in.Local = strings.Repeat("a", 161) }},
		{"repetição", "repetir", func(in *AgendaItemInput) { in.Repetir = "FREQ=WEEKLY;BYDAY=MO" + strings.Repeat(",MO", 61) }},
		{"lembrete depois da hora", "lembretes", func(in *AgendaItemInput) { in.Lembretes = []AgendaLembrete{{AntesMin: -1, Canal: "sino"}} }},
		{"lembrete antes demais", "lembretes", func(in *AgendaItemInput) { in.Lembretes = []AgendaLembrete{{AntesMin: 20161, Canal: "sino"}} }},
		{"lembretes demais", "lembretes", func(in *AgendaItemInput) {
			for i := range 7 {
				in.Lembretes = append(in.Lembretes, AgendaLembrete{AntesMin: i, Canal: "sino"})
			}
		}},
	}
	for _, c := range casos {
		in := itemValido()
		c.muda(&in)
		ae, ok := apperr.As(valida(&in))
		if !ok || ae.Kind != apperr.KindInvalid || len(ae.Fields) != 1 || ae.Fields[c.campo] == "" {
			t.Errorf("%s: queria erro só em %q, veio %v", c.nome, c.campo, ae)
		}
	}
}

// O resultado da conclusão tem o teto da tag da API e do CHECK do banco; a recusa vem antes de qualquer leitura (ROB-142).
func TestConcluirRecusaResultadoLongo(t *testing.T) {
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: uuidFixo(1), UserID: uuidFixo(2), Perms: []string{"*"}})
	_, err := (&Service{}).Concluir(ctx, uuidFixo(3), AgendaConcluirInput{Resultado: strings.Repeat("a", 501)})
	if ae, ok := apperr.As(err); !ok || ae.Kind != apperr.KindInvalid || ae.Fields["resultado"] == "" {
		t.Fatalf("queria erro no campo resultado, veio %v", err)
	}
}
