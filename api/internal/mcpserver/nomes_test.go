package mcpserver

import (
	"context"
	"reflect"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP-33: mcp.AddTool troca em silêncio a ferramenta de mesmo nome (a de e-mail sumia atrás a de preço). Nome repetido agora quebra
// na montagem do servidor; este teste também confere os dois nomes de promoções e que a lista do assistente não repete nada.
// depsComTudo é o depsVazias com todo service opcional também zerado (marketing, canais, portal…): quem só registra com o service
// presente, como as ferramentas de promoção por e-mail, entra na conferência.
func depsComTudo() Deps {
	d := depsVazias()
	v := reflect.ValueOf(&d).Elem()
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		if f.Kind() == reflect.Pointer && f.IsNil() && f.Type().Elem().Kind() == reflect.Struct {
			f.Set(reflect.New(f.Type().Elem()))
		}
	}
	return d
}

func TestNomesDasFerramentasSaoUnicos(t *testing.T) {
	_, defs := Build(depsComTudo())
	vistos := map[string]bool{}
	for _, d := range defs {
		if vistos[d.Tool.Name] {
			t.Errorf("ferramenta duplicada: %s", d.Tool.Name)
		}
		vistos[d.Tool.Name] = true
	}
	for _, n := range []string{"listar_promocoes", "listar_promocoes_email"} {
		if !vistos[n] {
			t.Errorf("ferramenta %s não registrada", n)
		}
	}
}

func TestDefRecusaNomeRepetido(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("registrar o mesmo nome duas vezes deveria dar panic")
		}
	}()
	b := &builder{nomes: map[string]bool{"x": true}}
	def(b, &mcp.Tool{Name: "x"}, func(ctx context.Context, in struct{}) (struct{}, error) { return struct{}{}, nil })
}
