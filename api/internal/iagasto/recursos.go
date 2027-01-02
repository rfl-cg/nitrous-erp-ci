package iagasto

import (
	"context"
	"slices"

	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"

	"github.com/jackc/pgx/v5"
)

// Recursos novos do Assistente (IA-V2), ligados por empresa em ia_config.recursos_v2. Todos nascem desligados.
const (
	RecursoEnxuto     = "enxuto"      // IA-V2-04: resultados das ferramentas com totais, N linhas e «mais X»
	RecursoStream     = "stream"      // IA-V2-05: resposta em tempo real na tela
	RecursoFontes     = "fontes"      // IA-V2-06: respostas com fonte (chips)
	RecursoSugestoes  = "sugestoes"   // IA-V2-07: sugestões de próxima pergunta
	RecursoJoinha     = "joinha"      // IA-V2-08: joinha / polegar para baixo
	RecursoResumo     = "resumo"      // IA-V2-03: histórico com resumo
	RecursoMemoria    = "memoria"     // IA-V2-09: memória de preferências por pessoa
	RecursoSobDemanda = "sob_demanda" // IA-V2-01: ferramentas sob demanda
)

// RecursosV2 é a lista fechada, na ordem em que a tela a mostra. Cada pedido IA-V2 acrescenta o seu nome aqui quando o recurso fica pronto.
var RecursosV2 = []string{RecursoEnxuto, RecursoStream, RecursoJoinha, RecursoFontes, RecursoSugestoes, RecursoResumo, RecursoMemoria, RecursoSobDemanda}

// RecursoValido diz se o nome existe.
func RecursoValido(nome string) bool { return slices.Contains(RecursosV2, nome) }

// LerRecursos devolve os recursos ligados da empresa, na ordem de RecursosV2 (vazio = nenhum).
func (l *Ledger) LerRecursos(ctx context.Context) ([]string, error) {
	var lista []string
	err := l.db.Tx(ctx, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, `SELECT recursos_v2 FROM ia_config`).Scan(&lista)
		if e == pgx.ErrNoRows {
			return nil
		}
		return e
	})
	return ordenarRecursos(lista), err
}

// SalvarRecursos grava só a lista de recursos (sem mexer no teto); nomes repetidos ou desconhecidos já foram recusados por quem chama.
func (l *Ledger) SalvarRecursos(ctx context.Context, recursos []string) ([]string, error) {
	recursos = ordenarRecursos(recursos)
	err := l.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO ia_config (tenant_id, recursos_v2) VALUES (app_tenant(), $1)
			ON CONFLICT (tenant_id) DO UPDATE SET recursos_v2 = EXCLUDED.recursos_v2, atualizado_em = now()`, recursos)
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "ia", authctx.Atual(ctx).UserID, "recursos", map[string]any{"ligados": recursos})
	})
	return recursos, err
}

func ordenarRecursos(in []string) []string {
	out := []string{}
	for _, r := range RecursosV2 {
		if slices.Contains(in, r) {
			out = append(out, r)
		}
	}
	return out
}

// CustoEstimado é o custo em micro-dólares de uma chamada pelos preços do código (modelo sem preço usa o de reserva, o mais caro conhecido).
// Serve a relatórios fora do banco, como a bateria de avaliação do Assistente (IA-V2-10); o razão da empresa usa o preço da tabela ia_precos quando existe.
func CustoEstimado(modelo string, entrada, cache, escrita, saida int) int64 {
	p, ok := precoPadrao(modelo)
	if !ok {
		p = precos{precoReservaFallbackE, precoReservaFallbackC, precoReservaFallbackS}
	}
	return p.custo(entrada, cache, escrita, saida)
}
