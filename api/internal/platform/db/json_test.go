package db

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
)

func TestDecodificarJSON(t *testing.T) {
	t.Run("null do banco ou coluna vazia não é erro e não mexe no destino", func(t *testing.T) {
		for _, raw := range [][]byte{nil, {}, []byte("  \n")} {
			m := map[string]int{"a": 1}
			if err := DecodificarJSON(raw, &m, "x.y"); err != nil || m["a"] != 1 {
				t.Errorf("raw %q: err=%v m=%v", raw, err, m)
			}
		}
	})
	t.Run("o literal null não é erro e zera o mapa como o json.Unmarshal de sempre", func(t *testing.T) {
		m := map[string]int{"a": 1}
		if err := DecodificarJSON([]byte("null"), &m, "x.y"); err != nil || m != nil {
			t.Errorf("err=%v m=%v", err, m)
		}
	})
	t.Run("objeto e lista vazios", func(t *testing.T) {
		var m map[string]int
		if err := DecodificarJSON([]byte(`{}`), &m, "x.y"); err != nil || m == nil || len(m) != 0 {
			t.Errorf("{}: err=%v m=%v", err, m)
		}
		var l []string
		if err := DecodificarJSON([]byte(`[]`), &l, "x.y"); err != nil || l == nil || len(l) != 0 {
			t.Errorf("[]: err=%v l=%v", err, l)
		}
	})
	t.Run("objeto e lista com dado", func(t *testing.T) {
		var s struct {
			N int      `json:"n"`
			L []string `json:"l"`
		}
		if err := DecodificarJSON([]byte(`{"n":3,"l":["a","b"]}`), &s, "x.y"); err != nil || s.N != 3 || len(s.L) != 2 {
			t.Errorf("err=%v s=%+v", err, s)
		}
	})
	t.Run("JSON quebrado erra com a coluna e sem o conteúdo", func(t *testing.T) {
		casos := map[string][]byte{
			"sintaxe":  []byte(`{"cpf":"123.456.789-09", "nome": Maria Silva}`),
			"truncado": []byte(`{"cpf":"123.456.789-09","nome":"Maria Silva`),
			"tipo":     []byte(`{"n":"123.456.789-09"}`),
		}
		for nome, raw := range casos {
			var s struct {
				N int `json:"n"`
			}
			err := DecodificarJSON(raw, &s, "reajuste.regra")
			if err == nil {
				t.Errorf("%s: esperava erro", nome)
				continue
			}
			msg := err.Error()
			if !strings.HasPrefix(msg, "reajuste.regra: JSON inválido no banco: ") {
				t.Errorf("%s: mensagem sem a coluna: %s", nome, msg)
			}
			for _, vaza := range []string{"123.456", "Maria", "Silva", "cpf"} {
				if strings.Contains(msg, vaza) {
					t.Errorf("%s: a mensagem vazou %q: %s", nome, vaza, msg)
				}
			}
		}
	})
}

func TestDecodificarJSONOuVazio(t *testing.T) {
	ctx := context.Background()
	var regs []slog.Record
	antes := slog.Default()
	slog.SetDefault(slog.New(logCapturado{Handler: slog.NewTextHandler(io.Discard, nil), registros: &regs}))
	t.Cleanup(func() { slog.SetDefault(antes) })

	m := map[string]any{"a": 1}
	DecodificarJSONOuVazio(ctx, []byte(`"formato antigo"`), &m, "x.y")
	if len(regs) != 1 || regs[0].Level != slog.LevelWarn {
		t.Fatalf("aviso ausente: %v", regs)
	}
	if m != nil {
		t.Errorf("JSON de outro formato devia zerar o destino: %v", m)
	}
	DecodificarJSONOuVazio(ctx, []byte(`{"a":2}`), &m, "x.y")
	if m["a"] != float64(2) {
		t.Errorf("JSON válido devia preencher: %v", m)
	}
	var s struct{ N int }
	DecodificarJSONOuVazio(ctx, nil, &s, "x.y") // coluna vazia: não mexe
	DecodificarJSONOuVazio(ctx, []byte(`{"N":"x"}`), &s, "x.y")
	if s.N != 0 {
		t.Errorf("destino devia ficar zerado: %+v", s)
	}
}

// logCapturado troca o slog padrão por um handler que guarda os registros e devolve a função que o restaura.
type logCapturado struct {
	slog.Handler
	registros *[]slog.Record
}

func (l logCapturado) Enabled(context.Context, slog.Level) bool { return true }
func (l logCapturado) Handle(_ context.Context, r slog.Record) error {
	*l.registros = append(*l.registros, r)
	return nil
}

func TestLerConfigJSON(t *testing.T) {
	type cfg struct {
		N int      `json:"n"`
		L []string `json:"l"`
	}
	padrao := func() cfg { return cfg{N: 7, L: []string{"a"}} }
	var regs []slog.Record
	antes := slog.Default()
	slog.SetDefault(slog.New(logCapturado{Handler: slog.NewTextHandler(io.Discard, nil), registros: &regs}))
	t.Cleanup(func() { slog.SetDefault(antes) })

	casos := []struct {
		nome     string
		raw      string
		estrita  bool
		quer     cfg
		erro     bool
		querLogs int
	}{
		{"coluna vazia mantém o padrão", "", true, cfg{7, []string{"a"}}, false, 0},
		{"coluna vazia tolerante", "  ", false, cfg{7, []string{"a"}}, false, 0},
		{"válida sobrepõe só o que veio", `{"n":3}`, true, cfg{3, []string{"a"}}, false, 0},
		{"válida tolerante", `{"n":3,"l":["x","y"]}`, false, cfg{3, []string{"x", "y"}}, false, 0},
		{"quebrada estrita devolve o erro", `{"n":"123.456.789-09"}`, true, cfg{}, true, 0},
		{"quebrada tolerante volta ao padrão e registra", `{"n":5, "l": 9}`, false, cfg{7, []string{"a"}}, false, 1},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			regs = nil
			d := padrao()
			err := LerConfigJSON(context.Background(), []byte(c.raw), &d, padrao, "x_config.config", c.estrita)
			if c.erro {
				if err == nil || !strings.HasPrefix(err.Error(), "x_config.config: JSON inválido no banco: ") || strings.Contains(err.Error(), "123.456") {
					t.Fatalf("erro inesperado: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if d.N != c.quer.N || !slices.Equal(d.L, c.quer.L) {
				t.Errorf("destino = %+v, quer %+v", d, c.quer)
			}
			if len(regs) != c.querLogs {
				t.Fatalf("logs = %d, quer %d", len(regs), c.querLogs)
			}
			if c.querLogs == 1 {
				if regs[0].Level != slog.LevelWarn {
					t.Errorf("nível = %v", regs[0].Level)
				}
				var coluna, msg string
				regs[0].Attrs(func(a slog.Attr) bool {
					switch a.Key {
					case "coluna":
						coluna = a.Value.String()
					case "err":
						msg = a.Value.String()
					}
					return true
				})
				if coluna != "x_config.config" || !strings.Contains(msg, "x_config.config: JSON inválido no banco") {
					t.Errorf("log sem a coluna: coluna=%q err=%q", coluna, msg)
				}
			}
		})
	}
}
