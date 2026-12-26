package jobs

import (
	"context"
	"sync"
)

// Grupo é o registro das rotinas de fundo que o desligamento espera (ROB-26): cada `Iniciar…` entra com um nome (o slug do monitor
// do Sentry quando houver) e o canal que fecha quando o laço termina. O valor zero está pronto para uso. A guarda de arquitetura de
// cmd/nitrous reprova um `Iniciar…` chamado em main.go fora de Adicionar.
type Grupo struct {
	mu      sync.Mutex
	rotinas []rotinaDoGrupo
}

type rotinaDoGrupo struct {
	nome   string
	pronto <-chan struct{}
}

// Adicionar registra uma rotina; Aguardar espera na ordem de registro.
func (g *Grupo) Adicionar(nome string, pronto <-chan struct{}) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.rotinas = append(g.rotinas, rotinaDoGrupo{nome: nome, pronto: pronto})
}

// Aguardar espera cada rotina terminar até o prazo de ctx. Devolve os nomes, na ordem de registro, das que não terminaram no prazo
// (nil se todas terminaram).
func (g *Grupo) Aguardar(ctx context.Context) []string {
	g.mu.Lock()
	rotinas := append([]rotinaDoGrupo(nil), g.rotinas...)
	g.mu.Unlock()
	for i, r := range rotinas {
		select {
		case <-r.pronto:
		case <-ctx.Done():
			var faltam []string
			for _, resto := range rotinas[i:] {
				select {
				case <-resto.pronto:
				default:
					faltam = append(faltam, resto.nome)
				}
			}
			return faltam
		}
	}
	return nil
}
