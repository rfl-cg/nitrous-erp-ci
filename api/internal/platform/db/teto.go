package db

import (
	"context"
	"log/slog"
	"strconv"
	"sync"
)

// Teto corta a lista no teto e diz se cortou. A consulta pede teto+1 linhas: se vieram mais que o teto, havia mais (o resto
// some só para quem lê, nunca em silêncio). teto <= 0 não corta.
func Teto[T any](linhas []T, teto int) ([]T, bool) {
	if teto <= 0 || len(linhas) <= teto {
		return linhas, false
	}
	return linhas[:teto], true
}

// SinalTeto junta os nomes das listas que passaram do teto durante uma chamada. O handler HTTP (ou a ferramenta MCP) o põe no
// contexto, o service (via TetoLista) o preenche e quem responde lê. Com duas listas cortadas em tetos diferentes, guarda o
// menor (o mais restritivo): «mostrando só as N primeiras» vale para todas.
type SinalTeto struct {
	mu    sync.Mutex
	nomes []string
	teto  int
}

type chaveSinalTeto struct{}

// ComSinalTeto devolve o contexto com um sinal novo para a chamada.
func ComSinalTeto(ctx context.Context) (context.Context, *SinalTeto) {
	s := &SinalTeto{}
	return context.WithValue(ctx, chaveSinalTeto{}, s), s
}

// TetoLista é o Teto das listas de tela: se cortou, registra no log (slog.Warn, com o nome da lista) e marca o sinal do contexto.
// Sem sinal no contexto (job, teste) só o log fica.
func TetoLista[T any](ctx context.Context, nome string, linhas []T, teto int) []T {
	out, cortou := Teto(linhas, teto)
	if cortou {
		slog.WarnContext(ctx, "lista cortada no teto", "lista", nome, "teto", teto)
		if s, _ := ctx.Value(chaveSinalTeto{}).(*SinalTeto); s != nil {
			s.mu.Lock()
			s.nomes = append(s.nomes, nome)
			if s.teto == 0 || teto < s.teto {
				s.teto = teto
			}
			s.mu.Unlock()
		}
	}
	return out
}

// Truncada diz se alguma lista da chamada passou do teto.
func (s *SinalTeto) Truncada() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.nomes) > 0
}

// Cabecalho é o valor de X-Lista-Truncada: o teto em que a lista foi cortada (ex.: «500»), vazio quando não cortou (o Huma não
// escreve cabeçalho vazio).
func (s *SinalTeto) Cabecalho() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.nomes) == 0 {
		return ""
	}
	return strconv.Itoa(s.teto)
}

// Aviso é o texto que a ferramenta MCP acrescenta quando a lista foi cortada; vazio quando não.
func (s *SinalTeto) Aviso() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.nomes) == 0 {
		return ""
	}
	return "Exibindo apenas os primeiros " + strconv.Itoa(s.teto) + " registros (há mais): refine os filtros."
}
